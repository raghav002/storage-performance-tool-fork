package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAggregateOmitsMissingAndKeepsRecordedZero(t *testing.T) {
	ten := 10.0
	runs := []catalogRun{
		{ID: "measured", Phases: []catalogPhase{{Key: phaseCreate, OpType: phaseCreate, Step: "create", IOPS: &ten, Failed: 0, SourceFile: "measured.metrics.total.csv"}}},
		{ID: "gap", Phases: []catalogPhase{{Key: phaseCreate, OpType: phaseCreate, Step: "create", Failed: 0, SourceFile: "gap.metrics.total.csv"}}},
		{ID: "absent"},
	}
	iops := aggregateAsk(askIntent{Tool: askToolAggregate, Metric: metricIOPS, Stat: askStatAverage, RunIDs: []string{"measured", "gap", "absent"}}, runs)
	summary := summaryBy(t, iops.Summaries, metricIOPS)
	if summary.Status != askStatusPresent || summary.Value == nil || *summary.Value != 10 || summary.Included != 1 || summary.Missing != 2 {
		t.Fatalf("iops summary %#v", summary)
	}
	if strings.Contains(iops.Answer, "average is 0") || strings.Contains(iops.Answer, "is 0") {
		t.Fatalf("missing iops was described as zero: %s", iops.Answer)
	}
	failed := aggregateAsk(askIntent{Tool: askToolAggregate, Metric: metricFailed, Stat: askStatAverage, RunIDs: []string{"measured", "absent"}}, runs)
	failedSummary := summaryBy(t, failed.Summaries, metricFailed)
	if failedSummary.Included != 1 || failedSummary.Missing != 1 || failedSummary.Value == nil || *failedSummary.Value != 0 {
		t.Fatalf("recorded zero failed count mixed with a missing run: %#v", failedSummary)
	}
	empty := aggregateAsk(askIntent{Tool: askToolAggregate, Metric: metricIOPS, Stat: askStatSum, RunIDs: []string{"gap", "absent"}}, runs)
	emptySummary := summaryBy(t, empty.Summaries, metricIOPS)
	if emptySummary.Status != askStatusMissing || emptySummary.Value != nil {
		t.Fatalf("sum of missing values = %#v", emptySummary)
	}
}

func TestAggregateLastFiveUsesFixtureTotals(t *testing.T) {
	a := newCatalogApp(t)
	runs, _ := a.scanCatalog()
	resp := aggregateAsk(askIntent{Tool: askToolAggregate, Metric: metricIOPS, Stat: askStatAverage, LastN: 5, Op: askOpWrite}, runs)
	summary := summaryBy(t, resp.Summaries, metricIOPS)
	if summary.Value == nil || summary.Included == 0 || summary.Missing == 0 {
		t.Fatalf("expected a partial window with both present and missing runs: %#v", summary)
	}
	var total float64
	var present, missing int
	for _, point := range resp.Provenance {
		if point.Metric != metricIOPS || point.Phase != phaseCreate {
			continue
		}
		if point.Status == askStatusMissing {
			missing++
			if point.Value != nil {
				t.Fatalf("missing point has a value: %#v", point)
			}
			continue
		}
		present++
		total += *point.Value
	}
	if present != summary.Included || missing != summary.Missing {
		t.Fatalf("provenance %d/%d summary %#v", present, missing, summary)
	}
	if *summary.Value != total/float64(present) {
		t.Fatalf("average %v is not the mean of %v", *summary.Value, total/float64(present))
	}
	for _, id := range []string{fixturePartial, fixtureMalformed} {
		if !provenanceMissing(resp.Provenance, id, metricIOPS) && !windowExcludes(runs, 5, id) {
			t.Fatalf("%s should be missing or outside the newest 5", id)
		}
	}
}

func TestCompareUsesExistingThresholdAndDoesNotZeroFill(t *testing.T) {
	a := newCatalogApp(t)
	runs, _ := a.scanCatalog()
	resp := compareAsk(a, askIntent{Tool: askToolCompare, Metric: metricIOPS, Op: askOpWrite, RunA: fixtureBaseline, RunB: fixtureRegressed}, runs)
	row := compareBy(t, resp.Comparisons, phaseCreate, metricIOPS)
	if row.Status != askStatusPresent || row.Baseline == nil || row.Value == nil || *row.Baseline != 100 || *row.Value != 80 || row.Flag != flagRegressed {
		t.Fatalf("baseline vs regressed: %#v", row)
	}
	if row.DeltaPct == nil || *row.DeltaPct != -20 {
		t.Fatalf("delta %#v", row.DeltaPct)
	}
	wide := compareAsk(a, askIntent{Tool: askToolCompare, Metric: metricBandwidth, Op: askOpWrite, RunA: fixtureBaseline, RunB: fixtureThreads}, runs)
	wideRow := compareBy(t, wide.Comparisons, phaseCreate, metricBandwidth)
	if wideRow.Flag != "not_comparable" || wideRow.Baseline == nil || *wideRow.Baseline != 100 || wideRow.Value == nil || *wideRow.Value != 300 {
		t.Fatalf("different threads should stay not comparable with both numbers: %#v", wideRow)
	}
	gap := compareAsk(a, askIntent{Tool: askToolCompare, Metric: askMetricThroughput, Op: askOpWrite, RunA: fixtureBaseline, RunB: fixturePartial}, runs)
	for _, row := range gap.Comparisons {
		if row.Status != askStatusMissing || row.Value != nil {
			t.Fatalf("partial run was given a number: %#v", row)
		}
	}
	if strings.Contains(gap.Answer, "999999") {
		t.Fatal(gap.Answer)
	}
}

func TestWarningsListRecordedFailuresAndNotMissingRuns(t *testing.T) {
	a := newCatalogApp(t)
	runs, _ := a.scanCatalog()
	writeWarningFile(t, a, "mt-saved", runWarning{Code: warnMetricsGap, Severity: levelWarn, Observed: "No live sample.", Source: sourceLiveMetrics, Metric: "samples"})
	resp := warningsAsk(a, askIntent{Tool: askToolWarnings, Scope: askScopeAll}, runs)
	sawSaved, sawFailed, sawPartial := false, false, false
	for _, row := range resp.Warnings {
		if row.RunID == "mt-saved" && row.Code == warnMetricsGap {
			sawSaved = true
		}
		if row.RunID == fixtureRegressed && row.Code == warnFailedOps {
			sawFailed = true
		}
		if row.RunID == fixturePartial {
			sawPartial = true
		}
	}
	if !sawSaved || !sawFailed || sawPartial {
		t.Fatalf("saved %v failed %v partial listed %v; %#v", sawSaved, sawFailed, sawPartial, resp.Warnings)
	}
}

func TestLiveReadBandwidthComesFromTheSample(t *testing.T) {
	a := newPollingApp(t)
	holdPollingLock(t, a)
	a.activeJob = pollingJob(a)
	const bandwidth = 42.0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		entry := pollingEntry("READ", 12, 0)
		entry["sample_ts"] = time.Now().UTC().Format(time.RFC3339Nano)
		entry["bandwidth"] = map[string]any{"bytes_total": 1048576, "bytes_rate_last": bandwidth * 1024 * 1024}
		_ = json.NewEncoder(w).Encode(entry)
	}))
	t.Cleanup(srv.Close)
	a.metricsURL = srv.URL
	resp := liveAsk(a, askIntent{Tool: askToolLive, Metric: metricBandwidth, Op: askOpRead})
	point := resp.Provenance[0]
	if point.Status != askStatusPresent || point.Value == nil || *point.Value != bandwidth || point.RunID != pollingRunID {
		t.Fatalf("live read bandwidth: %#v answer %s", resp.Provenance, resp.Answer)
	}
	if !strings.Contains(resp.Answer, "42") || !strings.Contains(resp.Window, "live") {
		t.Fatalf("answer %s window %s", resp.Answer, resp.Window)
	}
	write := liveAsk(a, askIntent{Tool: askToolLive, Metric: metricBandwidth, Op: askOpWrite})
	if write.Provenance[0].Status != askStatusMissing || write.Provenance[0].Value != nil || strings.Contains(write.Answer, "42") {
		t.Fatalf("write was filled from the read sample: %#v %s", write.Provenance, write.Answer)
	}
}

func TestLiveQuestionWithoutARunIsMissing(t *testing.T) {
	a := newCatalogApp(t)
	resp := liveAsk(a, askIntent{Tool: askToolLive, Metric: metricBandwidth, Op: askOpRead})
	if resp.Provenance[0].Status != askStatusMissing || resp.Provenance[0].Value != nil || strings.Contains(resp.Answer, "0 MiB") {
		t.Fatalf("%#v %s", resp.Provenance, resp.Answer)
	}
}

func summaryBy(t *testing.T, summaries []askSummary, metric string) askSummary {
	t.Helper()
	for _, summary := range summaries {
		if summary.Phase == phaseCreate && summary.Metric == metric {
			return summary
		}
	}
	t.Fatalf("no CREATE summary for %s in %#v", metric, summaries)
	return askSummary{}
}

func compareBy(t *testing.T, rows []askCompareRow, phase, metric string) askCompareRow {
	t.Helper()
	for _, row := range rows {
		if row.Phase == phase && row.Metric == metric {
			return row
		}
	}
	t.Fatalf("no comparison %s %s in %#v", phase, metric, rows)
	return askCompareRow{}
}

func provenanceMissing(points []askPoint, runID, metric string) bool {
	for _, point := range points {
		if point.RunID == runID && point.Metric == metric && point.Status == askStatusMissing {
			return true
		}
	}
	return false
}

func windowExcludes(runs []catalogRun, n int, id string) bool {
	if n > len(runs) {
		n = len(runs)
	}
	for _, run := range runs[:n] {
		if run.ID == id {
			return false
		}
	}
	return true
}

func writeWarningFile(t *testing.T, a *app, runID string, warning runWarning) {
	t.Helper()
	a.saveRunWarnings(runID, []runWarning{warning})
	if len(a.loadRunWarningStructs(runID)) != 1 {
		t.Fatalf("warning file for %s was not saved", runID)
	}
}
