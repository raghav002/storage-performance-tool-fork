package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestTelemetryWarningsSurviveFailedSaveAndRepeatedObservation(t *testing.T) {
	a := &app{stateDir: t.TempDir()}
	const runID = "mt-warning-recovery"
	prior := runWarning{Code: warnNodeNoData, Host: "worker-a", Observed: "unavailable", Source: sourceNodeMetrics}
	next := runWarning{Code: warnFailedOps, Host: "worker-b", Observed: "one failure", Source: sourceNodeMetrics}
	a.saveRunWarnings(runID, []runWarning{prior})
	path := filepath.Join(a.stateDir, runID+".warnings.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(a.stateDir, runID+".warnings.tmp")
	if err := os.Mkdir(tmp, 0700); err != nil {
		t.Fatal(err)
	}
	a.saveRunWarnings(runID, []runWarning{next})
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Fatalf("failed save damaged previous warnings: %q, %v", after, err)
	}
	if err := os.Remove(tmp); err != nil {
		t.Fatal(err)
	}
	// Warning persistence is best-effort: retry when an observation is emitted
	// again. This does not claim a background retry of an unobserved warning.
	restarted := &app{stateDir: a.stateDir}
	restarted.saveRunWarnings(runID, []runWarning{next})
	got := restarted.loadRunWarningStructs(runID)
	if len(got) != 2 || got[0].Code != prior.Code || got[1].Code != next.Code {
		t.Fatalf("recovery lost prior or repeated warnings: %#v", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("warning record permissions=%o; want 600", info.Mode().Perm())
	}
}

func TestTelemetryWarningFilesRejectDamageAndRespectByteLimit(t *testing.T) {
	const runID = "mt-warning-file"
	list := []runWarning{{Code: warnFailedOps, Observed: "one failure", Source: sourceLiveMetrics}}
	valid, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, body string
		want       int
	}{
		{"malformed", "[", 0},
		{"wrong shape", "{}", 0},
		{"trailing document", string(valid) + "[]", 0},
		{"below limit", string(valid) + strings.Repeat(" ", (256<<10)-1-len(valid)), 1},
		{"exact limit", string(valid) + strings.Repeat(" ", (256<<10)-len(valid)), 1},
		{"over limit", string(valid) + strings.Repeat(" ", (256<<10)+1-len(valid)), 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := &app{stateDir: t.TempDir()}
			path := filepath.Join(a.stateDir, runID+".warnings.json")
			if err := os.WriteFile(path, []byte(tt.body), 0600); err != nil {
				t.Fatal(err)
			}
			if got := a.loadRunWarningStructs(runID); len(got) != tt.want {
				t.Fatalf("loaded %d warnings; want %d: %#v", len(got), tt.want, got)
			}
			a.saveRunWarnings(runID, list)
			if got := a.loadRunWarningStructs(runID); len(got) != 1 || got[0].Code != warnFailedOps {
				t.Fatalf("fresh observation did not recover the warning file: %#v", got)
			}
		})
	}
}

func TestTelemetryStateRestoresWarningsWithoutMeasurements(t *testing.T) {
	for _, withCSV := range []bool{false, true} {
		name := "no measurements"
		if withCSV {
			name = "with CSV measurements"
		}
		t.Run(name, func(t *testing.T) {
			a := newPollingApp(t)
			job := pollingJob(a)
			job[keyStatus] = jobCompleted
			if err := a.writeState(job); err != nil {
				t.Fatal(err)
			}
			a.saveRunWarnings(pollingRunID, []runWarning{{Code: warnNodeNoData, Host: "worker-a", Metric: "node_sample", Observed: "no data", Source: sourceNodeMetrics}})
			// A second run's warnings must never get attached to this response.
			a.saveRunWarnings("mt-other-warning", []runWarning{{Code: warnFailedOps, Observed: "another run", Source: sourceLiveMetrics}})
			if withCSV {
				writeSavedRun(t, a.results, pollingRunID, "write-verify", 10, 7, false)
			}
			for poll := 0; poll < 2; poll++ {
				state := pollingState(t, a)
				metrics := mapValue(state["metrics"])
				warnings := pollingRows(t, metrics, keyWarnings)
				if metrics[keyRunID] != pollingRunID || metrics[keyIsActive] != false || len(warnings) != 1 || warnings[0][keyCode] != warnNodeNoData || warnings[0][keyAffectedHost] != "worker-a" {
					t.Fatalf("restart warning restoration or isolation failed: %#v", state)
				}
				rows := pollingRows(t, metrics, keySamples)
				if !withCSV && len(rows) != 0 {
					t.Fatalf("warning-only response invented measurements: %#v", rows)
				}
				if withCSV && (len(rows) != 1 || rows[0][keyCumulativeOps] != 7.0) {
					t.Fatalf("warnings replaced CSV measurements: %#v", rows)
				}
			}
		})
	}
}
