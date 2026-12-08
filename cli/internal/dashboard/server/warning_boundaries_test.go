package server

import (
	"fmt"
	"reflect"
	"testing"
	"time"
)

func TestTelemetryWarningStalenessBoundaries(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		name, stamp, wantStatus string
		wantDelay               bool
	}{
		{"just inside", now.Add(-sampleStaleAfter + time.Nanosecond).Format(time.RFC3339Nano), dataPresent, false},
		{"exact boundary", now.Add(-sampleStaleAfter).Format(time.RFC3339Nano), dataPresent, false},
		{"just outside", now.Add(-sampleStaleAfter - time.Nanosecond).Format(time.RFC3339Nano), dataDelayed, true},
		{"future clock", now.Add(time.Minute).Format(time.RFC3339Nano), dataPresent, false},
		{"malformed timestamp", "not-a-time", dataPresent, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			metrics := map[string]any{
				keyIsActive: true,
				// Exercise the sample timestamp fallback when updated_at is absent.
				keySamples: []map[string]any{{keyTimestamp: tt.stamp, keyIntervalIOPS: 0.0, keyCountFailed: 0.0}},
				"nodes":    []map[string]any{{keyHost: "worker", keyStatus: nodeStatusReporting, keySampleTS: tt.stamp, metricIOPS: 0.0}},
			}
			warnings := buildRunWarnings(metrics, now)
			delays := 0
			for _, warning := range warnings {
				if warning.Code != warnSampleDelayed {
					t.Errorf("unexpected warning for a measured zero: %#v", warning)
				}
				delays++
			}
			wantDelays := 0
			if tt.wantDelay {
				wantDelays = 2 // fleet sample and node row
			}
			if delays != wantDelays || metrics[keyDataStatus] != tt.wantStatus || metrics["nodes"].([]map[string]any)[0][keyDataStatus] != tt.wantStatus {
				t.Fatalf("incorrect freshness classification: %#v, warnings=%#v", metrics, warnings)
			}
			metrics[keyIsActive] = false
			delete(metrics, "nodes")
			delete(metrics, keyDataStatus)
			if list := buildRunWarnings(metrics, now); len(list) != 0 {
				t.Fatalf("completed measurements gained a live-delay warning: %#v", list)
			}
		})
	}
}

func TestTelemetryWarningUniqueCapAndIdentity(t *testing.T) {
	for _, count := range []int{maxSavedWarnings - 1, maxSavedWarnings, maxSavedWarnings + 1} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			prior := make([]runWarning, count)
			for i := range prior {
				prior[i] = runWarning{Code: warnNodeNoData, Host: fmt.Sprintf("worker-%03d", i), Metric: "node_sample", Observed: "original", Source: sourceNodeMetrics}
			}
			before := append([]runWarning(nil), prior...)
			got := mergeRunWarnings(nil, prior)
			wantCount := min(count, maxSavedWarnings)
			if len(got) != wantCount || got[0].Host != prior[count-wantCount].Host || got[len(got)-1].Host != prior[count-1].Host {
				t.Fatalf("unique warning cap lost the newest tail: %#v", got)
			}
			// A changing observation refreshes its slot; a distinct host or metric
			// must still have an independent warning with the same code.
			updated := prior[count-1]
			updated.Observed = "updated"
			otherMetric := updated
			otherMetric.Metric = "sample_ts"
			got = mergeRunWarnings(got, []runWarning{updated, otherMetric})
			foundUpdated, foundOther := 0, 0
			for _, warning := range got {
				if warning.Host == updated.Host && warning.Metric == updated.Metric && warning.Observed == "updated" {
					foundUpdated++
				}
				if warning.Host == updated.Host && warning.Metric == otherMetric.Metric {
					foundOther++
				}
			}
			if len(got) > maxSavedWarnings || foundUpdated != 1 || foundOther != 1 || !reflect.DeepEqual(prior, before) {
				t.Fatalf("warning identity, cap, or input isolation failed: %#v", got)
			}
		})
	}
}
