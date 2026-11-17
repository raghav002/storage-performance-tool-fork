package server

import (
	"os"
	"testing"
)

// askEvalCases are realistic questions and the intent the offline router must produce.
// Numeric checks run against the fixture catalog, not against a language model.
var askEvalCases = []struct {
	q        string
	tool     string
	metric   string
	stat     string
	op       string
	lastN    int
	all      bool
	scope    string
	missing  string
	labelA   string
	labelB   string
	newest   bool
	reportID string
	order    string
	topN     int
	derive   string
	convert  string
	threads  int
	since    string
}{
	{q: "what does p99 latency mean?", tool: askToolExplain, metric: "p99"},
	{q: "what does p50 latency mean?", tool: askToolExplain, metric: "p50"},
	{q: "what is IOPS?", tool: askToolExplain, metric: "iops"},
	{q: "explain bandwidth", tool: askToolExplain, metric: "bandwidth"},
	{q: "what does throughput mean?", tool: askToolExplain, metric: "throughput"},
	{q: "what is a failed operation?", tool: askToolExplain, metric: "failed_ops"},
	{q: "what does corrupt objects mean?", tool: askToolExplain, metric: "corrupt_ops"},
	{q: "what does no data mean?", tool: askToolExplain, metric: "data_status"},
	{q: "what does a metrics gap mean?", tool: askToolExplain, metric: "metrics_gap"},
	{q: "what does fleet partial mean?", tool: askToolExplain, metric: "fleet_partial"},
	{q: "define sample delayed", tool: askToolExplain, metric: "sample_delayed"},
	{q: "what was the average IOPS across my last 5 runs?", tool: askToolAggregate, metric: metricIOPS, stat: askStatAverage, lastN: 5},
	{q: "average read bandwidth over the last 3 runs", tool: askToolAggregate, metric: metricBandwidth, stat: askStatAverage, op: askOpRead, lastN: 3},
	{q: "what is the max write IOPS in the last 4 runs?", tool: askToolAggregate, metric: metricIOPS, stat: askStatMax, op: askOpWrite, lastN: 4},
	{q: "minimum p99 latency across the last 2 runs", tool: askToolAggregate, metric: metricP99Latency, stat: askStatMin, lastN: 2},
	{q: "sum of failed operations across the last 5 runs", tool: askToolAggregate, metric: metricFailed, stat: askStatSum, lastN: 5},
	{q: "average IOPS", tool: askToolClarify, missing: askMissingWindow},
	{q: "what is the average latency?", tool: askToolClarify, missing: askMissingMetric},
	{q: "compare base and slow throughput", tool: askToolCompare, metric: askMetricThroughput, labelA: "base", labelB: "slow"},
	{q: "compare base and slow", tool: askToolClarify, missing: askMissingMetric},
	{q: "compare run A and run B throughput", tool: askToolClarify, missing: askMissingRuns},
	{q: "what's the current read bandwidth of the live run?", tool: askToolLive, metric: metricBandwidth, op: askOpRead},
	{q: "current write iops", tool: askToolLive, metric: metricIOPS, op: askOpWrite},
	{q: "is the live run active?", tool: askToolLive, metric: askMetricRunStatus},
	{q: "which runs had warnings?", tool: askToolWarnings, scope: askScopeAll},
	{q: "show warnings for the live run", tool: askToolWarnings, scope: askScopeLive},
	{q: "what was the average bandwidth across all runs?", tool: askToolAggregate, metric: metricBandwidth, stat: askStatAverage, all: true},
	{q: "highest bandwidth in the last 5 runs", tool: askToolAggregate, metric: metricBandwidth, stat: askStatMax, lastN: 5},
	{q: "how many runs are in the catalog?", tool: askToolSummary},
	{q: "which run had the highest write IOPS in the last 5?", tool: askToolRank, metric: metricIOPS, op: askOpWrite, lastN: 5, order: askOrderHigh, topN: 1},
	{q: "average p99 of the last 5 read phases", tool: askToolAggregate, metric: metricP99Latency, stat: askStatAverage, op: askOpRead, lastN: 5},
	{q: "what was the bandwidth of the base run?", tool: askToolAggregate, metric: metricBandwidth, stat: askStatReport, labelA: "base"},
	{q: "total successful operations in the last 3 write phases", tool: askToolAggregate, metric: keySuccessfulOps, stat: askStatSum, op: askOpWrite, lastN: 3},
	{q: "compare the two newest runs iops", tool: askToolCompare, metric: metricIOPS, newest: true},
	{q: "did the slow run have corrupt objects?", tool: askToolAggregate, metric: metricCorrupt, stat: askStatReport, labelA: "slow"},
	{q: "what's the minimum read bandwidth across all runs?", tool: askToolAggregate, metric: metricBandwidth, stat: askStatMin, op: askOpRead, all: true},
	{q: "median write iops across the last 5 runs", tool: askToolAggregate, metric: metricIOPS, stat: askStatMedian, op: askOpWrite, lastN: 5},
	{q: "stddev of write iops across all runs", tool: askToolAggregate, metric: metricIOPS, stat: askStatStddev, all: true, op: askOpWrite},
	{q: "90th percentile of write iops across the last 5 runs", tool: askToolAggregate, metric: metricIOPS, stat: askStatP90, op: askOpWrite, lastN: 5},
	{q: "count of runs with write iops in the last 5 runs", tool: askToolAggregate, metric: metricIOPS, stat: askStatCount, op: askOpWrite, lastN: 5},
	{q: "highest p99 latency in the last 5 runs", tool: askToolAggregate, metric: metricP99Latency, stat: askStatMax, lastN: 5},
	{q: "best run by write iops in the last 5", tool: askToolRank, metric: metricIOPS, op: askOpWrite, lastN: 5, order: askOrderHigh, topN: 1},
	{q: "worst 2 runs by read bandwidth across all runs", tool: askToolRank, metric: metricBandwidth, op: askOpRead, all: true, order: askOrderLow, topN: 2},
	{q: "trend of write iops over the last 5 runs", tool: askToolTrend, metric: metricIOPS, op: askOpWrite, lastN: 5},
	{q: "percent change in write iops across the last 4 runs", tool: askToolTrend, metric: metricIOPS, op: askOpWrite, lastN: 4},
	{q: "regression of write iops against the base run over the last 5 runs", tool: askToolTrend, metric: metricIOPS, op: askOpWrite, lastN: 5, labelA: "base"},
	{q: "is the current run faster than the last 5 runs in write iops?", tool: askToolLiveHist, metric: metricIOPS, op: askOpWrite, lastN: 5},
	{q: "is the live read bandwidth above the base run?", tool: askToolLiveHist, metric: metricBandwidth, op: askOpRead, labelA: "base"},
	{q: "details of the base run", tool: askToolDetails, labelA: "base"},
	{q: "write iops per thread for the base run", tool: askToolDerive, metric: metricIOPS, op: askOpWrite, derive: askDerivePerThread, labelA: "base"},
	{q: "read write split of bandwidth for the base run", tool: askToolDerive, metric: metricBandwidth, op: askOpRead, derive: askDeriveReadWrite, labelA: "base"},
	{q: "convert write bandwidth of the base run to mb/s", tool: askToolDerive, metric: metricBandwidth, op: askOpWrite, convert: askConvertMBs, labelA: "base"},
	{q: "convert p99 latency of the base run to ms", tool: askToolDerive, metric: metricP99Latency, convert: askConvertMs, labelA: "base"},
	{q: "average write iops for runs with 2 threads", tool: askToolAggregate, metric: metricIOPS, stat: askStatAverage, op: askOpWrite, all: true, threads: 2},
	{q: "average write iops since 2026-10-20", tool: askToolAggregate, metric: metricIOPS, stat: askStatAverage, op: askOpWrite, all: true, since: "2026-10-20"},
	{q: "what is the median latency?", tool: askToolClarify, missing: askMissingWindow},
	{q: "best run in the last 5", tool: askToolClarify, missing: askMissingMetric},
	{q: "details of the run", tool: askToolClarify, missing: askMissingRuns},
	{q: "is the current run faster than usual in write iops?", tool: askToolClarify, missing: askMissingWindow},
	{q: "sum of corrupt objects across the last 5 runs", tool: askToolAggregate, metric: metricCorrupt, stat: askStatSum, lastN: 5},
	{q: "median read iops across all runs", tool: askToolAggregate, metric: metricIOPS, stat: askStatMedian, op: askOpRead, all: true},
}

func TestAskEvalOfflineIntents(t *testing.T) {
	a := newCatalogApp(t)
	runs, _ := a.scanCatalog()
	if len(askEvalCases) < 60 {
		t.Fatalf("eval set has %d questions", len(askEvalCases))
	}
	for _, tc := range askEvalCases {
		t.Run(tc.q, func(t *testing.T) {
			intent := resolveAskIntent(matchAskQuestion(tc.q), runs)
			if !evalIntentMatches(intent, tc.tool, tc.metric, tc.stat, tc.op, tc.scope, tc.missing, tc.order, tc.derive, tc.convert, tc.since, tc.lastN, tc.topN, tc.threads, tc.all) {
				t.Fatalf("intent %#v", intent)
			}
			if tc.labelA != "" {
				id, n := resolveRunRef(tc.labelA, runs)
				got := ""
				switch {
				case intent.Tool == askToolCompare:
					got = intent.RunA
				case intent.Baseline != "":
					got = intent.Baseline
				case len(intent.RunIDs) == 1:
					got = intent.RunIDs[0]
				}
				if n != 1 || got != id {
					t.Fatalf("run A %s (%d) intent %#v", id, n, intent)
				}
			}
			if tc.labelB != "" {
				id, n := resolveRunRef(tc.labelB, runs)
				if n != 1 || intent.RunB != id {
					t.Fatalf("run B %s intent %#v", id, intent)
				}
			}
			if tc.newest {
				if len(runs) < 2 || intent.RunA != runs[0].ID || intent.RunB != runs[1].ID {
					t.Fatalf("newest pair %#v runs %s %s", intent, runs[0].ID, runs[1].ID)
				}
			}
			checked := a.validatedExecute(intent, runs)
			if checked.Intent != tc.tool {
				t.Fatalf("executed %#v", checked)
			}
		})
	}
}

func evalIntentMatches(intent askIntent, tool, metric, stat, op, scope, missing, order, derive, convert, since string, lastN, topN, threads int, all bool) bool {
	return intent.Tool == tool && intent.Metric == metric && intent.Stat == stat && intent.Op == op && intent.LastN == lastN && intent.All == all && intent.Scope == scope && intent.Missing == missing && intent.Order == order && intent.TopN == topN && intent.Derive == derive && intent.Convert == convert && intent.Threads == threads && intent.Since == since
}

func TestAskEvalExecutesFixtureNumbers(t *testing.T) {
	a := newCatalogApp(t)
	runs, _ := a.scanCatalog()
	resp := a.validatedExecute(resolveAskIntent(matchAskQuestion("compare base and slow throughput"), runs), runs)
	if resp.Intent != askToolCompare {
		t.Fatal(resp.Intent)
	}
	var sawIOPS, sawBandwidth bool
	for _, row := range resp.Comparisons {
		if row.Phase != "CREATE" {
			continue
		}
		if row.Metric == metricIOPS && row.Baseline != nil && *row.Baseline == 100 && row.Value != nil && *row.Value == 80 {
			sawIOPS = true
		}
		if row.Metric == metricBandwidth && row.Baseline != nil && *row.Baseline == 100 && row.Value != nil && *row.Value == 80 {
			sawBandwidth = true
		}
	}
	if !sawIOPS || !sawBandwidth {
		t.Fatalf("throughput was collapsed or misread: %#v", resp.Comparisons)
	}
	listed := a.validatedExecute(resolveAskIntent(matchAskQuestion("what was the bandwidth of the base run?"), runs), runs)
	if !provenanceValue(listed.Provenance, fixtureBaseline, "CREATE", metricBandwidth, 100) {
		t.Fatalf("base bandwidth %#v", listed.Provenance)
	}
}

func TestAskLiveProviderEval(t *testing.T) {
	if os.Getenv("SPITFIRE_ASK_API_KEY") == "" || os.Getenv("SPITFIRE_ASK_MODEL") == "" || os.Getenv("SPITFIRE_ASK_PROVIDER") == "" {
		t.Skip("SPITFIRE_ASK_API_KEY, SPITFIRE_ASK_PROVIDER, and SPITFIRE_ASK_MODEL are not set; live provider calls were not run")
	}
	a := newCatalogApp(t)
	status, resp := postAsk(t, a, "what does p99 latency mean?")
	if status != 200 || resp.Intent != askToolExplain || resp.Mode != askModeModel {
		t.Fatalf("live eval status %d %#v", status, resp)
	}
}

func provenanceValue(points []askPoint, runID, phase, metric string, want float64) bool {
	for _, point := range points {
		if point.RunID == runID && point.Phase == phase && point.Metric == metric && point.Status == askStatusPresent && point.Value != nil && *point.Value == want {
			return true
		}
	}
	return false
}
