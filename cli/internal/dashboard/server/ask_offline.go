package server

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	reAskSpace     = regexp.MustCompile(`\s+`)
	reAskLastN     = regexp.MustCompile(`\b(?:last|past|previous)\s+(\d+)\b`)
	reAskTwoNewest = regexp.MustCompile(`\b(?:two|2)\s+newest\b|\bnewest\s+two\b|\blatest\s+two\b|\blast\s+two\s+runs\b`)
	reAskCompare   = regexp.MustCompile(`\bcompare\s+(?:the\s+)?(?:run\s+)?([a-z0-9][a-z0-9._/-]*)\s+and\s+(?:the\s+)?(?:run\s+)?([a-z0-9][a-z0-9._/-]*)\b`)
	reAskVs        = regexp.MustCompile(`\b([a-z0-9][a-z0-9._/-]*)\s+(?:vs|versus)\s+([a-z0-9][a-z0-9._/-]*)\b`)
	reAskBetween   = regexp.MustCompile(`\bbetween\s+(?:the\s+)?(?:run\s+)?([a-z0-9][a-z0-9._/-]*)\s+and\s+(?:the\s+)?(?:run\s+)?([a-z0-9][a-z0-9._/-]*)\b`)
	reAskNamedRun  = regexp.MustCompile(`\b(?:of|for|on|did)\s+(?:the\s+)?([a-z0-9][a-z0-9._/-]*)\s+run\b`)
	reAskTheRun    = regexp.MustCompile(`\bthe ([a-z0-9][a-z0-9._/-]*) run\b`)
	reAskWord      = regexp.MustCompile(`\b([a-z0-9]+)\b`)
	reAskTopN      = regexp.MustCompile(`\b(?:best|worst|top|highest|lowest)\s+(\d+)\b`)
	reAskThreads   = regexp.MustCompile(`\b(?:threads?|thread\s+count)\s+(\d+)\b|\b(\d+)\s+threads?\b`)
	reAskRunID     = regexp.MustCompile(`mt-[a-z0-9_.-]+(?:/[a-z0-9_.-]+)?`)
	reAskSize      = regexp.MustCompile(`\b(\d+)\s*(kib|mib|gib|tib|pib)\b`)
	reAskSince     = regexp.MustCompile(`\bsince\s+(\d{4}-\d{2}-\d{2})\b`)
	reAskUntil     = regexp.MustCompile(`\buntil\s+(\d{4}-\d{2}-\d{2})\b`)
	reAskAnchor    = regexp.MustCompile(`\b(?:versus|against|than|comparable to)\s+(?:the\s+)?([a-z0-9][a-z0-9._/-]*)\s+run\b`)
)

// matchAskQuestion is the offline router. It returns a confident intent, or a clarify intent.
func matchAskQuestion(question string) askIntent {
	q := normalizeAskQuestion(question)
	if q == "" {
		return askIntent{Tool: askToolClarify, Missing: askMissingUnknown}
	}
	if gap, ok := unsupportedAsk(q); ok {
		return askIntent{Tool: askToolAnalyze, Analysis: askAnalysisUnsupported, Metric: gap}
	}
	if analysis, ok := analysisQuestion(q); ok {
		return analysis
	}
	if measurement, ok := measurementQuestion(q); ok {
		return measurement
	}
	if topic, ok := definitionTopic(q); ok {
		return askIntent{Tool: askToolExplain, Metric: topic}
	}
	if strings.Contains(q, "warning") {
		scope := askScopeAll
		if strings.Contains(q, "live") || strings.Contains(q, "current") {
			scope = askScopeLive
		} else if strings.Contains(q, askScopeSaved) {
			scope = askScopeSaved
		}
		return askIntent{Tool: askToolWarnings, Scope: scope}
	}
	if strings.Contains(q, "how many runs") || strings.Contains(q, "how many catalog") {
		return askIntent{Tool: askToolSummary}
	}
	if derived, ok := deriveQuestion(q); ok {
		return derived
	}
	if details, ok := detailsQuestion(q); ok {
		return details
	}
	if versus, ok := liveVsQuestion(q); ok {
		return versus
	}
	if ranked, ok := rankQuestion(q); ok {
		return ranked
	}
	if trended, ok := trendQuestion(q); ok {
		return trended
	}
	if live, ok := liveQuestion(q); ok {
		return live
	}
	if cmp, ok := compareQuestion(q); ok {
		return cmp
	}
	if agg, ok := aggregateQuestion(q); ok {
		return agg
	}
	return askIntent{Tool: askToolClarify, Missing: askMissingUnknown}
}

func normalizeAskQuestion(question string) string {
	q := strings.ToLower(strings.TrimSpace(question))
	q = strings.NewReplacer("what’s", "what is", "what's", "what is", "’", "", "'", "").Replace(q)
	var b strings.Builder
	for _, r := range q {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '/' || r == '.' || r == '-' {
			b.WriteRune(r)
			continue
		}
		b.WriteByte(' ')
	}
	return strings.TrimSpace(reAskSpace.ReplaceAllString(b.String(), " "))
}

func unsupportedAsk(q string) (string, bool) {
	if strings.Contains(q, "per client") || strings.Contains(q, "per-client") || strings.Contains(q, "per node") || strings.Contains(q, "each client") || strings.Contains(q, "each host") {
		return "per_client", true
	}
	if strings.Contains(q, " eta") || strings.HasPrefix(q, "eta") || strings.Contains(q, "time remaining") || strings.Contains(q, "how long will") || strings.Contains(q, "how much longer") || strings.Contains(q, "when will") {
		return "eta", true
	}
	if strings.Contains(q, "http") || strings.Contains(q, "status code") {
		return "http_error", true
	}
	if strings.Contains(q, "error log") || strings.Contains(q, "engine log") || strings.Contains(q, "errors log") || strings.Contains(q, "in the log") || strings.Contains(q, "from the log") || strings.Contains(q, "read the log") || strings.Contains(q, "paste the") {
		return "log", true
	}
	if strings.Contains(q, "hardware") || strings.Contains(q, "version caused") || (strings.Contains(q, "attribute") && strings.Contains(q, "version")) {
		return "cause", true
	}
	return "", false
}

func measurementQuestion(q string) (askIntent, bool) {
	if strings.Contains(q, "same as zero") || (strings.Contains(q, "missing") && strings.Contains(q, "zero")) {
		return askIntent{Tool: askToolExplain, Metric: "missing_vs_zero"}, true
	}
	ids := reAskRunID.FindAllString(q, 2)
	if len(ids) != 1 {
		return askIntent{}, false
	}
	metrics := metricsMentioned(q)
	if len(metrics) == 0 {
		return askIntent{}, false
	}
	intent := askIntent{Tool: askToolAggregate, Stat: askStatReport, Op: opFromQuestion(q), RunIDs: []string{ids[0]}, Metrics: metrics, Metric: metrics[0]}
	if intent.Op == "" && strings.Contains(q, "create") {
		intent.Op = askOpWrite
	}
	return intent, true
}

func metricsMentioned(q string) []string {
	var out []string
	add := func(metric string) {
		for _, have := range out {
			if have == metric {
				return
			}
		}
		out = append(out, metric)
	}
	if strings.Contains(q, "p99") || strings.Contains(q, "99th") {
		add(metricP99Latency)
	}
	if strings.Contains(q, "p50") || strings.Contains(q, "50th") {
		add(metricP50Latency)
	}
	if strings.Contains(q, "iops") {
		add(metricIOPS)
	}
	if strings.Contains(q, "bandwidth") {
		add(metricBandwidth)
	}
	return out
}

func analysisQuestion(q string) (askIntent, bool) {
	kind := ""
	switch {
	case (strings.Contains(q, "biggest") || strings.Contains(q, "largest") || strings.Contains(q, "worst")) && strings.Contains(q, "regression"):
		kind = askAnalysisRegression
	case (strings.Contains(q, "trade off") || strings.Contains(q, "tradeoff") || strings.Contains(q, "trades off")) && (strings.Contains(q, "p99") || strings.Contains(q, "latency")):
		kind = askAnalysisTradeoff
	case strings.Contains(q, "thread scaling") || strings.Contains(q, "scaling efficiency") || strings.Contains(q, "thread saturation") || strings.Contains(q, "threads saturated") || strings.Contains(q, "scale with thread"):
		kind = askAnalysisScaling
	case strings.Contains(q, "same thread") && strings.Contains(q, "object size"):
		kind = askAnalysisPeers
	case strings.Contains(q, "tail ratio") || strings.Contains(q, "p99/p50") || strings.Contains(q, "p99 over p50") || strings.Contains(q, "p99 to p50") || strings.Contains(q, "p99 divided by p50"):
		kind = askAnalysisTail
	case strings.Contains(q, "failure fraction") || strings.Contains(q, "failed fraction") || strings.Contains(q, "fraction of failed") || strings.Contains(q, "fraction failed"):
		kind = askAnalysisFailure
	case strings.Contains(q, "interquartile") || strings.Contains(q, "iqr"):
		kind = askAnalysisIQR
	case strings.Contains(q, "missing coverage") || strings.Contains(q, "credibility of") || strings.Contains(q, "coverage") || phaseAbsenceQuestion(q):
		kind = askAnalysisCoverage
	default:
		return askIntent{}, false
	}
	metric, ambiguous := metricFromQuestion(q)
	if kind == askAnalysisScaling && metric == "" {
		metric = metricIOPS
		ambiguous = false
	}
	if kind == askAnalysisTradeoff && (metric == "" || metric == metricP99Latency) {
		metric = askMetricThroughput
		ambiguous = false
	}
	if kind == askAnalysisTail {
		metric = metricP99Latency
		ambiguous = false
	}
	if kind == askAnalysisFailure {
		metric = metricFailed
		ambiguous = false
	}
	if ambiguous {
		return askIntent{Tool: askToolClarify, Missing: askMissingMetric}, true
	}
	if metric == "" && kind != askAnalysisFailure {
		metric = metricIOPS
	}
	intent := askIntent{Tool: askToolAnalyze, Analysis: kind, Metric: metric, Op: opFromQuestion(q)}
	if kind == askAnalysisCoverage {
		if ops := phaseAbsenceOps(q); len(ops) > 0 {
			intent.Ops = ops
			intent.Op = ops[0]
		}
	}
	if intent.Op == "" && kind != askAnalysisCoverage {
		intent.Op = askOpWrite
	}
	if ids := reAskRunID.FindAllString(q, 2); len(ids) == 1 && (kind == askAnalysisTail || kind == askAnalysisFailure) {
		intent.RunIDs = []string{ids[0]}
	} else if ref, ok := analysisAnchor(q); ok {
		if kind == askAnalysisTail || kind == askAnalysisFailure {
			intent.RunIDs = []string{ref}
		} else {
			intent.Baseline = ref
		}
	}
	if n, ok := lastNFromQuestion(q); ok && n >= 1 && n <= askMaxLastN {
		intent.LastN = n
	}
	if intent.LastN == 0 && len(intent.RunIDs) == 0 {
		intent.All = true
	}
	if kind == askAnalysisScaling && strings.Contains(q, "write-verify") {
		intent.ObjectSize = ""
		intent.Phase = "write-verify"
	}
	if (kind == askAnalysisRegression || kind == askAnalysisTradeoff) && intent.Baseline == "" && intent.LastN == 0 && len(intent.RunIDs) == 0 {
		return askIntent{Tool: askToolAnalyze, Analysis: kind, Metric: intent.Metric, Missing: askMissingRuns}, true
	}
	return intent, true
}

func analysisAnchor(q string) (string, bool) {
	m := reAskAnchor.FindStringSubmatch(q)
	if len(m) == 2 && !reservedAskRef(m[1]) {
		return m[1], true
	}
	return theRunRef(q)
}

func definitionTopic(q string) (string, bool) {
	def := strings.HasPrefix(q, "explain ") || strings.HasPrefix(q, "define ") || (strings.Contains(q, "what does ") && strings.Contains(q, " mean"))
	if !def && strings.HasPrefix(q, "what is ") && !hasAskStat(q) && !hasAskWindow(q) && !strings.Contains(q, "current") && !strings.Contains(q, "live") && !strings.Contains(q, "compare") {
		def = true
	}
	if !def {
		return "", false
	}
	topic := glossaryTopic(q)
	if topic == "" {
		return "", false
	}
	return topic, true
}

func glossaryTopic(q string) string {
	checks := []struct{ phrase, topic string }{
		{"p99", "p99"},
		{"99th", "p99"},
		{"p50", "p50"},
		{"median latency", "p50"},
		{"throughput", "throughput"},
		{"bandwidth", "bandwidth"},
		{"iops", "iops"},
		{"corrupt", "corrupt_ops"},
		{"failed operation", "failed_ops"},
		{"failed op", "failed_ops"},
		{"successful", "successful_ops"},
		{"no data", "data_status"},
		{"data status", "data_status"},
		{"fleet partial", "fleet_partial"},
		{"metrics gap", "metrics_gap"},
		{"telemetry gap", "metrics_gap"},
		{"sample delayed", "sample_delayed"},
		{"delayed telemetry", "sample_delayed"},
		{"node no data", "node_no_data"},
		{"latency", "latency"},
	}
	for _, check := range checks {
		if strings.Contains(q, check.phrase) {
			return check.topic
		}
	}
	return ""
}

func liveQuestion(q string) (askIntent, bool) {
	live := strings.Contains(q, "current") || strings.Contains(q, "right now") || strings.Contains(q, "live run") || strings.Contains(q, "live ")
	if !live {
		return askIntent{}, false
	}
	if strings.Contains(q, "active") || strings.Contains(q, "status") || strings.Contains(q, "is the live") || strings.Contains(q, "is there a live") {
		return askIntent{Tool: askToolLive, Metric: askMetricRunStatus}, true
	}
	metric, ambiguous := metricFromQuestion(q)
	if ambiguous || metric == "" {
		return askIntent{Tool: askToolClarify, Missing: askMissingMetric}, true
	}
	return askIntent{Tool: askToolLive, Metric: metric, Op: opFromQuestion(q)}, true
}

func compareQuestion(q string) (askIntent, bool) {
	if !strings.Contains(q, "compare") && !strings.Contains(q, " vs ") && !strings.Contains(q, " versus ") && !strings.Contains(q, "difference between") {
		return askIntent{}, false
	}
	metric, ambiguous := metricFromQuestion(q)
	if ambiguous {
		return askIntent{Tool: askToolClarify, Missing: askMissingMetric}, true
	}
	if metric == "" {
		return askIntent{Tool: askToolClarify, Missing: askMissingMetric}, true
	}
	intent := askIntent{Tool: askToolCompare, Metric: metric, Op: opFromQuestion(q)}
	if reAskTwoNewest.MatchString(q) {
		intent.RunA = askRefNewest
		intent.RunB = askRefSecond
		return intent, true
	}
	a, b, ok := compareRefs(q)
	if !ok {
		return askIntent{Tool: askToolClarify, Missing: askMissingRuns}, true
	}
	intent.RunA, intent.RunB = a, b
	return intent, true
}

func compareRefs(q string) (string, string, bool) {
	for _, re := range []*regexp.Regexp{reAskCompare, reAskBetween, reAskVs} {
		m := re.FindStringSubmatch(q)
		if len(m) != 3 {
			continue
		}
		if reservedAskRef(m[1]) || reservedAskRef(m[2]) {
			continue
		}
		return m[1], m[2], true
	}
	return "", "", false
}

func aggregateQuestion(q string) (askIntent, bool) {
	metric, ambiguous := metricFromQuestion(q)
	if ambiguous {
		return askIntent{Tool: askToolClarify, Missing: askMissingMetric}, true
	}
	if metric == "" {
		return askIntent{}, false
	}
	stat := statFromQuestion(q)
	intent := askIntent{Tool: askToolAggregate, Metric: metric, Stat: stat, Op: opFromQuestion(q)}
	if n, ok := lastNFromQuestion(q); ok {
		if n < 1 || n > askMaxLastN {
			return askIntent{Tool: askToolClarify, Missing: askMissingWindow}, true
		}
		intent.LastN = n
	}
	if strings.Contains(q, "all runs") || strings.Contains(q, "across all") || strings.Contains(q, "all catalog") {
		if intent.LastN == 0 {
			intent.All = true
		}
	}
	if ref, ok := namedRunRef(q); ok {
		intent.RunIDs = []string{ref}
	}
	applyQuestionFilters(&intent, q)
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
	if windows == 0 {
		return askIntent{Tool: askToolClarify, Missing: askMissingWindow}, true
	}
	if stat == "" {
		if len(intent.RunIDs) == 1 || intent.LastN == 1 || intent.Threads != 0 || intent.ObjectSize != "" {
			intent.Stat = askStatReport
			return intent, true
		}
		return askIntent{Tool: askToolClarify, Missing: askMissingStat}, true
	}
	return intent, true
}

func namedRunRef(q string) (string, bool) {
	m := reAskNamedRun.FindStringSubmatch(q)
	if len(m) != 2 || reservedAskRef(m[1]) {
		return "", false
	}
	return m[1], true
}

func lastNFromQuestion(q string) (int, bool) {
	m := reAskLastN.FindStringSubmatch(q)
	if len(m) != 2 {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return 0, false
	}
	return n, true
}

func metricFromQuestion(q string) (string, bool) {
	switch {
	case strings.Contains(q, "p99") || strings.Contains(q, "99th"):
		return metricP99Latency, false
	case strings.Contains(q, "p50") || strings.Contains(q, "median latency"):
		return metricP50Latency, false
	case strings.Contains(q, "throughput"):
		return askMetricThroughput, false
	case strings.Contains(q, "bandwidth"):
		return metricBandwidth, false
	case strings.Contains(q, "iops"):
		return metricIOPS, false
	case strings.Contains(q, "corrupt"):
		return metricCorrupt, false
	case strings.Contains(q, "failed"):
		return metricFailed, false
	case strings.Contains(q, "successful"):
		return keySuccessfulOps, false
	case strings.Contains(q, "latency"):
		return "", true
	default:
		return "", false
	}
}

// phaseAbsenceOps returns verify, delete, and read in the order the question
// names them. Write is left to the metric path so "missing write iops" stays
// a measurement question.
func phaseAbsenceOps(q string) []string {
	var out []string
	seen := map[string]bool{}
	for _, word := range reAskWord.FindAllString(q, -1) {
		op := ""
		switch word {
		case askOpVerify:
			op = askOpVerify
		case askOpDelete, "cleanup":
			op = askOpDelete
		case askOpRead:
			op = askOpRead
		}
		if op == "" || seen[op] {
			continue
		}
		seen[op] = true
		out = append(out, op)
	}
	return out
}

func phaseAbsenceQuestion(q string) bool {
	if !(strings.Contains(q, "missing") || strings.Contains(q, "absent") || strings.Contains(q, "lack")) {
		return false
	}
	return strings.Contains(q, "verify") || strings.Contains(q, "phase") || hasAskWord(q, askOpDelete) || hasAskWord(q, "cleanup")
}

func dropsAskedPhase(question string, chosen askIntent) bool {
	askedIntent, ok := analysisQuestion(normalizeAskQuestion(question))
	if !ok || askedIntent.Analysis != askAnalysisCoverage {
		return false
	}
	if chosen.Analysis != askAnalysisCoverage {
		return true
	}
	asked := append([]string(nil), askedIntent.Ops...)
	if len(asked) == 0 && askedIntent.Op != "" {
		asked = []string{askedIntent.Op}
	}
	have := append([]string(nil), chosen.Ops...)
	if len(have) == 0 && chosen.Op != "" {
		have = []string{chosen.Op}
	}
	if len(asked) != len(have) {
		return len(asked) > 0
	}
	for i := range asked {
		if asked[i] != have[i] {
			return true
		}
	}
	return false
}

func opFromQuestion(q string) string {
	switch {
	case hasAskWord(q, askOpRead):
		return askOpRead
	case hasAskWord(q, askOpWrite) || hasAskWord(q, askOpCreate):
		return askOpWrite
	case hasAskWord(q, askOpVerify):
		return askOpVerify
	case hasAskWord(q, askOpDelete) || hasAskWord(q, "cleanup"):
		return askOpDelete
	default:
		return ""
	}
}

func statFromQuestion(q string) string {
	switch {
	case strings.Contains(q, "list each") || strings.Contains(q, "list the") || strings.HasPrefix(q, "list ") || strings.Contains(q, "per run") || strings.Contains(q, "per-run"):
		return askStatReport
	case strings.Contains(q, "standard deviation") || hasAskWord(q, "stddev"):
		return askStatStddev
	case hasAskWord(q, "median"):
		return askStatMedian
	case strings.Contains(q, "90th percentile"):
		return askStatP90
	case strings.Contains(q, "99th percentile of the runs"):
		return askStatP99
	case strings.Contains(q, "50th percentile"):
		return askStatP50
	case hasAskWord(q, "count"):
		return askStatCount
	case hasAskWord(q, "average") || hasAskWord(q, "avg") || hasAskWord(q, "mean"):
		return askStatAverage
	case hasAskWord(q, "highest") || hasAskWord(q, "maximum") || hasAskWord(q, "max"):
		return askStatMax
	case hasAskWord(q, "lowest") || hasAskWord(q, "minimum") || hasAskWord(q, "min"):
		return askStatMin
	case hasAskWord(q, "sum") || hasAskWord(q, "total"):
		return askStatSum
	default:
		return ""
	}
}

func hasAskStat(q string) bool { return statFromQuestion(q) != "" }

func hasAskWindow(q string) bool {
	if _, ok := lastNFromQuestion(q); ok {
		return true
	}
	return strings.Contains(q, "all runs") || strings.Contains(q, "across all") || reAskNamedRun.MatchString(q)
}

func hasAskWord(q, word string) bool {
	for _, match := range reAskWord.FindAllString(q, -1) {
		if match == word {
			return true
		}
	}
	return false
}

func reservedAskRef(ref string) bool {
	switch ref {
	case "iops", "bandwidth", "throughput", "latency", "p99", "p50", askOpRead, askOpWrite, askOpVerify, askOpDelete, askOpCreate, "the", "last", "latest", "newest", "peer", "peers", "same", keyRuns, "run", "average", "max", "min", askScopeAll, "current", askScopeLive:
		return true
	default:
		return false
	}
}

// resolveAskIntent turns offline names into catalog ids. Ambiguous names become a clarify intent.
func resolveAskIntent(intent askIntent, runs []catalogRun) askIntent {
	switch intent.Tool {
	case askToolCompare:
		a, aN := resolveRunRef(intent.RunA, runs)
		b, bN := resolveRunRef(intent.RunB, runs)
		if aN != 1 || bN != 1 || a == b {
			return askIntent{Tool: askToolClarify, Missing: askMissingRuns}
		}
		intent.RunA, intent.RunB = a, b
	case askToolAggregate, askToolRank, askToolTrend, askToolLiveHist, askToolDetails, askToolDerive, askToolAnalyze:
		if ids, ok := resolveRefList(intent.RunIDs, runs); ok {
			intent.RunIDs = ids
		} else {
			return unresolvedRunIntent(intent.RunIDs, runs)
		}
		if intent.Baseline != "" {
			id, n := resolveRunRef(intent.Baseline, runs)
			if n != 1 {
				return askIntent{Tool: askToolClarify, Missing: askMissingRuns}
			}
			intent.Baseline = id
		}
	}
	return intent
}

func resolveRefList(refs []string, runs []catalogRun) ([]string, bool) {
	if len(refs) == 0 {
		return nil, true
	}
	ids := make([]string, 0, len(refs))
	for _, ref := range refs {
		id, n := resolveRunRef(ref, runs)
		if n != 1 {
			return nil, false
		}
		ids = append(ids, id)
	}
	return ids, true
}

func deriveQuestion(q string) (askIntent, bool) {
	kind := ""
	switch {
	case strings.Contains(q, "per thread"):
		kind = askDerivePerThread
	case strings.Contains(q, "read write") || strings.Contains(q, "read/write"):
		kind = askDeriveReadWrite
	}
	convert := ""
	if strings.Contains(q, "mb/s") || strings.Contains(q, "mbps") || strings.Contains(q, "to mb") {
		convert = askConvertMBs
	}
	if strings.Contains(q, "to ms") || strings.Contains(q, "milliseconds") {
		convert = askConvertMs
	}
	if kind == "" && convert == "" {
		return askIntent{}, false
	}
	metric, ambiguous := metricFromQuestion(q)
	if convert == askConvertMBs && metric == "" {
		metric = metricBandwidth
	}
	if convert == askConvertMs && (metric == "" || ambiguous) {
		metric = metricP99Latency
		ambiguous = false
	}
	if ambiguous || metric == "" {
		return askIntent{Tool: askToolClarify, Missing: askMissingMetric}, true
	}
	intent := askIntent{Tool: askToolDerive, Metric: metric, Op: opFromQuestion(q), Derive: kind, Convert: convert}
	if kind != "" && convert != "" {
		intent.Convert = ""
	}
	return withWindow(intent, q), true
}

func detailsQuestion(q string) (askIntent, bool) {
	if !strings.Contains(q, "detail") && !strings.Contains(q, "settings of") && !strings.Contains(q, "config of") {
		return askIntent{}, false
	}
	ref, ok := namedRunRef(q)
	if !ok {
		return askIntent{Tool: askToolClarify, Missing: askMissingRuns}, true
	}
	return askIntent{Tool: askToolDetails, RunIDs: []string{ref}}, true
}

func liveVsQuestion(q string) (askIntent, bool) {
	versus := strings.Contains(q, "faster") || strings.Contains(q, "slower") || strings.Contains(q, "above") || strings.Contains(q, "below") || strings.Contains(q, "percentile") || strings.Contains(q, "historical") || strings.Contains(q, "than the last") || strings.Contains(q, "than my last")
	if !versus || (!strings.Contains(q, "live") && !strings.Contains(q, "current")) {
		return askIntent{}, false
	}
	metric, ambiguous := metricFromQuestion(q)
	if ambiguous || metric == "" {
		return askIntent{Tool: askToolClarify, Missing: askMissingMetric}, true
	}
	intent := askIntent{Tool: askToolLiveHist, Metric: metric, Op: opFromQuestion(q)}
	if n, ok := lastNFromQuestion(q); ok && n >= 1 && n <= askMaxLastN {
		intent.LastN = n
		return intent, true
	}
	if ref, ok := namedRunRef(q); ok {
		intent.RunIDs = []string{ref}
		return intent, true
	}
	if ref, ok := theRunRef(q); ok {
		intent.RunIDs = []string{ref}
		return intent, true
	}
	return askIntent{Tool: askToolClarify, Missing: askMissingWindow}, true
}

func theRunRef(q string) (string, bool) {
	m := reAskTheRun.FindStringSubmatch(q)
	if len(m) != 2 || reservedAskRef(m[1]) {
		return "", false
	}
	return m[1], true
}

func rankQuestion(q string) (askIntent, bool) {
	if !strings.Contains(q, "best") && !strings.Contains(q, "worst") && !strings.Contains(q, "top ") && !strings.Contains(q, "which run had") {
		return askIntent{}, false
	}
	metric, ambiguous := metricFromQuestion(q)
	if ambiguous || metric == "" {
		return askIntent{Tool: askToolClarify, Missing: askMissingMetric}, true
	}
	order := askOrderHigh
	if strings.Contains(q, "worst") || strings.Contains(q, "lowest") || (strings.Contains(q, "best") && !higherBetterMetric(metric)) {
		order = askOrderLow
	}
	top := 1
	if m := reAskTopN.FindStringSubmatch(q); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil && n >= 1 && n <= 20 {
			top = n
		}
	}
	intent := askIntent{Tool: askToolRank, Metric: metric, Op: opFromQuestion(q), Order: order, TopN: top}
	return withWindow(intent, q), true
}

func trendQuestion(q string) (askIntent, bool) {
	if !strings.Contains(q, "trend") && !strings.Contains(q, "percent change") && !strings.Contains(q, "percentage change") && !strings.Contains(q, "regression") {
		return askIntent{}, false
	}
	metric, ambiguous := metricFromQuestion(q)
	if ambiguous || metric == "" {
		return askIntent{Tool: askToolClarify, Missing: askMissingMetric}, true
	}
	intent := askIntent{Tool: askToolTrend, Metric: metric, Op: opFromQuestion(q)}
	if strings.Contains(q, "against") || strings.Contains(q, "baseline") {
		if ref, ok := theRunRef(q); ok {
			intent.Baseline = ref
		}
	}
	return withWindow(intent, q), true
}

func withWindow(intent askIntent, q string) askIntent {
	if n, ok := lastNFromQuestion(q); ok && n >= 1 && n <= askMaxLastN {
		intent.LastN = n
	}
	if strings.Contains(q, "all runs") || strings.Contains(q, "across all") {
		if intent.LastN == 0 {
			intent.All = true
		}
	}
	if ref, ok := namedRunRef(q); ok && len(intent.RunIDs) == 0 && intent.Baseline == "" {
		intent.RunIDs = []string{ref}
	}
	applyQuestionFilters(&intent, q)
	if intent.LastN == 0 && !intent.All && len(intent.RunIDs) == 0 {
		return askIntent{Tool: askToolClarify, Missing: askMissingWindow}
	}
	return intent
}

func applyQuestionFilters(intent *askIntent, q string) {
	if n, ok := threadFilter(q); ok {
		intent.Threads = n
	}
	if size, ok := sizeFilter(q); ok {
		intent.ObjectSize = size
	}
	if m := reAskSince.FindStringSubmatch(q); len(m) == 2 {
		intent.Since = m[1]
	}
	if m := reAskUntil.FindStringSubmatch(q); len(m) == 2 {
		intent.Until = m[1]
	}
	if intent.LastN == 0 && !intent.All && len(intent.RunIDs) == 0 && (intent.Threads != 0 || intent.Since != "" || intent.Until != "" || intent.ObjectSize != "") {
		intent.All = true
	}
}

func threadFilter(q string) (int, bool) {
	m := reAskThreads.FindStringSubmatch(q)
	if len(m) == 0 {
		return 0, false
	}
	raw := ""
	for _, part := range m[1:] {
		if part != "" {
			raw = part
		}
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 1_000_000 {
		return 0, false
	}
	return n, true
}

func sizeFilter(q string) (string, bool) {
	m := reAskSize.FindStringSubmatch(q)
	if len(m) != 3 {
		return "", false
	}
	unit := map[string]string{"kib": "KiB", "mib": "MiB", "gib": "GiB", "tib": "TiB", "pib": "PiB"}[m[2]]
	if unit == "" || m[1] == "0" {
		return "", false
	}
	return m[1] + unit, true
}

func unresolvedRunIntent(refs []string, runs []catalogRun) askIntent {
	for _, ref := range refs {
		_, n := resolveRunRef(ref, runs)
		if n == 0 {
			return askIntent{Tool: askToolClarify, Missing: askMissingNotFound, Baseline: ref}
		}
		if n > 1 {
			return askIntent{Tool: askToolClarify, Missing: askMissingAmbiguous, Baseline: ref}
		}
	}
	return askIntent{Tool: askToolClarify, Missing: askMissingRuns}
}

func expandFollowUp(question string, history []string) string {
	if len(history) == 0 {
		return question
	}
	q := normalizeAskQuestion(question)
	prev := strings.TrimSpace(history[len(history)-1])
	switch {
	case q == "list" || q == "list them" || strings.HasPrefix(q, "list each") || strings.HasPrefix(q, "list the"):
		return prev + " list each recorded value"
	case strings.HasPrefix(q, "what about "):
		return swapFirstPhase(prev, strings.TrimSpace(strings.TrimPrefix(q, "what about ")))
	default:
		return question
	}
}

func swapFirstPhase(prev, phase string) string {
	re := regexp.MustCompile(`(?i)\b(create|verify|delete|write|read)\b`)
	loc := re.FindStringIndex(prev)
	if loc == nil {
		return prev + " " + phase
	}
	return prev[:loc[0]] + phase + prev[loc[1]:]
}

func compoundAsk(a *app, question string, runs []catalogRun) (askResponse, bool) {
	q := normalizeAskQuestion(question)
	if !strings.Contains(q, "how many") {
		return askResponse{}, false
	}
	metric, ambiguous := metricFromQuestion(q)
	if metric == "" || ambiguous {
		return askResponse{}, false
	}
	idx := strings.Index(q, " and ")
	if idx < 0 || !strings.Contains(q[:idx], "how many") {
		return askResponse{}, false
	}
	rest := strings.TrimSpace(q[idx+len(" and "):])
	count := summaryAsk(runs)
	otherIntent := resolveAskIntent(matchAskQuestion(rest), runs)
	other := a.validatedExecute(otherIntent, runs)
	if otherIntent.Tool == askToolClarify || otherIntent.Tool == askToolSummary {
		other.Answer = count.Answer + " The other part of the question was not calculated: " + other.Answer
	} else {
		other.Answer = count.Answer + " " + other.Answer
	}
	other.OK = true
	return other, true
}

func resolveRunRef(ref string, runs []catalogRun) (string, int) {
	ref = strings.TrimSpace(ref)
	switch ref {
	case askRefNewest:
		if len(runs) > 0 {
			return runs[0].ID, 1
		}
		return "", 0
	case askRefSecond:
		if len(runs) > 1 {
			return runs[1].ID, 1
		}
		return "", 0
	}
	if ref == "" {
		return "", 0
	}
	var exact, folded, label, partial []string
	low := strings.ToLower(ref)
	for _, run := range runs {
		switch {
		case run.ID == ref:
			exact = append(exact, run.ID)
		case strings.EqualFold(run.ID, ref):
			folded = append(folded, run.ID)
		case strings.EqualFold(run.Label, ref) || strings.EqualFold(run.Name, ref):
			label = append(label, run.ID)
		case len(ref) >= 3 && (strings.Contains(strings.ToLower(run.ID), low) || strings.Contains(strings.ToLower(run.Label), low) || strings.Contains(strings.ToLower(run.Name), low)):
			partial = append(partial, run.ID)
		}
	}
	for _, set := range [][]string{exact, folded, label, partial} {
		if len(set) > 0 {
			return set[0], len(set)
		}
	}
	return "", 0
}
