package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// historyOptions returns each run's options from GET /api/runs.
func historyOptions(t *testing.T, a *app) map[string]map[string]any {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/runs", nil)
	req.Host = "127.0.0.1:8000"
	rec := httptest.NewRecorder()
	a.handleRunHistory(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("history: %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Runs []map[string]any `json:"runs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]any{}
	for _, run := range body.Runs {
		opts, _ := run["options"].(map[string]any)
		out[str(run["run_id"])] = opts
	}
	return out
}

// "Duplicate settings" restores a run from these options, so history must keep
// the workload and expert flags the run was started with. Before, they were
// rebuilt from SPT's params file alone, and an expert write run came back as
// write-verify with default flags.
func TestRunHistoryKeepsTheWorkloadAndFlagsARunStartedWith(t *testing.T) {
	root := t.TempDir()
	a := newHistoryApp(t, root)
	const expertWrite = "mt-dashboard-20261120T100000-0000abcd"
	writeSavedRun(t, a.results, expertWrite, workloadWrite, 50, 50, true)
	started := options{
		Mode: modeExpert, ObjectCount: 50, ObjectSize: "1MiB", Threads: 2, MaxRuntimeSeconds: 120,
		Workload: workloadWrite, Flags: map[string]any{"checksum": "crc32", "cleanup": false},
	}
	if err := a.writeRunRecord(map[string]any{keyRunID: expertWrite, keyStatus: jobCompleted, keyOptions: started}); err != nil {
		t.Fatal(err)
	}
	check := func(where string, opts map[string]any) {
		t.Helper()
		flags, _ := opts["flags"].(map[string]any)
		if opts["mode"] != modeExpert || opts["workload"] != workloadWrite || flags["checksum"] != "crc32" || flags["cleanup"] != false {
			t.Errorf("%s options lost the run's settings: %v", where, opts)
		}
		if opts["object_count"] != 50.0 || opts["threads"] != 2.0 {
			t.Errorf("%s core settings: %v", where, opts)
		}
	}
	check("GET /api/runs", historyOptions(t, a)[expertWrite])
	job := savedRunStatusOf(t, a, expertWrite)
	opts, _ := job["options"].(map[string]any)
	check("GET /api/runs/{id}", opts)
}

// Runs from builds that kept no run record still name their workload, read from
// SPT's params file; their flags are unknown and stay at the defaults.
func TestRunHistoryReadsTheWorkloadOfRunsWithoutARecord(t *testing.T) {
	root := t.TempDir()
	a := newHistoryApp(t, root)
	const oldWrite = "mt-dashboard-20261020T100000-0000beef"
	const oldWriteVerify = "mt-dashboard-20261020T110000-0000cafe"
	writeSavedRun(t, a.results, oldWrite, workloadWrite, 25, 25, true)
	writeSavedRun(t, a.results, oldWriteVerify, driverWriteVerify, 25, 25, true)
	got := historyOptions(t, a)
	if got[oldWrite]["workload"] != workloadWrite || got[oldWrite]["flags"] != nil {
		t.Errorf("old write run options: %v", got[oldWrite])
	}
	if _, ok := got[oldWriteVerify]["workload"]; ok {
		t.Errorf("old write-verify run gained a workload: %v", got[oldWriteVerify])
	}
}

func TestRunHistoryKeepsDeleteSettings(t *testing.T) {
	a, _ := newDeleteResultsApp(t)
	if got := historyOptions(t, a)[csvExportRunID]; got["workload"] != "delete" {
		t.Fatalf("Delete workload missing without a run record: %v", got)
	}
	started := deleteTestOptions()
	started.Delete.Cleanup = true
	if err := a.writeRunRecord(map[string]any{keyRunID: csvExportRunID, keyStatus: jobCompleted, keyOptions: started}); err != nil {
		t.Fatal(err)
	}
	check := func(where string, opts map[string]any) {
		t.Helper()
		deletion, _ := opts["delete"].(map[string]any)
		if opts["workload"] != "delete" || opts["mode"] != modeGuided || deletion["batch_size"] != 10.0 || deletion["cleanup"] != true {
			t.Errorf("%s lost Delete settings: %v", where, opts)
		}
	}
	check("GET /api/runs", historyOptions(t, a)[csvExportRunID])
	job := savedRunStatusOf(t, a, csvExportRunID)
	opts, _ := job["options"].(map[string]any)
	check("GET /api/runs/{id}", opts)
}
