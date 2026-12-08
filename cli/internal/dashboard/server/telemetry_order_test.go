package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func telemetryEntry(stamp, step, scope, role string, count float64) map[string]any {
	return map[string]any{
		keySampleTS: stamp, keyStepID: step, "scope": scope, "role": role,
		"test_state": 1, keyOpType: "CREATE", "elapsed_time_seconds": 2.0,
		"operations": map[string]any{"success_count": count, "success_rate_last": count / 2},
	}
}

func TestTelemetrySelectsNewestInstantAcrossTimestampFormats(t *testing.T) {
	for _, tt := range []struct{ name, older, newer string }{
		{"whole and fractional seconds", "2026-12-04T12:00:00Z", "2026-12-04T12:00:00.5Z"},
		{"variable precision", "2026-12-04T12:00:00.5Z", "2026-12-04T12:00:00.51Z"},
		{"timezone offsets", "2026-12-04T13:00:00+02:00", "2026-12-04T12:00:00Z"},
		{"legacy timestamp", "2026-12-04 12:00:00", "2026-12-04T12:00:00.5Z"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			entries := []map[string]any{
				telemetryEntry(tt.older, "older", "fleet", "aggregate", 10),
				telemetryEntry(tt.newer, "newer", "fleet", "aggregate", 20),
			}
			for _, reverse := range []bool{false, true} {
				if reverse {
					entries[0], entries[1] = entries[1], entries[0]
				}
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					_ = json.NewEncoder(w).Encode(entries)
				}))
				a := &app{}
				got := a.liveMetricsAt(map[string]any{keyRunID: "mt-order", keyStartedEpoch: float64(time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC).Unix())}, srv.URL)
				srv.Close()
				rows, _ := got[keySamples].([]map[string]any)
				if len(rows) != 1 || rows[0][keyStepID] != "newer" || rows[0][keyCumulativeOps] != 20.0 {
					t.Fatalf("reverse=%v: selected an older metric: %#v", reverse, got)
				}
			}
		})
	}
}

func TestTelemetryFreshnessBoundaryAndEqualInstants(t *testing.T) {
	start := time.Date(2026, 12, 4, 12, 0, 0, 500000000, time.UTC)
	entry := func(stamp, id string) map[string]any { return telemetryEntry(stamp, id, "node", "worker", 1) }
	before := entry(start.Add(-time.Millisecond).Format(time.RFC3339Nano), "before start")
	atStart := entry(start.Format(time.RFC3339Nano), "at start")
	equal := entry("2026-12-04T14:00:00.500+02:00", "equal instant")
	invalid := entry("not-a-timestamp", "invalid")
	terminal := entry(start.Add(time.Second).Format(time.RFC3339Nano), "terminal")
	terminal["terminal"] = true
	stopped := entry(start.Format(time.RFC3339Nano), "stopped")
	stopped["test_state"] = 0
	missingStep := entry(start.Format(time.RFC3339Nano), "")
	input := []map[string]any{before, atStart, equal, invalid, terminal, stopped, missingStep}
	got := freshEntries(input, float64(start.UnixNano())/1e9)
	if len(got) != 2 || got[0][keyStepID] != "at start" || got[1][keyStepID] != "equal instant" {
		t.Fatalf("freshness boundary or stable tie order is wrong: %#v", got)
	}
	if input[0][keyStepID] != "before start" || input[1][keyStepID] != "at start" {
		t.Fatal("selection reordered the caller's input slice")
	}
}

func TestTelemetrySavedHistoryChronology(t *testing.T) {
	a := newPollingApp(t)
	writeSavedRun(t, a.results, pollingRunID, "write-verify", 10, 10, false)
	folder := filepath.Join(a.results, pollingRunID, "dashboard-20261023.214759.259")
	interval := "DateTimeISO8601,OpType,CountSucc,TPAvg[op/s],BWAvg[MiB/s]\n2026-12-04T12:00:00Z,CREATE,1,1,1\n"
	if err := os.WriteFile(filepath.Join(folder, "create.metrics.csv"), []byte(interval), 0600); err != nil {
		t.Fatal(err)
	}
	// Different phases arrive in separate files and merge through a map. The
	// recovered chart must order actual instants, including within one second.
	stamps := []string{"2026-12-04T12:00:00.51Z", "2026-12-04T12:00:00Z", "2026-12-04T12:00:00.5Z"}
	rows := make([]map[string]any, len(stamps))
	for i, stamp := range stamps {
		rows[i] = pollingSample(float64(i + 1))
		rows[i][keyTimestamp] = stamp
		rows[i][keyOpType] = []string{"CREATE", "CREATE", "VERIFY"}[i]
	}
	writePollingSnapshot(t, a, pollingRunID, rows)
	for _, active := range []bool{false, true} {
		got := a.readRealRun(filepath.Join(a.results, pollingRunID), pollingRunID, active)
		chart, _ := got[keyChartSamples].([]map[string]any)
		var ordered []string
		for _, row := range chart {
			ordered = append(ordered, str(row[keyTimestamp]))
		}
		want := []string{stamps[1], stamps[2], stamps[0]}
		if !reflect.DeepEqual(ordered, want) {
			t.Fatalf("active=%v: chart timestamps=%v; want %v", active, ordered, want)
		}
	}
}

func TestTelemetryAggregateAndEntryPriority(t *testing.T) {
	stamp := "2026-12-04T12:00:00Z"
	worker := telemetryEntry(stamp, "worker", "node", "worker", 90)
	entry := telemetryEntry(stamp, "entry", "node", "entry", 50)
	for _, tt := range []struct {
		name, want string
		entries    []map[string]any
	}{
		{"fleet", "fleet", []map[string]any{worker, entry, telemetryEntry(stamp, "fleet", "fleet", "aggregate", 120)}},
		{"cluster", "cluster", []map[string]any{worker, entry, telemetryEntry(stamp, "cluster", "cluster", "aggregate", 120)}},
		{"entry fallback", "entry", []map[string]any{worker, entry}},
		{"worker fallback", "worker", []map[string]any{worker}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _ = json.NewEncoder(w).Encode(tt.entries) }))
			defer srv.Close()
			got := (&app{}).liveMetricsAt(map[string]any{keyStartedEpoch: 0.0}, srv.URL)
			rows, _ := got[keySamples].([]map[string]any)
			if len(rows) != 1 || rows[0][keyStepID] != tt.want {
				t.Fatalf("priority selected %#v; want %s", got, tt.want)
			}
		})
	}
}
