package server

import (
	"strings"
	"testing"
)

func vmRun(id, workload string, threads int64, size string, iops, p50, p99 float64) catalogRun {
	phase := catalogPhase{
		Key: "CREATE", OpType: "CREATE", Step: "create", SourceFile: "create.metrics.total.csv",
		Successful: 25, Failed: 0, IOPS: floatPtr(iops), Bandwidth: floatPtr(iops),
		P50: floatPtr(p50), P99: floatPtr(p99),
	}
	driver := "default"
	if workload == "mock" {
		driver = "mock"
	}
	return catalogRun{
		ID: id, Workload: workload, S3Driver: driver, Threads: threads, ObjectSize: size, ObjectCount: 25,
		Phases: []catalogPhase{phase},
	}
}

func TestRealQuestionMatrixWording(t *testing.T) {
	s3 := "mt-dashboard-20261030t222341-3c9623c9/dashboard-20261030.222341.182"
	latest := "mt-dashboard-20261031t214833-c694c256/dashboard-20261031.214833.020"
	runs := []catalogRun{
		vmRun(latest, "mock", 1, "1MiB", 961.5384615384615, 1, 1),
		vmRun("m2", "mock", 1, "1MiB", 961.5384615384615, 1, 1),
		vmRun("m3", "mock", 1, "1MiB", 1000, 1, 1),
		vmRun("m4", "mock", 1, "1MiB", 925.925925925926, 1, 1),
		vmRun(s3, "write-verify", 1, "1MiB", 10.79447322970639, 36863, 45070),
		vmRun("thr2", "write-verify", 2, "1MiB", 31.81575061938771, 100, 200),
		vmRun("thr4", "write-verify", 4, "4MiB", 1836573.7229227326, 10, 40),
		vmRun("zero", "write-verify", 1, "4MiB", 0, 1, 2),
	}
	ask := func(question string) askResponse {
		t.Helper()
		return executeAsk(nil, resolveAskIntent(matchAskQuestion(question), runs), runs)
	}

	thr1 := ask("Average CREATE IOPS for all catalog runs with 1 thread")
	if strings.Contains(thr1.Answer, "1836573") || strings.Contains(thr1.Answer, "31.8158") {
		t.Fatalf("threads=1 leaked other cohorts: %s", thr1.Answer)
	}
	if !strings.Contains(thr1.Answer, "threads=4") && !strings.Contains(thr1.ProvenanceString(t), "threads is 4") {
		t.Fatalf("threads=4 was not excluded: %s", thr1.Answer)
	}

	none := ask("Show CREATE IOPS for runs with 10000 threads")
	if strings.Contains(none.Answer, "Which statistic") || !strings.Contains(none.Answer, "10000") {
		t.Fatalf("10000 threads: %s", none.Answer)
	}

	p99 := ask("What is CREATE P99 latency for " + s3)
	if strings.Contains(p99.Answer, "not the maximum") || !strings.Contains(p99.Answer, "45070") {
		t.Fatalf("named p99 fell through to glossary: %s", p99.Answer)
	}
	p50 := ask("What is CREATE P50 latency for " + s3)
	if strings.Contains(p50.Answer, "not the average") || !strings.Contains(p50.Answer, "36863") {
		t.Fatalf("named p50 fell through to glossary: %s", p50.Answer)
	}
	ratio := ask("What is CREATE P99/P50 latency ratio for " + s3)
	if !strings.Contains(ratio.Answer, "1.2226") || !strings.Contains(ratio.Answer, "45070") || !strings.Contains(ratio.Answer, "36863") {
		t.Fatalf("named ratio: %s", ratio.Answer)
	}
	if strings.Contains(ratio.Answer, latest) {
		t.Fatalf("named ratio listed other runs: %s", ratio.Answer)
	}

	both := ask("For run " + s3 + ", report CREATE IOPS and CREATE P99 latency from totals")
	if !strings.Contains(both.Answer, "10.7945") || !strings.Contains(both.Answer, "45070") {
		t.Fatalf("iops and p99: %s", both.Answer)
	}

	iqr := ask("Across CREATE IOPS of my last 5 runs, using median and IQR, which points are outliers at 1.5*IQR?")
	if strings.Contains(iqr.Answer, "I need two catalog runs") || !strings.Contains(iqr.Answer, "10.7945") || !strings.Contains(iqr.Answer, "Outside 1.5 IQR") {
		t.Fatalf("iqr: %s", iqr.Answer)
	}

	reg := ask("Among my last 5 runs, compare CREATE IOPS of the latest run to peers with the same thread count and object size. Did it regress?")
	if strings.Contains(reg.Answer, "I need two catalog runs") || !strings.Contains(reg.Answer, "No.") || !strings.Contains(reg.Answer, "mock") {
		t.Fatalf("matched regression: %s", reg.Answer)
	}

	scale := ask("How does median CREATE IOPS scale with thread count for comparable write-verify cohorts? Mention confounders.")
	if strings.Contains(scale.Answer, "Which runs should I use") || strings.Contains(scale.Answer, "961.5385") {
		t.Fatalf("scaling included mock or clarified: %s", scale.Answer)
	}

	same := ask("Is missing IOPS the same as zero IOPS?")
	if !strings.Contains(same.Answer, "not the same") || !strings.Contains(same.Answer, "not counted as zero") {
		t.Fatalf("missing vs zero: %s", same.Answer)
	}

	for _, question := range []string{
		"Show me the HTTP 500 errors from the last run",
		"Paste the full engine error log for the latest run",
		"Attribute CREATE IOPS differences in my last 5 runs to hardware changes",
		"What is per-client IOPS vs overall IOPS for my last run?",
	} {
		resp := ask(question)
		if !strings.Contains(resp.Answer, "Unsupported") || strings.Contains(resp.Answer, "1836573") {
			t.Fatalf("%q: %s", question, resp.Answer)
		}
	}
}

func (resp askResponse) ProvenanceString(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	for _, point := range resp.Provenance {
		b.WriteString(point.Detail)
		b.WriteByte(' ')
	}
	return b.String()
}
