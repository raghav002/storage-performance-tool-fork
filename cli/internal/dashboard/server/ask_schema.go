package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

var (
	regexpAskDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	regexpAskSize = regexp.MustCompile(`(?i)^[1-9][0-9]{0,6}(KiB|MiB|GiB|TiB|PiB)$`)
)

// Ask tools the model is allowed to select. The server computes every number.
const (
	askToolExplain   = "explain_metric"
	askToolAggregate = "aggregate_metric"
	askToolCompare   = "compare_runs"
	askToolLive      = "live_metric"
	askToolWarnings  = "list_warnings"
	askToolSummary   = "catalog_summary"
	askToolClarify   = "clarify"
	askToolRank      = "rank_runs"
	askToolTrend     = "trend"
	askToolLiveHist  = "live_vs_history"
	askToolDetails   = "run_details"
	askToolDerive    = "derive"
	askToolAnalyze   = "analyze"

	askAnalysisRegression  = "biggest_regression"
	askAnalysisTradeoff    = "throughput_p99"
	askAnalysisScaling     = "thread_scaling"
	askAnalysisTail        = "tail_ratio"
	askAnalysisFailure     = "failure_fraction"
	askAnalysisIQR         = "iqr_outlier"
	askAnalysisCoverage    = "coverage"
	askAnalysisPeers       = "peer_regression"
	askAnalysisUnsupported = "unsupported"

	askStatAverage = "average"
	askStatMin     = "min"
	askStatMax     = "max"
	askStatSum     = "sum"
	askStatReport  = "report"
	askStatMedian  = "median"
	askStatStddev  = "stddev"
	askStatP50     = "p50"
	askStatP90     = "p90"
	askStatP99     = "p99"
	askStatCount   = "count"

	askOrderHigh       = "highest"
	askOrderLow        = "lowest"
	askConvertMBs      = "mb_s"
	askConvertMs       = "ms"
	askDerivePerThread = "per_thread"
	askDeriveReadWrite = "read_write"

	askMetricThroughput = "throughput"
	askMetricRunStatus  = "run_status"

	askStatusPresent = "present"
	askStatusMissing = "missing"
	askStatusDelayed = "delayed"

	askRefNewest = "@newest"
	askRefSecond = "@second"

	askMaxLastN = 50

	askMissingUnknown   = "unknown"
	askMissingWindow    = "window"
	askMissingMetric    = "metric"
	askMissingRuns      = "runs"
	askMissingNotFound  = "not_found"
	askMissingAmbiguous = "ambiguous"
	askMissingPhase     = "phase"
	askMissingStat      = "stat"

	askScopeAll   = "all"
	askScopeLive  = "live"
	askScopeSaved = "saved"

	askOpAny    = "any"
	askOpRead   = "read"
	askOpWrite  = "write"
	askOpCreate = "create"
	askOpVerify = "verify"
	askOpDelete = "delete"

	askErrTimeout = "timeout"
	askErrEmpty   = "empty"
	askPhaseWrite = "WRITE"

	askModeOffline = "offline"
	askModeModel   = "model"
	askModeError   = "error"
)

// askIntent is the only shape the server will execute. Model prose is not an intent.
type askIntent struct {
	Tool       string   `json:"tool"`
	Metric     string   `json:"metric,omitempty"`
	Stat       string   `json:"stat,omitempty"`
	LastN      int      `json:"last_n,omitempty"`
	All        bool     `json:"all,omitempty"`
	Op         string   `json:"op,omitempty"`
	Phase      string   `json:"phase,omitempty"`
	RunIDs     []string `json:"run_ids,omitempty"`
	RunA       string   `json:"run_a,omitempty"`
	RunB       string   `json:"run_b,omitempty"`
	Scope      string   `json:"scope,omitempty"`
	Missing    string   `json:"missing,omitempty"`
	Metrics    []string `json:"metrics,omitempty"`
	Since      string   `json:"since,omitempty"`
	Until      string   `json:"until,omitempty"`
	Threads    int      `json:"threads,omitempty"`
	ObjectSize string   `json:"object_size,omitempty"`
	TopN       int      `json:"top_n,omitempty"`
	Order      string   `json:"order,omitempty"`
	Baseline   string   `json:"baseline,omitempty"`
	Convert    string   `json:"convert,omitempty"`
	Derive     string   `json:"derive,omitempty"`
	// Analysis selects one server-computed engineering check. Unsupported
	// names the refused part and carries no measurement.
	Analysis string `json:"analysis,omitempty"`
	// Ops lists every phase a coverage question named. Op stays the first
	// of those so a single-phase question is unchanged.
	Ops []string `json:"ops,omitempty"`
}

var askExplainTopics = map[string]string{
	"iops":              "IOPS",
	"bandwidth":         "Bandwidth",
	"throughput":        "Throughput",
	"p50":               "P50 latency",
	"p99":               "P99 latency",
	"latency":           "Latency",
	"failed_ops":        "Failed operations",
	"corrupt_ops":       "Corrupt objects",
	"successful_ops":    "Successful operations",
	"data_status":       "Data status",
	"fleet_partial":     "Incomplete fleet aggregate",
	"metrics_gap":       "Telemetry gap",
	"sample_delayed":    "Delayed telemetry",
	"node_no_data":      "Client metrics unavailable",
	"failed_operations": "Failed operations reported",
	"missing_vs_zero":   "Missing versus zero",
}

func askToolSchema() []map[string]any {
	metricEnum := []string{metricIOPS, metricBandwidth, metricP50Latency, metricP99Latency, metricFailed, metricCorrupt, keySuccessfulOps, askMetricThroughput}
	opEnum := []string{"", askOpRead, askOpWrite, askOpVerify, askOpDelete, askOpCreate, askOpAny}
	obj := func(props map[string]any, required []string) map[string]any {
		return map[string]any{"type": "object", "additionalProperties": false, "properties": props, "required": required}
	}
	fn := func(name, desc string, params map[string]any) map[string]any {
		return map[string]any{"type": "function", "function": map[string]any{"name": name, "description": desc, "parameters": params}}
	}
	return []map[string]any{
		fn(askToolExplain, "Define a dashboard metric or warning code. Do not supply numbers.", obj(map[string]any{
			"metric": map[string]any{"type": "string", "enum": keysOf(askExplainTopics)},
		}, []string{"metric"})),
		fn(askToolAggregate, "Select a recorded metric, a statistic, and a run window. The server computes the statistic. Omit the window only when you call clarify instead.", obj(map[string]any{
			"metric":  map[string]any{"type": "string", "enum": metricEnum},
			"stat":    map[string]any{"type": "string", "enum": []string{askStatAverage, askStatMin, askStatMax, askStatSum, askStatReport}},
			"last_n":  map[string]any{"type": "integer", "minimum": 1, "maximum": askMaxLastN},
			"all":     map[string]any{"type": "boolean"},
			"op":      map[string]any{"type": "string", "enum": opEnum},
			"phase":   map[string]any{"type": "string"},
			"run_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		}, []string{"metric", "stat"})),
		fn(askToolCompare, "Compare two catalog run ids on one metric. Use throughput to request IOPS and bandwidth separately. Do not compute the delta.", obj(map[string]any{
			"run_a":  map[string]any{"type": "string"},
			"run_b":  map[string]any{"type": "string"},
			"metric": map[string]any{"type": "string", "enum": metricEnum},
			"op":     map[string]any{"type": "string", "enum": opEnum},
			"phase":  map[string]any{"type": "string"},
		}, []string{"run_a", "run_b", "metric"})),
		fn(askToolLive, "Read one metric from the current live sample. run_status reports whether a run is active and has no performance number.", obj(map[string]any{
			"metric": map[string]any{"type": "string", "enum": append(append([]string{}, metricEnum...), askMetricRunStatus)},
			"op":     map[string]any{"type": "string", "enum": opEnum},
		}, []string{"metric"})),
		fn(askToolWarnings, "List recorded run warnings. scope is all, live, or saved.", obj(map[string]any{
			"scope": map[string]any{"type": "string", "enum": []string{askScopeAll, askScopeLive, askScopeSaved}},
		}, []string{"scope"})),
		fn(askToolSummary, "Count catalog runs. Do not invent totals for metrics.", obj(map[string]any{}, nil)),
		fn(askToolRank, "Rank recorded runs by one metric. highest and lowest are orderings, not guesses about which direction is better.", obj(map[string]any{
			"metric": map[string]any{"type": "string", "enum": metricEnum},
			"order":  map[string]any{"type": "string", "enum": []string{askOrderHigh, askOrderLow}},
			"top_n":  map[string]any{"type": "integer", "minimum": 1, "maximum": 20},
			"last_n": map[string]any{"type": "integer", "minimum": 1, "maximum": askMaxLastN},
			"all":    map[string]any{"type": "boolean"},
			"op":     map[string]any{"type": "string", "enum": opEnum},
		}, []string{"metric", "order"})),
		fn(askToolTrend, "List a metric across a window in time order and the percent change between recorded values.", obj(map[string]any{
			"metric": map[string]any{"type": "string", "enum": metricEnum},
			"last_n": map[string]any{"type": "integer", "minimum": 1, "maximum": askMaxLastN},
			"all":    map[string]any{"type": "boolean"},
			"op":     map[string]any{"type": "string", "enum": opEnum},
		}, []string{"metric"})),
		fn(askToolLiveHist, "Compare the current live sample with recorded runs. The server computes the delta, percent, and percentile.", obj(map[string]any{
			"metric":  map[string]any{"type": "string", "enum": metricEnum},
			"last_n":  map[string]any{"type": "integer", "minimum": 1, "maximum": askMaxLastN},
			"run_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"op":      map[string]any{"type": "string", "enum": opEnum},
		}, []string{"metric"})),
		fn(askToolDetails, "Report recorded config, duration, failures, corrupt counts, warnings, and whether an errors log exists for one run.", obj(map[string]any{
			"run_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		}, []string{"run_ids"})),
		fn(askToolDerive, "Compute a ratio, a read/write split, throughput per thread, or a unit conversion from recorded values.", obj(map[string]any{
			"metric":  map[string]any{"type": "string", "enum": metricEnum},
			"derive":  map[string]any{"type": "string", "enum": []string{askDerivePerThread, askDeriveReadWrite}},
			"convert": map[string]any{"type": "string", "enum": []string{askConvertMBs, askConvertMs}},
			"last_n":  map[string]any{"type": "integer"},
			"all":     map[string]any{"type": "boolean"},
			"run_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"op":      map[string]any{"type": "string", "enum": opEnum},
		}, []string{"metric"})),
		fn(askToolAnalyze, "Plan one allowlisted engineering check. The server computes it. Do not supply numbers, code, or causes. Use unsupported for per-client series, ETA, HTTP logs, hardware or version causes, thread counts outside 1 to 64, and object sizes other than KiB, MiB, or GiB. P99 across runs is not a pooled percentile.", obj(map[string]any{
			"analysis": map[string]any{"type": "string", "enum": []string{askAnalysisRegression, askAnalysisTradeoff, askAnalysisScaling, askAnalysisTail, askAnalysisFailure, askAnalysisIQR, askAnalysisCoverage, askAnalysisUnsupported}},
			"metric":   map[string]any{"type": "string"},
			"op":       map[string]any{"type": "string", "enum": opEnum},
			"baseline": map[string]any{"type": "string"},
			"last_n":   map[string]any{"type": "integer", "minimum": 1, "maximum": askMaxLastN},
			"all":      map[string]any{"type": "boolean"},
			"run_ids":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		}, []string{"analysis"})),
		fn(askToolClarify, "The question is missing a metric, a run window, run names, or a phase. Do not guess.", obj(map[string]any{
			"missing": map[string]any{"type": "string", "enum": []string{askMissingWindow, askMissingMetric, askMissingRuns, askMissingNotFound, askMissingAmbiguous, askMissingPhase, askMissingStat, askMissingUnknown}},
		}, []string{"missing"})),
	}
}

func keysOf(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// validateAskIntent decodes model output and rejects anything outside the tool schema.
// Run ids must already be catalog ids. Offline name resolution happens before this.
func validateAskIntent(raw []byte, runs []catalogRun) (askIntent, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return askIntent{}, errors.New("model output was empty")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var intent askIntent
	if err := dec.Decode(&intent); err != nil {
		return askIntent{}, fmt.Errorf("model output is not a valid tool call: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return askIntent{}, errors.New("model output contained more than one JSON value")
	}
	intent.Tool = strings.TrimSpace(intent.Tool)
	intent.Metric = strings.TrimSpace(intent.Metric)
	intent.Stat = strings.TrimSpace(intent.Stat)
	intent.Op = strings.ToLower(strings.TrimSpace(intent.Op))
	intent.Phase = strings.TrimSpace(intent.Phase)
	intent.Scope = strings.ToLower(strings.TrimSpace(intent.Scope))
	intent.Missing = strings.ToLower(strings.TrimSpace(intent.Missing))
	intent.RunA = strings.TrimSpace(intent.RunA)
	intent.RunB = strings.TrimSpace(intent.RunB)
	intent.Since = strings.TrimSpace(intent.Since)
	intent.Until = strings.TrimSpace(intent.Until)
	intent.ObjectSize = strings.TrimSpace(intent.ObjectSize)
	intent.Order = strings.TrimSpace(intent.Order)
	intent.Baseline = strings.TrimSpace(intent.Baseline)
	intent.Convert = strings.TrimSpace(intent.Convert)
	intent.Derive = strings.TrimSpace(intent.Derive)
	intent.Analysis = strings.TrimSpace(intent.Analysis)
	for i, op := range intent.Ops {
		intent.Ops[i] = strings.ToLower(strings.TrimSpace(op))
	}
	if err := validateAskFilters(intent); err != nil {
		return askIntent{}, err
	}
	if err := validateAskTool(intent, runs); err != nil {
		return askIntent{}, err
	}
	return intent, nil
}

func validateAskTool(intent askIntent, runs []catalogRun) error {
	switch intent.Tool {
	case askToolExplain:
		if _, ok := askExplainTopics[intent.Metric]; !ok {
			return fmt.Errorf("unknown glossary topic %q", intent.Metric)
		}
	case askToolAggregate:
		if err := validateAggregate(intent, runs); err != nil {
			return err
		}
	case askToolCompare:
		if err := validateCompare(intent, runs); err != nil {
			return err
		}
	case askToolLive:
		if intent.Metric != askMetricRunStatus && !isAggregateMetric(intent.Metric) {
			return fmt.Errorf("unknown live metric %q", intent.Metric)
		}
		if err := validateOp(intent.Op); err != nil {
			return err
		}
	case askToolWarnings:
		switch intent.Scope {
		case askScopeAll, askScopeLive, askScopeSaved:
		default:
			return fmt.Errorf("unknown warning scope %q", intent.Scope)
		}
	case askToolSummary:
	case askToolRank, askToolTrend, askToolLiveHist, askToolDetails, askToolDerive:
		return validateExtendedAskTool(intent, runs)
	case askToolAnalyze:
		return validateAnalyze(intent, runs)
	case askToolClarify:
		switch intent.Missing {
		case askMissingWindow, askMissingMetric, askMissingRuns, askMissingPhase, askMissingStat, askMissingUnknown, askMissingNotFound, askMissingAmbiguous:
		default:
			return fmt.Errorf("unknown clarify target %q", intent.Missing)
		}
	default:
		return fmt.Errorf("unknown tool %q", intent.Tool)
	}
	return nil
}

func validateAnalyze(intent askIntent, runs []catalogRun) error {
	switch intent.Analysis {
	case askAnalysisUnsupported:
		switch intent.Metric {
		case "per_client", "eta", "http_error", "log", "cause", "threads_range", "object_size":
			return nil
		default:
			return fmt.Errorf("unknown unsupported analysis %q", intent.Metric)
		}
	case askAnalysisRegression, askAnalysisTradeoff, askAnalysisScaling, askAnalysisTail, askAnalysisFailure, askAnalysisIQR, askAnalysisCoverage, askAnalysisPeers:
	default:
		return fmt.Errorf("unknown analysis %q", intent.Analysis)
	}
	if err := validateOp(intent.Op); err != nil {
		return err
	}
	if len(intent.Ops) > 3 {
		return errors.New("at most 3 phases in one coverage question")
	}
	for _, op := range intent.Ops {
		if op != askOpVerify && op != askOpDelete && op != askOpRead {
			return fmt.Errorf("unknown coverage phase %q", op)
		}
	}
	if intent.Metric != "" && intent.Metric != askMetricThroughput && !isAggregateMetric(intent.Metric) {
		return fmt.Errorf("unknown metric %q", intent.Metric)
	}
	if intent.Analysis == askAnalysisRegression || intent.Analysis == askAnalysisTradeoff {
		if intent.Baseline == "" && intent.LastN == 0 && len(intent.RunIDs) == 0 {
			return errors.New("this analysis needs an explicit baseline run")
		}
		if intent.Baseline != "" {
			if err := validateRunIDs([]string{intent.Baseline}, runs); err != nil {
				return err
			}
		}
	}
	if intent.Analysis == askAnalysisScaling || intent.Analysis == askAnalysisCoverage || intent.Analysis == askAnalysisTail || intent.Analysis == askAnalysisFailure || intent.Analysis == askAnalysisIQR || intent.Analysis == askAnalysisRegression || intent.Analysis == askAnalysisTradeoff {
		if intent.LastN == 0 && !intent.All && len(intent.RunIDs) == 0 {
			return errors.New("analysis needs a window")
		}
	}
	return validateRunIDs(intent.RunIDs, runs)
}

func validateAggregate(intent askIntent, runs []catalogRun) error {
	if !isAggregateMetric(intent.Metric) {
		return fmt.Errorf("unknown metric %q", intent.Metric)
	}
	if !knownAskStat(intent.Stat) {
		return fmt.Errorf("unknown statistic %q", intent.Stat)
	}
	if err := validateOp(intent.Op); err != nil {
		return err
	}
	if err := validatePhase(intent.Phase, runs); err != nil {
		return err
	}
	windows := 0
	if intent.LastN != 0 {
		windows++
	}
	if intent.All {
		windows++
	}
	if len(intent.RunIDs) > 0 {
		windows++
	}
	if windows != 1 {
		return errors.New("aggregate needs exactly one window: last_n, all, or run_ids")
	}
	if intent.LastN != 0 && (intent.LastN < 1 || intent.LastN > askMaxLastN) {
		return fmt.Errorf("last_n must be from 1 to %d", askMaxLastN)
	}
	return validateRunIDs(intent.RunIDs, runs)
}

func validateExtendedAskTool(intent askIntent, runs []catalogRun) error {
	switch intent.Tool {
	case askToolRank:
		return validateRank(intent, runs)
	case askToolTrend:
		return validateTrend(intent, runs)
	case askToolLiveHist:
		return validateLiveHist(intent, runs)
	case askToolDetails:
		if len(intent.RunIDs) != 1 {
			return errors.New("details needs exactly one run id")
		}
		return validateRunIDs(intent.RunIDs, runs)
	case askToolDerive:
		return validateDerive(intent, runs)
	default:
		return fmt.Errorf("unknown tool %q", intent.Tool)
	}
}

func knownAskStat(stat string) bool {
	switch stat {
	case askStatAverage, askStatMin, askStatMax, askStatSum, askStatReport, askStatMedian, askStatStddev, askStatP50, askStatP90, askStatP99, askStatCount:
		return true
	default:
		return false
	}
}

func validateCompare(intent askIntent, runs []catalogRun) error {
	if err := validateMetricChoice(intent); err != nil {
		return err
	}
	if err := validateOp(intent.Op); err != nil {
		return err
	}
	if err := validatePhase(intent.Phase, runs); err != nil {
		return err
	}
	if len(intent.RunIDs) >= 2 {
		if len(intent.RunIDs) > catalogMaxCompare {
			return fmt.Errorf("compare accepts at most %d runs", catalogMaxCompare)
		}
		return validateRunIDs(intent.RunIDs, runs)
	}
	if err := validateRunIDs([]string{intent.RunA, intent.RunB}, runs); err != nil {
		return err
	}
	if intent.RunA == intent.RunB {
		return errors.New("compare needs two different run ids")
	}
	return nil
}

func validateMetricChoice(intent askIntent) error {
	if intent.Metric == "" && len(intent.Metrics) == 0 {
		return errors.New("a metric is required")
	}
	if intent.Metric != "" && !isAggregateMetric(intent.Metric) {
		return fmt.Errorf("unknown metric %q", intent.Metric)
	}
	for _, metric := range intent.Metrics {
		if !isAggregateMetric(metric) {
			return fmt.Errorf("unknown metric %q", metric)
		}
	}
	return nil
}

func validateRank(intent askIntent, runs []catalogRun) error {
	if err := validateMetricChoice(intent); err != nil {
		return err
	}
	if intent.Order != askOrderHigh && intent.Order != askOrderLow {
		return fmt.Errorf("unknown order %q", intent.Order)
	}
	if intent.TopN < 1 || intent.TopN > 20 {
		return errors.New("top_n must be from 1 to 20")
	}
	if err := validateOp(intent.Op); err != nil {
		return err
	}
	return validateWindow(intent, runs)
}

func validateTrend(intent askIntent, runs []catalogRun) error {
	if err := validateMetricChoice(intent); err != nil {
		return err
	}
	if err := validateOp(intent.Op); err != nil {
		return err
	}
	if intent.Baseline != "" {
		if err := validateRunIDs([]string{intent.Baseline}, runs); err != nil {
			return err
		}
	}
	return validateWindow(intent, runs)
}

func validateLiveHist(intent askIntent, runs []catalogRun) error {
	if err := validateMetricChoice(intent); err != nil {
		return err
	}
	if err := validateOp(intent.Op); err != nil {
		return err
	}
	if intent.LastN == 0 && len(intent.RunIDs) != 1 {
		return errors.New("live comparison needs last_n or one named run")
	}
	if intent.LastN != 0 && (intent.LastN < 1 || intent.LastN > askMaxLastN) {
		return fmt.Errorf("last_n must be from 1 to %d", askMaxLastN)
	}
	return validateRunIDs(intent.RunIDs, runs)
}

func validateDerive(intent askIntent, runs []catalogRun) error {
	if err := validateMetricChoice(intent); err != nil {
		return err
	}
	modes := 0
	if intent.Derive != "" {
		modes++
	}
	if intent.Convert != "" {
		modes++
	}
	if modes != 1 {
		return errors.New("derive needs exactly one of derive or convert")
	}
	if intent.Derive != "" && intent.Derive != askDerivePerThread && intent.Derive != askDeriveReadWrite {
		return fmt.Errorf("unknown derive %q", intent.Derive)
	}
	if intent.Convert != "" && intent.Convert != askConvertMBs && intent.Convert != askConvertMs {
		return fmt.Errorf("unknown convert %q", intent.Convert)
	}
	if err := validateOp(intent.Op); err != nil {
		return err
	}
	return validateWindow(intent, runs)
}

func validateWindow(intent askIntent, runs []catalogRun) error {
	windows := 0
	if intent.LastN != 0 {
		windows++
	}
	if intent.All {
		windows++
	}
	if len(intent.RunIDs) > 0 {
		windows++
	}
	if windows != 1 {
		return errors.New("needs exactly one window: last_n, all, or run_ids")
	}
	if intent.LastN != 0 && (intent.LastN < 1 || intent.LastN > askMaxLastN) {
		return fmt.Errorf("last_n must be from 1 to %d", askMaxLastN)
	}
	return validateRunIDs(intent.RunIDs, runs)
}

func validateAskFilters(intent askIntent) error {
	if intent.Since != "" && !askDateOK(intent.Since) {
		return fmt.Errorf("since must be YYYY-MM-DD")
	}
	if intent.Until != "" && !askDateOK(intent.Until) {
		return fmt.Errorf("until must be YYYY-MM-DD")
	}
	if intent.Since != "" && intent.Until != "" && intent.Since > intent.Until {
		return errors.New("since is after until")
	}
	if intent.Threads != 0 && (intent.Threads < 1 || intent.Threads > 1_000_000) {
		return errors.New("threads filter must be a positive count")
	}
	if intent.ObjectSize != "" && !askSizeOK(intent.ObjectSize) {
		return fmt.Errorf("object_size must look like 1MiB")
	}
	return nil
}

func askDateOK(v string) bool {
	return regexpAskDate.MatchString(v)
}

func askSizeOK(v string) bool {
	return regexpAskSize.MatchString(v)
}

func isAggregateMetric(metric string) bool {
	switch metric {
	case metricIOPS, metricBandwidth, metricP50Latency, metricP99Latency, metricFailed, metricCorrupt, keySuccessfulOps, askMetricThroughput:
		return true
	default:
		return false
	}
}

func validateOp(op string) error {
	switch op {
	case "", askOpRead, askOpWrite, askOpVerify, askOpDelete, askOpCreate, askOpAny:
		return nil
	default:
		return fmt.Errorf("unknown operation %q", op)
	}
}

func validatePhase(phase string, runs []catalogRun) error {
	if phase == "" {
		return nil
	}
	if isKnownPhaseName(phase) {
		return nil
	}
	for _, run := range runs {
		for _, p := range run.Phases {
			if strings.EqualFold(p.Key, phase) || strings.EqualFold(p.OpType, phase) || strings.EqualFold(p.Step, phase) {
				return nil
			}
		}
	}
	return fmt.Errorf("unknown phase %q", phase)
}

func isKnownPhaseName(phase string) bool {
	switch strings.ToUpper(phase) {
	case phaseCreate, askPhaseWrite, phaseRead, phaseVerify, phaseDelete, "CLEANUP":
		return true
	default:
		return false
	}
}

func validateRunIDs(ids []string, runs []catalogRun) error {
	if len(ids) > askMaxLastN {
		return fmt.Errorf("at most %d run ids", askMaxLastN)
	}
	known := map[string]bool{}
	for _, run := range runs {
		known[run.ID] = true
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || !known[id] {
			return fmt.Errorf("unknown run id %q", id)
		}
		if seen[id] {
			return fmt.Errorf("duplicate run id %q", id)
		}
		seen[id] = true
	}
	return nil
}

func expandAskMetrics(metric string) []string {
	if metric == askMetricThroughput {
		return []string{metricIOPS, metricBandwidth}
	}
	return []string{metric}
}

func metricLabel(metric string) string {
	switch metric {
	case metricIOPS:
		return "IOPS"
	case metricBandwidth:
		return "Bandwidth (MiB/s)"
	case metricP50Latency:
		return "P50 latency (µs)"
	case metricP99Latency:
		return "P99 latency (µs)"
	case metricFailed:
		return "Failed operations"
	case metricCorrupt:
		return "Corrupt objects"
	case keySuccessfulOps:
		return "Successful operations"
	case askMetricThroughput:
		return "Throughput"
	case askMetricRunStatus:
		return "Live run status"
	default:
		if label, ok := askExplainTopics[metric]; ok {
			return label
		}
		return metric
	}
}
