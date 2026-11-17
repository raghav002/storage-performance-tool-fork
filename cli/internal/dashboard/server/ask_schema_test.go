package server

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateAskIntentAcceptsAWindowedAggregate(t *testing.T) {
	runs := []catalogRun{{ID: "run-a", Phases: []catalogPhase{{Key: "CREATE", OpType: "CREATE", Step: "create"}}}}
	raw := []byte(`{"tool":"aggregate_metric","metric":"iops","stat":"average","last_n":5}`)
	intent, err := validateAskIntent(raw, runs)
	if err != nil || intent.Tool != askToolAggregate || intent.LastN != 5 || intent.Metric != metricIOPS {
		t.Fatalf("intent %#v err %v", intent, err)
	}
}

func TestValidateAskIntentRejectsUntrustedModelFields(t *testing.T) {
	runs := []catalogRun{{ID: "run-a"}, {ID: "run-b"}}
	cases := []string{
		`{"tool":"drop_database"}`,
		`{"tool":"aggregate_metric","metric":"iops","stat":"average","last_n":5,"value":999999}`,
		`{"tool":"aggregate_metric","metric":"latency","stat":"average","last_n":5}`,
		`{"tool":"aggregate_metric","metric":"iops","stat":"mode","last_n":5}`,
		`{"tool":"aggregate_metric","metric":"iops","stat":"average","last_n":51}`,
		`{"tool":"aggregate_metric","metric":"iops","stat":"average","last_n":5,"all":true}`,
		`{"tool":"aggregate_metric","metric":"iops","stat":"average"}`,
		`{"tool":"aggregate_metric","metric":"iops","stat":"average","run_ids":["missing"]}`,
		`{"tool":"compare_runs","metric":"iops","run_a":"run-a","run_b":"run-a"}`,
		`{"tool":"compare_runs","metric":"iops","run_a":"run-a","run_b":"nope"}`,
		`{"tool":"compare_runs","metric":"throughput","run_a":"run-a","run_b":"run-b","phase":"not-a-phase"}`,
		`{"tool":"clarify","missing":"guess"}`,
		`{"tool":"explain_metric","metric":"p99"}{"tool":"explain_metric","metric":"p50"}`,
		`{"tool":"live_metric","metric":"iops","op":"drop"}`,
	}
	for _, raw := range cases {
		if _, err := validateAskIntent([]byte(raw), runs); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestValidateAskIntentAllowsThroughputAndGlossary(t *testing.T) {
	runs := []catalogRun{{ID: "run-a"}, {ID: "run-b"}}
	if _, err := validateAskIntent([]byte(`{"tool":"compare_runs","metric":"throughput","run_a":"run-a","run_b":"run-b"}`), runs); err != nil {
		t.Fatal(err)
	}
	if _, err := validateAskIntent([]byte(`{"tool":"explain_metric","metric":"p99"}`), runs); err != nil {
		t.Fatal(err)
	}
	if _, err := validateAskIntent([]byte(`{"tool":"list_warnings","scope":"all"}`), runs); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(mustJSON(t, askToolSchema())), "999999") {
		t.Fatal("tool schema contains a measurement")
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
