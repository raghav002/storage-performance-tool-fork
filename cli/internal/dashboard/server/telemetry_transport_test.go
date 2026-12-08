package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type telemetryTransportFunc func(*http.Request) (*http.Response, error)

func (f telemetryTransportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTelemetryFleetEndpointFallbackAndRecovery(t *testing.T) {
	// The clients use DefaultTransport. Replace it only in this sequential test
	// so production routing is exercised without DNS, SSH, or fixed-port servers.
	before := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = before })
	var clusterCalls, entryCalls, nodeCalls atomic.Int32
	var stage atomic.Int32
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	http.DefaultTransport = telemetryTransportFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.Header.Get("Accept") != "application/json" || r.Header.Get("Cache-Control") != "no-cache" {
			t.Errorf("unexpected request: %s %v", r.Method, r.Header)
		}
		var body any
		status := http.StatusOK
		switch {
		case r.URL.Path == "/metrics/cluster/json":
			clusterCalls.Add(1)
			if r.URL.Host != "entry:9999" {
				t.Errorf("cluster requested from %s", r.URL.Host)
			}
			switch stage.Load() {
			case 1:
				status = http.StatusServiceUnavailable
			case 2:
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{"))}, nil
			case 3:
				body = []map[string]any{}
			case 4:
				body = telemetryEntry(stamp, "fleet", "fleet", "aggregate", 0)
			default:
				body = telemetryEntry(stamp, "fleet", "fleet", "aggregate", 100)
			}
		case r.URL.Host == "entry:9999":
			entryCalls.Add(1)
			body = telemetryEntry(stamp, "entry", "node", "entry", 10)
		case r.URL.Host == "workers.test":
			nodeCalls.Add(1)
			body = telemetryEntry(stamp, "worker", "node", "worker", 5)
		default:
			return nil, errors.New("unexpected telemetry destination: " + r.URL.String())
		}
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(b)))}, nil
	})
	a := &app{storage: storageConfig{Hosts: []string{"entry", "worker"}}, nodeMetricsURL: func(string) string { return "http://workers.test/metrics/json" }}
	state := map[string]any{keyStartedEpoch: float64(time.Now().Add(-time.Minute).Unix())}
	for _, step := range []struct {
		name, wantStep string
		stage          int32
		wantOps        float64
		wantEntryCalls int32
	}{
		{"fleet available", "fleet", 0, 100, 0},
		{"fleet unavailable", "entry", 1, 10, 1},
		{"malformed fleet document", "entry", 2, 10, 2},
		{"empty fleet document", "entry", 3, 10, 3},
		{"fleet phase has no measurements yet", "", 4, 0, 3},
		{"fleet recovered", "fleet", 0, 100, 3},
	} {
		t.Run(step.name, func(t *testing.T) {
			stage.Store(step.stage)
			got := a.liveMetrics(state)
			rows, _ := got[keySamples].([]map[string]any)
			nodes, _ := got["nodes"].([]map[string]any)
			if len(nodes) != 2 {
				t.Fatalf("missing per-node data: %#v", got)
			}
			if step.wantStep == "" {
				if len(rows) != 0 || got["scope"] != "fleet" || got[keyDataStatus] != dataNoData {
					t.Fatalf("empty fleet phase was replaced by an entry-node measurement: %#v", got)
				}
			} else if len(rows) != 1 || rows[0][keyStepID] != step.wantStep || rows[0][keyCumulativeOps] != step.wantOps {
				t.Fatalf("wrong fleet fallback or per-node data: %#v", got)
			}
			if entryCalls.Load() != step.wantEntryCalls {
				t.Fatalf("entry requested %d times; want %d", entryCalls.Load(), step.wantEntryCalls)
			}
		})
	}
	if clusterCalls.Load() != 6 || nodeCalls.Load() != 12 {
		t.Fatalf("cluster calls=%d, node calls=%d", clusterCalls.Load(), nodeCalls.Load())
	}
}

func TestTelemetryNodesIsolateFailuresAndRecover(t *testing.T) {
	var recovered atomic.Bool
	now := time.Now().UTC()
	var timeoutCanceled atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		entry := telemetryEntry(now.Format(time.RFC3339Nano), name, "node", "worker", 0)
		entry["node_id"] = name
		if !recovered.Load() {
			switch name {
			case "timeout":
				<-r.Context().Done()
				timeoutCanceled.Store(true)
				return
			case "bad-json":
				_, _ = io.WriteString(w, "{")
				return
			case "http-error":
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			case "previous-run":
				entry[keySampleTS] = now.Add(-time.Hour).Format(time.RFC3339Nano)
			case "terminal":
				entry["terminal"] = true
			case "aggregate-only":
				entry["scope"], entry["role"] = "fleet", "aggregate"
			case "delayed":
				entry[keySampleTS] = now.Add(-time.Minute).Format(time.RFC3339Nano)
			}
		}
		_ = json.NewEncoder(w).Encode(entry)
	}))
	defer srv.Close()
	hosts := []string{"timeout", "root@healthy", "bad-json", "http-error", "previous-run", "terminal", "aggregate-only", "delayed"}
	a := &app{nodeMetricsURL: func(host string) string { return srv.URL + "/" + hostAddress(host) }}
	state := map[string]any{keyStartedEpoch: float64(now.Add(-2 * time.Minute).Unix())}
	for poll := 0; poll < 2; poll++ {
		recovered.Store(poll == 1)
		rows := a.liveNodes(state, hosts)
		if len(rows) != len(hosts) {
			t.Fatalf("poll %d: missing node rows: %#v", poll, rows)
		}
		for i, row := range rows {
			name := hostAddress(hosts[i])
			if row[keyHost] != name {
				t.Fatalf("poll %d: node order changed at %d: %#v", poll, i, row)
			}
			usable := poll == 1 || name == "healthy" || name == "delayed"
			if !usable {
				if row[keyStatus] != nodeStatusUnavailable || row[keyDataStatus] != dataNoData {
					t.Errorf("failed node presented as usable: %#v", row)
				}
				if _, fabricated := row[metricIOPS]; fabricated {
					t.Errorf("missing telemetry fabricated a rate: %#v", row)
				}
				continue
			}
			wantData := dataPresent
			if poll == 0 && name == "delayed" {
				wantData = dataDelayed
			}
			if row[keyStatus] != nodeStatusReporting || row[keyDataStatus] != wantData || row[metricIOPS] != 0.0 {
				t.Errorf("poll %d: measured zero or recovered node lost: %#v", poll, row)
			}
		}
	}
	// Close waits for the canceled handler before checking its observation.
	srv.Close()
	if !timeoutCanceled.Load() {
		t.Fatal("timed-out request was not canceled")
	}
}

type telemetryBody struct {
	io.Reader
	closed bool
	read   int
}

func (b *telemetryBody) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	b.read += n
	return n, err
}

func (b *telemetryBody) Close() error { b.closed = true; return nil }

func TestTelemetryFetchEnforcesByteLimitAndClosesBodies(t *testing.T) {
	for _, size := range []int{maxMetricsBytes - 1, maxMetricsBytes, maxMetricsBytes + 1, maxMetricsBytes + 1000} {
		body := &telemetryBody{Reader: strings.NewReader("{}" + strings.Repeat(" ", size-2))}
		client := &http.Client{Transport: telemetryTransportFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: body}, nil
		})}
		rows, ok := fetchMetricEntries(client, "http://metrics.test/metrics/json")
		if ok != (size <= maxMetricsBytes) || (ok && len(rows) != 1) || !body.closed || body.read > maxMetricsBytes+1 {
			t.Fatalf("size=%d: rows=%v ok=%v closed=%v read=%d", size, rows, ok, body.closed, body.read)
		}
	}
	body := &telemetryBody{Reader: telemetryReadError{}}
	client := &http.Client{Transport: telemetryTransportFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: body}, nil
	})}
	if rows, ok := fetchMetricEntries(client, "http://metrics.test/metrics/json"); ok || len(rows) != 0 || !body.closed {
		t.Fatalf("read error accepted or body left open: %v, %v, closed=%v", rows, ok, body.closed)
	}
}

type telemetryReadError struct{}

func (telemetryReadError) Read([]byte) (int, error) { return 0, errors.New("test read failure") }
