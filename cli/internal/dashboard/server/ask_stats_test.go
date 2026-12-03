package server

import (
	"math"
	"strings"
	"testing"
)

func TestAskStatsEdges(t *testing.T) {
	one := 10.0
	two := 30.0
	runs := []catalogRun{
		{ID: "only", Threads: 2, ObjectSize: "1MiB", StartedAt: "2026-10-21T00:00:00Z", Phases: []catalogPhase{{Key: phaseCreate, OpType: phaseCreate, Step: "create", IOPS: &one, Bandwidth: &one, P99: &two, SourceFile: "only.csv"}}},
		{ID: "gap", Threads: 2, ObjectSize: "1MiB", StartedAt: "2026-10-20T00:00:00Z"},
		{ID: "other", Threads: 4, ObjectSize: "4MiB", StartedAt: "2026-10-19T00:00:00Z", Phases: []catalogPhase{{Key: phaseCreate, OpType: phaseCreate, Step: "create", IOPS: &two, Bandwidth: &two, SourceFile: "other.csv"}}},
	}
	median := aggregateAsk(askIntent{Tool: askToolAggregate, Metric: metricIOPS, Stat: askStatMedian, Op: askOpWrite, All: true}, runs)
	got := summaryBy(t, median.Summaries, metricIOPS)
	if got.Included != 2 || got.Missing != 1 || got.Value == nil || *got.Value != 20 {
		t.Fatalf("median %#v", got)
	}
	dev := aggregateAsk(askIntent{Tool: askToolAggregate, Metric: metricIOPS, Stat: askStatStddev, Op: askOpWrite, RunIDs: []string{"only"}}, runs)
	if summaryBy(t, dev.Summaries, metricIOPS).Value != nil {
		t.Fatal("stddev of one run should be missing")
	}
	none := aggregateAsk(askIntent{Tool: askToolAggregate, Metric: metricIOPS, Stat: askStatAverage, Op: askOpWrite, RunIDs: []string{"gap"}}, runs)
	if len(none.Summaries) == 0 || none.Summaries[0].Status != askStatusMissing || none.Summaries[0].Value != nil || strings.Contains(none.Answer, "is 0") {
		t.Fatalf("all missing %#v %s", none.Summaries, none.Answer)
	}
	filtered := aggregateAsk(askIntent{Tool: askToolAggregate, Metric: metricIOPS, Stat: askStatAverage, Op: askOpWrite, All: true, Threads: 2}, runs)
	filt := summaryBy(t, filtered.Summaries, metricIOPS)
	if filt.Included != 1 || filt.Value == nil || *filt.Value != 10 {
		t.Fatalf("thread filter %#v %s", filt, filtered.Answer)
	}
	rank := rankAsk(askIntent{Tool: askToolRank, Metric: metricIOPS, Op: askOpWrite, Order: askOrderHigh, TopN: 1, All: true}, runs)
	if !strings.Contains(rank.Answer, "other") || strings.Contains(rank.Answer, "gap 0") {
		t.Fatal(rank.Answer)
	}
	per := perThreadAsk(askIntent{Tool: askToolDerive, Derive: askDerivePerThread, Metric: metricIOPS, Op: askOpWrite, RunIDs: []string{"only", "gap"}}, runs)
	if !strings.Contains(per.Answer, "5") || !strings.Contains(per.Answer, "missing") {
		t.Fatal(per.Answer)
	}
	conv := convertAsk(askIntent{Tool: askToolDerive, Convert: askConvertMBs, Metric: metricBandwidth, Op: askOpWrite, RunIDs: []string{"only"}}, runs)
	if !strings.Contains(conv.Answer, "MB/s") || !strings.Contains(conv.Answer, "10") {
		t.Fatal(conv.Answer)
	}
	bad := convertAsk(askIntent{Tool: askToolDerive, Convert: askConvertMBs, Metric: metricIOPS, Op: askOpWrite, RunIDs: []string{"only"}}, runs)
	if !strings.Contains(bad.Answer, "cannot be converted") {
		t.Fatal(bad.Answer)
	}
	ms := convertAsk(askIntent{Tool: askToolDerive, Convert: askConvertMs, Metric: metricP99Latency, Op: askOpWrite, RunIDs: []string{"only"}}, runs)
	if !strings.Contains(ms.Answer, "0.03 ms") {
		t.Fatal(ms.Answer)
	}
}

func TestAskLiveHistoryWithoutARun(t *testing.T) {
	a := newCatalogApp(t)
	runs, _ := a.scanCatalog()
	resp := liveVsHistoryAsk(a, askIntent{Tool: askToolLiveHist, Metric: metricBandwidth, Op: askOpRead, LastN: 5}, runs)
	if !strings.Contains(resp.Answer, "no current") || strings.Contains(resp.Answer, "0 MiB") {
		t.Fatal(resp.Answer)
	}
}

func TestAskRunDetailsAndReadWrite(t *testing.T) {
	a := newCatalogApp(t)
	runs, _ := a.scanCatalog()
	details := runDetailsAsk(a, askIntent{Tool: askToolDetails, RunIDs: []string{fixtureBaseline}}, runs)
	if !strings.Contains(details.Answer, "1MiB") || !strings.Contains(details.Answer, "threads 2") || !strings.Contains(details.Answer, "No errors log") {
		t.Fatal(details.Answer)
	}
	split := readWriteAsk(askIntent{Tool: askToolDerive, Derive: askDeriveReadWrite, Metric: metricBandwidth, RunIDs: []string{fixtureBaseline}}, runs)
	if !strings.Contains(split.Answer, "read 130") || !strings.Contains(split.Answer, "write 100") {
		t.Fatal(split.Answer)
	}
	partial := readWriteAsk(askIntent{Tool: askToolDerive, Derive: askDeriveReadWrite, Metric: metricIOPS, RunIDs: []string{fixturePartial}}, runs)
	if !strings.Contains(partial.Answer, "missing") {
		t.Fatal(partial.Answer)
	}
	values := []float64{10, 30}
	if math.Abs(sampleStddevMust(values)-14.142135) > 0.001 {
		t.Fatalf("stddev %v", sampleStddevMust(values))
	}
}

func sampleStddevMust(values []float64) float64 {
	v, ok := sampleStddev(values)
	if !ok {
		return -1
	}
	return v
}
