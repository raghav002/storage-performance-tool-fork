package server

import (
	"strings"
	"testing"
)

func askPhase(iops, p50, p99, failed float64) catalogPhase {
	return catalogPhase{
		Key: "CREATE", OpType: "CREATE", Step: "create", SourceFile: "create.metrics.total.csv",
		Successful: 25, Failed: failed, IOPS: floatPtr(iops), Bandwidth: floatPtr(iops),
		P50: floatPtr(p50), P99: floatPtr(p99),
	}
}

func TestAskAnalysisOnFixtureCatalog(t *testing.T) {
	app := newCatalogApp(t)
	runs, _ := app.scanCatalog()
	ask := func(question string) askResponse {
		t.Helper()
		intent := resolveAskIntent(matchAskQuestion(question), runs)
		if intent.Tool == askToolClarify {
			t.Fatalf("%q clarified: %#v", question, intent)
		}
		return executeAsk(app, intent, runs)
	}

	regression := ask("biggest write iops regression versus the base run")
	if !strings.Contains(regression.Answer, fixtureRegressed) || !strings.Contains(regression.Answer, "-20") || !strings.Contains(regression.Answer, "not a cause") {
		t.Fatalf("regression: %s", regression.Answer)
	}
	if strings.Contains(regression.Answer, "CANARY") {
		t.Fatal("secret leaked into the regression answer")
	}

	tradeoff := ask("does a throughput improvement trade off p99 versus the base run")
	if !strings.Contains(tradeoff.Answer, "not a pooled percentile") || !strings.Contains(tradeoff.Answer, "not a causal") {
		t.Fatalf("tradeoff: %s", tradeoff.Answer)
	}

	scaling := ask("thread scaling efficiency of write iops")
	if !strings.Contains(scaling.Answer, "37.5") || !strings.Contains(scaling.Answer, "47.5") || !strings.Contains(scaling.Answer, "not a fitted curve") {
		t.Fatalf("scaling: %s", scaling.Answer)
	}

	tail := ask("p99 to p50 tail ratio for the base run")
	if !strings.Contains(tail.Answer, "4.5") || !strings.Contains(tail.Answer, "9000") || !strings.Contains(tail.Answer, "2000") || !strings.Contains(tail.Answer, "not combined") {
		t.Fatalf("tail: %s", tail.Answer)
	}
	if strings.Contains(tail.Answer, "99th percentile of measured") {
		t.Fatalf("tail fell through to the glossary: %s", tail.Answer)
	}

	fraction := ask("failure fraction of write operations for the base run")
	if !strings.Contains(fraction.Answer, fixtureBaseline) || !strings.Contains(fraction.Answer, "25") || strings.Contains(fraction.Answer, "CANARY") {
		t.Fatalf("fraction: %s", fraction.Answer)
	}

	iqr := ask("median and iqr of write iops among runs comparable to the base run")
	if !strings.Contains(iqr.Answer, "95") || !strings.Contains(iqr.Answer, "12.75") || !strings.Contains(iqr.Answer, "not a pooled percentile") {
		t.Fatalf("iqr: %s", iqr.Answer)
	}
}

func TestAskListFollowUpUnknownAndCompound(t *testing.T) {
	runs := []catalogRun{
		{ID: "base", Workload: "write-verify", Phases: []catalogPhase{askPhase(10, 1, 2, 0)}},
		{ID: "other", Workload: "mock", Phases: []catalogPhase{askPhase(4, 1, 2, 0)}},
	}
	one := executeAsk(nil, resolveAskIntent(matchAskQuestion("create iops for the last 1 run"), runs), runs)
	if strings.Contains(one.Answer, "Which statistic") || !strings.Contains(one.Answer, "10") {
		t.Fatalf("last 1: %s", one.Answer)
	}
	list := executeAsk(nil, resolveAskIntent(matchAskQuestion("list each create iops for the last 2 runs"), runs), runs)
	if strings.Contains(list.Answer, "Which statistic") || !strings.Contains(list.Answer, "10") || !strings.Contains(list.Answer, "4") {
		t.Fatalf("list: %s", list.Answer)
	}
	followed := expandFollowUp("What about VERIFY?", []string{"average CREATE IOPS for the last 5 runs"})
	if !strings.Contains(strings.ToLower(followed), "verify") || strings.Contains(strings.ToLower(followed), "create") {
		t.Fatalf("follow-up: %s", followed)
	}
	missing := resolveAskIntent(matchAskQuestion("what is create p99 for mt-not-in-catalog/missing"), runs)
	resp := clarifyIntent(missing)
	if missing.Missing != askMissingNotFound || !strings.Contains(resp.Answer, "Run not found") || strings.Contains(resp.Answer, "two catalog runs") {
		t.Fatalf("unknown run: %#v %s", missing, resp.Answer)
	}
	both, ok := compoundAsk(nil, "How many catalog runs are there and what is the average CREATE IOPS of the last 2 runs?", runs)
	if !ok || !strings.Contains(both.Answer, "2 runs") || !strings.Contains(both.Answer, "7") {
		t.Fatalf("compound: ok=%v %s", ok, both.Answer)
	}
	countOnly := matchAskQuestion("how many catalog runs are there")
	if countOnly.Tool != askToolSummary {
		t.Fatalf("plain count changed: %#v", countOnly)
	}
}

func TestAskCoverageUsesEligiblePopulation(t *testing.T) {
	verify := catalogPhase{Key: "VERIFY", OpType: "READ", Step: "verify", Successful: 10, Failed: 0}
	// No recorded plan: the workload name must not invent an eligible population.
	runs := []catalogRun{
		{ID: "wv-present", Workload: "write-verify", S3Driver: "default", Phases: []catalogPhase{verify}},
		{ID: "wv-present-2", Workload: "write-verify", S3Driver: "default", Phases: []catalogPhase{verify}},
		{ID: "wv-missing", Workload: "write-verify", S3Driver: "default"},
		{ID: "mock-1", Workload: "mock", S3Driver: "mock"},
		{ID: "mock-2", Workload: "mock", S3Driver: "mock"},
		{ID: "unknown", Workload: ""},
	}
	intent := resolveAskIntent(matchAskQuestion("how many runs are missing the verify phase"), runs)
	if intent.Tool != askToolAnalyze || intent.Analysis != askAnalysisCoverage || intent.Op != askOpVerify {
		t.Fatalf("intent %#v", intent)
	}
	resp := executeAsk(nil, intent, runs)
	if !strings.Contains(resp.Answer, "VERIFY totals are recorded on 2 of 6 runs") || !strings.Contains(resp.Answer, "expectation is unknown") {
		t.Fatalf("coverage: %s", resp.Answer)
	}
	if strings.Contains(resp.Answer, "eligible") || strings.Contains(resp.Answer, "of 58") || strings.Contains(resp.Answer, "do not include this phase") {
		t.Fatalf("coverage used a workload-name population: %s", resp.Answer)
	}
	if strings.Contains(resp.Answer, "DELETE") {
		t.Fatalf("a verify-only question mentioned DELETE: %s", resp.Answer)
	}
}

func TestAskCoverageUsesRecordedPlanWhenPresent(t *testing.T) {
	verify := catalogPhase{Key: "VERIFY", OpType: "READ", Step: "verify", Successful: 10, Failed: 0}
	create := catalogPhase{Key: "CREATE", OpType: "CREATE", Step: "create", Successful: 10, Failed: 0}
	// expectedStepIds are the contract: write-verify plans VERIFY unless the
	// recorded plan omits it, and mock plans only the steps they list.
	planned := func(id, workload string, roles []string, phases ...catalogPhase) catalogRun {
		return catalogRun{ID: id, Workload: workload, PlanKnown: true, ExpectedRoles: roles, Phases: phases}
	}
	runs := []catalogRun{
		planned("wv-1", "write-verify", []string{askOpWrite, askOpVerify}, create, verify),
		planned("wv-2", "write-verify", []string{askOpWrite, askOpVerify}, create, verify),
		planned("wv-absent", "write-verify", []string{askOpWrite, askOpVerify}, create),
		planned("mock-1", "mock", []string{askOpWrite}, create),
		planned("mock-2", "mock", []string{askOpWrite}, create),
	}
	resp := executeAsk(nil, resolveAskIntent(matchAskQuestion("how many runs are missing the verify phase"), runs), runs)
	if !strings.Contains(resp.Answer, "VERIFY totals are recorded on 2 of 5 runs") || !strings.Contains(resp.Answer, "expects VERIFY on 3 runs and it is absent on 1") {
		t.Fatalf("planned verify: %s", resp.Answer)
	}
	if strings.Contains(resp.Answer, "workloads do not include") || strings.Contains(resp.Answer, "of 58") {
		t.Fatalf("planned verify used a name heuristic: %s", resp.Answer)
	}
	// A recorded DELETE total is kept even when the plan did not list cleanup.
	kept := planned("wv-cleanup", "write-verify", []string{askOpWrite, askOpVerify}, create, verify, catalogPhase{Key: "DELETE", OpType: "DELETE", Step: "delete", Successful: 1})
	keptResp := executeAsk(nil, resolveAskIntent(matchAskQuestion("why are DELETE entries missing in my last 5 runs?"), []catalogRun{kept}), []catalogRun{kept})
	if !strings.Contains(keptResp.Answer, "DELETE totals are recorded on 1 of 1") || !strings.Contains(keptResp.Answer, "still have recorded DELETE totals") {
		t.Fatalf("recorded delete outside the plan was dropped: %s", keptResp.Answer)
	}
}

func TestAskCoverageReportsEveryNamedPhase(t *testing.T) {
	// Sanitized shape of the newest five VM runs: four mock CREATE totals and
	// one write-verify run that also recorded VERIFY and DELETE. No expectedStepIds
	// are in that proof, so expectation stays unknown. Counts are this fixture's.
	create := func(iops float64) catalogPhase {
		return catalogPhase{Key: "CREATE", OpType: "CREATE", Step: "create", IOPS: floatPtr(iops), Successful: 1}
	}
	mock := func(id string, iops float64) catalogRun {
		return catalogRun{ID: id, Workload: "mock", S3Driver: "mock", Phases: []catalogPhase{create(iops)}}
	}
	s3 := catalogRun{
		ID: "mt-dashboard-20261030T222341-3c9623c9/dashboard-20261030.222341.182", Workload: "write-verify", S3Driver: "default",
		Phases: []catalogPhase{
			create(10.79447322970639),
			{Key: "VERIFY", OpType: "READ", Step: "verify", IOPS: floatPtr(22.06531332744925), Successful: 1},
			{Key: "DELETE", OpType: "DELETE", Step: "delete", IOPS: floatPtr(268.81720430107526), Successful: 1},
		},
	}
	runs := []catalogRun{
		mock("mt-dashboard-20261031T214833-c694c256/dashboard-20261031.214833.020", 961.5384615384615),
		mock("mt-dashboard-20261031T214053-19850dcf/dashboard-20261031.214053.663", 961.5384615384615),
		mock("mt-dashboard-20261030T225251-ec647855/dashboard-20261030.225251.774", 1000),
		mock("mt-dashboard-20261030T224755-f3b74446/dashboard-20261030.224755.304", 925.925925925926),
		s3,
	}
	order := []struct{ q, first, second string }{
		{"Why are VERIFY and DELETE entries missing in my last 5 runs?", "VERIFY totals are recorded on 1 of 5", "DELETE totals are recorded on 1 of 5"},
		{"why are delete and verify phases missing from my last 5 runs?", "DELETE totals are recorded on 1 of 5", "VERIFY totals are recorded on 1 of 5"},
	}
	for _, item := range order {
		intent := resolveAskIntent(matchAskQuestion(item.q), runs)
		if intent.Tool != askToolAnalyze || intent.Analysis != askAnalysisCoverage || intent.LastN != 5 || len(intent.Ops) != 2 {
			t.Fatalf("%s intent %#v", item.q, intent)
		}
		resp := executeAsk(nil, intent, runs)
		first := strings.Index(resp.Answer, item.first)
		second := strings.Index(resp.Answer, item.second)
		if first < 0 || second < 0 || first > second {
			t.Fatalf("%s order: %s", item.q, resp.Answer)
		}
		if strings.Contains(resp.Answer, "0 of 0") || strings.Contains(resp.Answer, "do not include this phase") || strings.Contains(resp.Answer, "of 58") {
			t.Fatalf("%s discarded the recorded phase: %s", item.q, resp.Answer)
		}
		if !strings.Contains(resp.Answer, "expectation is unknown") || !strings.Contains(resp.Answer, "cannot determine whether these absent totals were expected") || !strings.Contains(resp.Answer, "not zero") || !strings.Contains(resp.Answer, "No cause was assigned") {
			t.Fatalf("%s caveat: %s", item.q, resp.Answer)
		}
		if strings.Contains(resp.Answer, "are not missing measurements") {
			t.Fatalf("%s overstated the unknown plan: %s", item.q, resp.Answer)
		}
	}
	single := executeAsk(nil, resolveAskIntent(matchAskQuestion("why are DELETE entries missing in my last 5 runs?"), runs), runs)
	if !strings.Contains(single.Answer, "DELETE totals are recorded on 1 of 5") || strings.Contains(single.Answer, "0 of 0") || strings.Contains(single.Answer, "VERIFY totals") {
		t.Fatalf("single delete: %s", single.Answer)
	}
	catalogQ := "How many catalog runs are missing DELETE totals?"
	catalogIntent := resolveAskIntent(matchAskQuestion(catalogQ), runs)
	if catalogIntent.Tool != askToolAnalyze || catalogIntent.Analysis != askAnalysisCoverage || catalogIntent.Op != askOpDelete || !catalogIntent.All {
		t.Fatalf("catalog delete intent %#v", catalogIntent)
	}
	catalog := executeAsk(nil, catalogIntent, runs)
	if !strings.Contains(catalog.Answer, "DELETE totals are recorded on 1 of 5") || strings.Contains(catalog.Answer, "The results catalog has") || strings.Contains(catalog.Answer, "58") {
		t.Fatalf("catalog delete: %s", catalog.Answer)
	}
	both := "Why are VERIFY and DELETE entries missing in my last 5 runs?"
	if !dropsAskedPhase(both, askIntent{Tool: askToolSummary}) || !dropsAskedPhase(both, askIntent{Tool: askToolAnalyze, Analysis: askAnalysisIQR}) {
		t.Fatal("an unrelated rewrite must not replace phase coverage")
	}
	if !dropsAskedPhase(both, askIntent{Analysis: askAnalysisCoverage, Op: askOpVerify, Ops: []string{askOpVerify}}) {
		t.Fatal("dropping DELETE must be detected")
	}
	if !dropsAskedPhase(both, askIntent{Analysis: askAnalysisCoverage, Ops: []string{askOpDelete, askOpVerify}}) {
		t.Fatal("reversed phase order must be detected")
	}
	if dropsAskedPhase(both, askIntent{Analysis: askAnalysisCoverage, Op: askOpVerify, Ops: []string{askOpVerify, askOpDelete}}) {
		t.Fatal("the original phase order is not a drop")
	}
	if dropsAskedPhase("how many runs are missing the verify phase", askIntent{Analysis: askAnalysisCoverage, Op: askOpVerify, Ops: []string{askOpVerify}}) {
		t.Fatal("a single-phase question is not a dropped phase")
	}
	if !dropsAskedPhase(catalogQ, askIntent{Tool: askToolSummary}) {
		t.Fatal("catalog count must not replace a DELETE coverage question")
	}
}

func TestUnrecognizedExpectedStepsStayUnknown(t *testing.T) {
	var unrecognized catalogRun
	applyParams(&unrecognized, runParams{ExpectedSteps: []string{"job-001-setup", "job-002-custom"}})
	unrecognized.ID = "custom-steps"
	unrecognized.Workload = "write-verify"
	if unrecognized.PlanKnown || len(unrecognized.ExpectedRoles) != 0 || !unrecognized.UnparsedPlan {
		t.Fatalf("unrecognized suffixes became an empty plan: %+v", unrecognized)
	}
	var empty catalogRun
	applyParams(&empty, runParams{})
	if empty.PlanKnown || empty.UnparsedPlan || len(empty.ExpectedRoles) != 0 {
		t.Fatalf("empty plan list must stay unknown: %+v", empty)
	}
	resp := executeAsk(nil, resolveAskIntent(matchAskQuestion("why are DELETE entries missing in my last 5 runs?"), []catalogRun{unrecognized}), []catalogRun{unrecognized})
	if !strings.Contains(resp.Answer, "DELETE totals are recorded on 0 of 1") || !strings.Contains(resp.Answer, "cannot determine whether these absent totals were expected") {
		t.Fatalf("unparsed plan: %s", resp.Answer)
	}
	if strings.Contains(resp.Answer, "does not list DELETE") || strings.Contains(resp.Answer, "expects DELETE on 0") || strings.Contains(resp.Answer, "are not missing measurements") {
		t.Fatalf("unparsed plan was treated as excluding DELETE: %s", resp.Answer)
	}
}

func TestAskThreadAndSizeFiltersDoNotFallThrough(t *testing.T) {
	runs := []catalogRun{
		{ID: "one", Workload: "write-verify", S3Driver: "default", Threads: 1, ObjectSize: "1MiB", Phases: []catalogPhase{askPhase(10, 100, 400, 0)}},
		{ID: "two", Workload: "write-verify", S3Driver: "default", Threads: 2, ObjectSize: "1MiB", Phases: []catalogPhase{askPhase(100, 100, 400, 0)}},
	}
	one := executeAsk(nil, resolveAskIntent(matchAskQuestion("average write iops for 1 thread"), runs), runs)
	if !strings.Contains(one.Answer, "10") || strings.Contains(one.Answer, "100 op") {
		t.Fatalf("threads=1 fell through: %s", one.Answer)
	}
	none := executeAsk(nil, resolveAskIntent(matchAskQuestion("average write iops across all runs with 10000 threads"), runs), runs)
	if !strings.Contains(none.Answer, "threads=10000") || strings.Contains(none.Answer, "55") {
		t.Fatalf("10000 threads was not a no-match: %s", none.Answer)
	}
	size := executeAsk(nil, resolveAskIntent(matchAskQuestion("average write iops across all runs with 1tib objects"), runs), runs)
	if !strings.Contains(size.Answer, "1TiB") || strings.Contains(size.Answer, "55") {
		t.Fatalf("TiB filter fell through: %s", size.Answer)
	}
}

func TestAskMixedDriversAreNamed(t *testing.T) {
	runs := []catalogRun{
		{ID: "m1", Workload: "mock", S3Driver: "mock", Phases: []catalogPhase{askPhase(1000, 1, 2, 0)}},
		{ID: "m2", Workload: "mock", S3Driver: "mock", Phases: []catalogPhase{askPhase(1000, 1, 2, 0)}},
		{ID: "m3", Workload: "mock", S3Driver: "mock", Phases: []catalogPhase{askPhase(1000, 1, 2, 0)}},
		{ID: "m4", Workload: "mock", S3Driver: "mock", Phases: []catalogPhase{askPhase(1000, 1, 2, 0)}},
		{ID: "s3", Workload: "write-verify", S3Driver: "default", Phases: []catalogPhase{askPhase(100, 1, 2, 0)}},
	}
	resp := executeAsk(nil, resolveAskIntent(matchAskQuestion("average write iops across the last 5 runs"), runs), runs)
	if !strings.Contains(resp.Answer, "mixes 4 mock and 1 S3") {
		t.Fatalf("mix warning missing: %s", resp.Answer)
	}
}

func TestAskRefusesUnscopedSubstitutes(t *testing.T) {
	runs := []catalogRun{{ID: "only", Workload: "write-verify", Threads: 2, Phases: []catalogPhase{askPhase(221000, 1, 2, 0)}}}
	for _, question := range []string{
		"per client write iops in the last 5 runs",
		"what http errors are in the log",
		"eta for the current run",
		"did the hardware version cause the biggest regression versus the base run",
	} {
		resp := executeAsk(nil, resolveAskIntent(matchAskQuestion(question), runs), runs)
		if strings.Contains(resp.Answer, "221000") || resp.Intent != askToolAnalyze {
			t.Fatalf("%q answered with a substitute total: %s %#v", question, resp.Answer, resp)
		}
	}
}
