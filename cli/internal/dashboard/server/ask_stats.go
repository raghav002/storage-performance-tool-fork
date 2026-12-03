package server

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type askExclusion struct {
	Run    catalogRun
	Reason string
}

func splitByFilter(runs []catalogRun, intent askIntent) ([]catalogRun, []askExclusion) {
	kept := make([]catalogRun, 0, len(runs))
	var dropped []askExclusion
	for _, run := range runs {
		if reason := filterReason(run, intent); reason != "" {
			dropped = append(dropped, askExclusion{Run: run, Reason: reason})
			continue
		}
		kept = append(kept, run)
	}
	return kept, dropped
}

func filterReason(run catalogRun, intent askIntent) string {
	if intent.Threads != 0 {
		if run.Threads == 0 {
			return "threads were not recorded"
		}
		if run.Threads != int64(intent.Threads) {
			return "threads is " + strconv.FormatInt(run.Threads, 10)
		}
	}
	if intent.ObjectSize != "" {
		if run.ObjectSize == "" {
			return "object size was not recorded"
		}
		if !strings.EqualFold(run.ObjectSize, intent.ObjectSize) {
			return "object size is " + run.ObjectSize
		}
	}
	if intent.Since == "" && intent.Until == "" {
		return ""
	}
	day := ""
	if len(run.StartedAt) >= 10 {
		day = run.StartedAt[:10]
	}
	if day == "" {
		return "start time was not recorded"
	}
	if intent.Since != "" && day < intent.Since {
		return "started " + day + ", before " + intent.Since
	}
	if intent.Until != "" && day > intent.Until {
		return "started " + day + ", after " + intent.Until
	}
	return ""
}

func exclusionSentence(dropped []askExclusion) string {
	counts := map[string]int{}
	var order []string
	for _, drop := range dropped {
		if _, ok := counts[drop.Reason]; !ok {
			order = append(order, drop.Reason)
		}
		counts[drop.Reason]++
	}
	parts := make([]string, 0, len(order))
	for _, reason := range order {
		parts = append(parts, fmt.Sprintf("%d %s", counts[reason], reason))
	}
	return fmt.Sprintf("%d run%s excluded before the statistic: %s.", len(dropped), plural(len(dropped)), strings.Join(parts, "; "))
}

func applyAskStat(summary *askSummary, hits []askHit) {
	summary.Runs = hitIDs(hits)
	if summary.Stat == askStatCount {
		summary.Status = askStatusPresent
		summary.Value = floatPtr(float64(len(hits)))
		summary.Detail = "count of runs with a recorded value, not a measured zero"
		return
	}
	if len(hits) == 0 {
		return
	}
	values := hitValues(hits)
	switch summary.Stat {
	case askStatReport:
		if len(hits) == 1 {
			summary.Status = askStatusPresent
			summary.Value = floatPtr(hits[0].v)
		}
		return
	case askStatAverage:
		summary.Status = askStatusPresent
		summary.Value = floatPtr(meanHits(hits))
	case askStatSum:
		summary.Status = askStatusPresent
		summary.Value = floatPtr(sumHits(hits))
	case askStatMin:
		summary.Status = askStatusPresent
		best := extreme(hits, true)
		summary.Value = floatPtr(best)
		summary.Runs = tiedIDs(hits, best)
	case askStatMax:
		summary.Status = askStatusPresent
		best := extreme(hits, false)
		summary.Value = floatPtr(best)
		summary.Runs = tiedIDs(hits, best)
	case askStatMedian:
		summary.Status = askStatusPresent
		summary.Value = floatPtr(medianValues(values))
	case askStatStddev:
		if dev, ok := sampleStddev(values); ok {
			summary.Status = askStatusPresent
			summary.Value = floatPtr(dev)
			return
		}
		summary.Detail = "stddev needs at least 2 recorded values"
	case askStatP50:
		summary.Status = askStatusPresent
		summary.Value = floatPtr(percentileValues(values, 50))
	case askStatP90:
		summary.Status = askStatusPresent
		summary.Value = floatPtr(percentileValues(values, 90))
	case askStatP99:
		summary.Status = askStatusPresent
		summary.Value = floatPtr(percentileValues(values, 99))
		if len(values) == 1 {
			summary.Detail = "only one recorded value, so every percentile is that value"
		}
	default:
		summary.Detail = "statistic is not computed"
	}
}

func hitValues(hits []askHit) []float64 {
	out := make([]float64, len(hits))
	for i, hit := range hits {
		out[i] = hit.v
	}
	return out
}

func extreme(hits []askHit, low bool) float64 {
	best := hits[0].v
	for _, hit := range hits[1:] {
		if low && hit.v < best || !low && hit.v > best {
			best = hit.v
		}
	}
	return best
}

func medianValues(values []float64) float64 {
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	n := len(sorted)
	if n%2 == 1 {
		return sorted[n/2]
	}
	return (sorted[n/2-1] + sorted[n/2]) / 2
}

func sampleStddev(values []float64) (float64, bool) {
	if len(values) < 2 {
		return 0, false
	}
	mean := 0.0
	for _, v := range values {
		mean += v
	}
	mean /= float64(len(values))
	sum := 0.0
	for _, v := range values {
		d := v - mean
		sum += d * d
	}
	return math.Sqrt(sum / float64(len(values)-1)), true
}

func percentileValues(values []float64, p float64) float64 {
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	if len(sorted) == 1 {
		return sorted[0]
	}
	rank := p / 100 * float64(len(sorted)-1)
	lo := int(math.Floor(rank))
	hi := int(math.Ceil(rank))
	if lo == hi {
		return sorted[lo]
	}
	weight := rank - float64(lo)
	return sorted[lo]*(1-weight) + sorted[hi]*weight
}

func higherBetterMetric(metric string) bool {
	switch metric {
	case metricP50Latency, metricP99Latency, metricFailed, metricCorrupt:
		return false
	default:
		return true
	}
}

func rankAsk(intent askIntent, runs []catalogRun) askResponse {
	resp := newAskResponse(intent)
	selected, window := selectAskRuns(intent, runs)
	kept, dropped := splitByFilter(selected, intent)
	resp.Window = window
	if len(dropped) > 0 {
		resp.Window += ". " + exclusionSentence(dropped)
	}
	metric := intent.Metric
	phase := firstPhaseKey(kept, intent.Op, intent.Phase)
	summary, points := reducePhase(askStatReport, metric, phase, kept, intent.Op, intent.Phase)
	resp.Provenance = points
	for _, drop := range dropped {
		resp.Provenance = append(resp.Provenance, missingPoint(drop.Run, phase, metric, drop.Reason))
	}
	present := make([]askHit, 0, summary.Included)
	for _, point := range points {
		if point.Status == askStatusPresent && point.Value != nil {
			present = append(present, askHit{id: point.RunID, v: *point.Value})
		}
	}
	if len(present) == 0 {
		resp.Answer = metricLabel(metric) + " has no recorded values in this window, so there is no ranking. Missing runs were not treated as zero."
		return resp
	}
	sort.SliceStable(present, func(i, j int) bool {
		if intent.Order == askOrderLow {
			return present[i].v < present[j].v
		}
		return present[i].v > present[j].v
	})
	n := intent.TopN
	if n > len(present) {
		n = len(present)
	}
	parts := make([]string, 0, n)
	for i := 0; i < n; i++ {
		parts = append(parts, fmt.Sprintf("%d. %s %s", i+1, present[i].id, formatAskNumber(present[i].v)))
	}
	resp.Answer = fmt.Sprintf("%s %s on %s, %d recorded and %d missing. %s", intent.Order, metricLabel(metric), phase, len(present), summary.Missing, strings.Join(parts, "; "))
	resp.Summaries = []askSummary{{
		Phase: phase, Metric: metric, Stat: intent.Order, Value: floatPtr(present[0].v),
		Status: askStatusPresent, Included: len(present), Missing: summary.Missing, Runs: []string{present[0].id},
	}}
	return resp
}

func firstPhaseKey(runs []catalogRun, op, phase string) string {
	keys := phaseKeysFor(runs, op, phase)
	if len(keys) == 0 {
		return phase
	}
	return keys[0]
}

func trendAsk(a *app, intent askIntent, runs []catalogRun) askResponse {
	resp := newAskResponse(intent)
	selected, window := selectAskRuns(intent, runs)
	kept, dropped := splitByFilter(selected, intent)
	resp.Window = window + ", oldest to newest"
	chronological := reverseRuns(kept)
	phase := firstPhaseKey(chronological, intent.Op, intent.Phase)
	_, points := reducePhase(askStatReport, intent.Metric, phase, chronological, intent.Op, intent.Phase)
	resp.Provenance = points
	var previous *askPoint
	var changes []string
	recorded := 0
	for i := range points {
		point := points[i]
		if point.Status != askStatusPresent || point.Value == nil {
			changes = append(changes, point.RunID+" is missing, so the change into it is missing")
			previous = nil
			continue
		}
		recorded++
		if previous != nil && previous.Value != nil {
			changes = append(changes, changeText(previous.RunID, point.RunID, *previous.Value, *point.Value))
		}
		prev := point
		previous = &prev
	}
	if recorded < 2 {
		resp.Answer = "Percent change is missing because fewer than 2 runs recorded " + metricLabel(intent.Metric) + ". Missing values were not filled with zero."
	} else {
		resp.Answer = strings.Join(changes, " ")
	}
	if intent.Baseline != "" {
		resp.Answer += " " + baselineTrend(a, intent, chronological, runs)
	}
	if len(dropped) > 0 {
		resp.Answer += " " + exclusionSentence(dropped)
	}
	return resp
}

func reverseRuns(runs []catalogRun) []catalogRun {
	out := append([]catalogRun(nil), runs...)
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

func changeText(fromID, toID string, from, to float64) string {
	if from == 0 {
		return fmt.Sprintf("%s to %s is %s to %s; percent change is missing because the earlier value is zero.", fromID, toID, formatAskNumber(from), formatAskNumber(to))
	}
	pct := (to - from) / math.Abs(from) * 100
	return fmt.Sprintf("%s to %s changed from %s to %s (%s%%).", fromID, toID, formatAskNumber(from), formatAskNumber(to), formatAskNumber(pct))
}

func baselineTrend(a *app, intent askIntent, chronological, runs []catalogRun) string {
	base, ok := findCatalogID(runs, intent.Baseline)
	if !ok {
		return "Baseline was not found."
	}
	parts := make([]string, 0, len(chronological))
	for _, run := range chronological {
		if run.ID == base.ID {
			continue
		}
		one := intent
		one.RunA, one.RunB, one.RunIDs = base.ID, run.ID, nil
		part := compareAsk(a, one, runs)
		if len(part.Comparisons) == 0 {
			parts = append(parts, run.ID+" has no comparison row against the baseline")
			continue
		}
		row := part.Comparisons[0]
		parts = append(parts, fmt.Sprintf("%s vs baseline %s is %s", run.ID, row.Flag, row.Reason))
	}
	return "Against baseline " + base.ID + ": " + strings.Join(parts, "; ") + "."
}

func liveVsHistoryAsk(a *app, intent askIntent, runs []catalogRun) askResponse {
	resp := newAskResponse(intent)
	live := liveAsk(a, intent)
	histIntent := intent
	histIntent.Tool = askToolAggregate
	histIntent.Stat = askStatAverage
	if histIntent.LastN == 0 && len(histIntent.RunIDs) == 1 {
		histIntent.All = false
	}
	history := aggregateAsk(histIntent, runs)
	resp.Window = "live sample compared with " + history.Window
	resp.Provenance = append(resp.Provenance, live.Provenance...)
	resp.Provenance = append(resp.Provenance, history.Provenance...)
	liveValue, liveOK := firstPresent(live.Provenance, intent.Metric)
	if !liveOK {
		resp.Answer = "There is no current " + metricLabel(intent.Metric) + " sample to compare. " + live.Answer
		return resp
	}
	values := presentValues(history.Provenance, intent.Metric)
	if len(values) == 0 {
		resp.Answer = fmt.Sprintf("The live %s is %s, but no historical value was recorded in the window, so the comparison is missing.", metricLabel(intent.Metric), formatAskNumber(liveValue))
		return resp
	}
	mean := 0.0
	below := 0
	for _, v := range values {
		mean += v
		if v < liveValue {
			below++
		}
	}
	mean /= float64(len(values))
	pctRank := 100 * float64(below) / float64(len(values))
	relation := "above"
	if liveValue < mean {
		relation = "below"
	} else if liveValue == mean {
		relation = "equal to"
	}
	delta := liveValue - mean
	pct := "percent change is missing because the historical average is zero"
	if mean != 0 {
		pct = formatAskNumber((liveValue-mean)/math.Abs(mean)*100) + "% versus the average"
	}
	direction := "higher"
	if !higherBetterMetric(intent.Metric) {
		if liveValue < mean {
			direction = "lower, which is better for this metric"
		} else if liveValue > mean {
			direction = "higher, which is worse for this metric"
		}
	} else if liveValue < mean {
		direction = "lower"
	}
	resp.Answer = fmt.Sprintf("Live %s is %s, %s the historical average of %s (%s, delta %s) across %d recorded runs. It is %s. Percentile rank is %s%% of recorded historical values strictly below it. %d historical runs were missing and were not used as zero.", metricLabel(intent.Metric), formatAskNumber(liveValue), relation, formatAskNumber(mean), pct, formatAskNumber(delta), len(values), direction, formatAskNumber(pctRank), historyMissing(history))
	resp.Summaries = []askSummary{{
		Metric: intent.Metric, Stat: "live_minus_average", Value: floatPtr(delta), Status: askStatusPresent, Included: len(values),
	}}
	return resp
}

func firstPresent(points []askPoint, metric string) (float64, bool) {
	for _, point := range points {
		if point.Metric == metric && point.Status == askStatusPresent && point.Value != nil {
			return *point.Value, true
		}
	}
	return 0, false
}

func presentValues(points []askPoint, metric string) []float64 {
	var out []float64
	for _, point := range points {
		if point.Metric == metric && point.Status == askStatusPresent && point.Value != nil {
			out = append(out, *point.Value)
		}
	}
	return out
}

func historyMissing(resp askResponse) int {
	n := 0
	for _, summary := range resp.Summaries {
		n += summary.Missing
	}
	return n
}

func runDetailsAsk(a *app, intent askIntent, runs []catalogRun) askResponse {
	resp := newAskResponse(intent)
	run, ok := findCatalogID(runs, intent.RunIDs[0])
	if !ok {
		return clarifyAsk(askMissingRuns)
	}
	resp.Window = "catalog record for " + run.ID
	lines := []string{
		detailLine("workload", run.Workload),
		detailLine("object size", run.ObjectSize),
		detailCount("object count", run.ObjectCount),
		detailCount("threads", run.Threads),
		detailLine("duration", run.Duration),
		detailLine("status", run.Status),
		detailLine("integrity", run.Integrity),
		detailLine("started", run.StartedAt),
	}
	for _, phase := range run.Phases {
		lines = append(lines, fmt.Sprintf("%s failed operations %s.", phase.Key, formatAskNumber(phase.Failed)))
		if phase.Corrupt == nil {
			lines = append(lines, phase.Key+" corrupt objects were not recorded.")
			resp.Provenance = append(resp.Provenance, missingPoint(run, phase.Key, metricCorrupt, "Corrupt count was not recorded."))
		} else {
			lines = append(lines, fmt.Sprintf("%s corrupt objects %s.", phase.Key, formatAskNumber(*phase.Corrupt)))
			resp.Provenance = append(resp.Provenance, askPoint{RunID: run.ID, Phase: phase.Key, Metric: metricCorrupt, Value: phase.Corrupt, Status: askStatusPresent, Source: phase.SourceFile})
		}
		if phase.IOPS != nil {
			resp.Provenance = append(resp.Provenance, askPoint{RunID: run.ID, Phase: phase.Key, Metric: metricIOPS, Value: phase.IOPS, Status: askStatusPresent, Source: phase.SourceFile})
		}
	}
	if len(run.Issues) == 0 {
		lines = append(lines, "No catalog issues were recorded.")
	} else {
		lines = append(lines, "Catalog issues: "+strings.Join(run.Issues, "; ")+".")
	}
	lines = append(lines, errorLogLine(run))
	if a != nil {
		for _, warning := range catalogFailureWarnings([]catalogRun{run}) {
			lines = append(lines, warning.Observed)
		}
		for _, warning := range a.savedWarningRows() {
			if warning.RunID == run.ID {
				lines = append(lines, warning.Observed)
			}
		}
	}
	resp.Answer = strings.Join(lines, " ")
	return resp
}

func detailLine(name, value string) string {
	if strings.TrimSpace(value) == "" {
		return name + " was not recorded."
	}
	return name + " " + value + "."
}

func detailCount(name string, value int64) string {
	if value == 0 {
		return name + " was not recorded."
	}
	return fmt.Sprintf("%s %d.", name, value)
}

func errorLogLine(run catalogRun) string {
	if run.dir == "" {
		return "Errors log path is not available."
	}
	matches, err := filepath.Glob(filepath.Join(run.dir, "*.errors.log"))
	if err != nil || len(matches) == 0 {
		return "No errors log was recorded for this run."
	}
	total := 0
	for _, path := range matches {
		b, err := os.ReadFile(path) // #nosec G304 -- path is an errors log inside the catalog run directory
		if err != nil {
			continue
		}
		text := strings.TrimSpace(string(b))
		if text == "" {
			continue
		}
		total += len(strings.Split(text, "\n"))
	}
	return fmt.Sprintf("Errors log %s has %d line%s.", filepath.Base(matches[0]), total, plural(total))
}

func deriveAsk(intent askIntent, runs []catalogRun) askResponse {
	if intent.Convert != "" {
		return convertAsk(intent, runs)
	}
	if intent.Derive == askDerivePerThread {
		return perThreadAsk(intent, runs)
	}
	return readWriteAsk(intent, runs)
}

func perThreadAsk(intent askIntent, runs []catalogRun) askResponse {
	resp := newAskResponse(intent)
	selected, window := selectAskRuns(intent, runs)
	kept, dropped := splitByFilter(selected, intent)
	resp.Window = window + ", divided by recorded threads"
	phase := firstPhaseKey(kept, intent.Op, intent.Phase)
	_, points := reducePhase(askStatReport, intent.Metric, phase, kept, intent.Op, intent.Phase)
	lines := make([]string, 0, len(points))
	derived := make([]askHit, 0, len(points))
	for _, point := range points {
		run, ok := findCatalogID(kept, point.RunID)
		if !ok || point.Value == nil || point.Status != askStatusPresent {
			resp.Provenance = append(resp.Provenance, point)
			lines = append(lines, point.RunID+" per thread is missing")
			continue
		}
		if run.Threads <= 0 {
			resp.Provenance = append(resp.Provenance, missingPoint(run, phase, intent.Metric, "threads were not recorded, so per-thread value is missing"))
			lines = append(lines, point.RunID+" per thread is missing because threads were not recorded")
			continue
		}
		value := *point.Value / float64(run.Threads)
		resp.Provenance = append(resp.Provenance, point)
		resp.Provenance = append(resp.Provenance, askPoint{
			RunID: point.RunID, Phase: phase, Metric: intent.Metric + "_per_thread", Value: floatPtr(value),
			Status: askStatusPresent, Source: point.Source, Detail: fmt.Sprintf("%s / %d threads", formatAskNumber(*point.Value), run.Threads),
		})
		derived = append(derived, askHit{id: point.RunID, v: value})
		lines = append(lines, fmt.Sprintf("%s is %s per thread (%s / %d).", point.RunID, formatAskNumber(value), formatAskNumber(*point.Value), run.Threads))
	}
	if len(derived) == 0 {
		resp.Answer = "Per-thread " + metricLabel(intent.Metric) + " is missing. Threads or the metric were not recorded, and missing values were not treated as zero."
	} else {
		resp.Answer = strings.Join(lines, " ")
	}
	if len(dropped) > 0 {
		resp.Answer += " " + exclusionSentence(dropped)
	}
	return resp
}

func readWriteAsk(intent askIntent, runs []catalogRun) askResponse {
	resp := newAskResponse(intent)
	selected, window := selectAskRuns(intent, runs)
	kept, _ := splitByFilter(selected, intent)
	resp.Window = window + ", read and write phases kept separate"
	metric := intent.Metric
	if metric == "" || metric == askMetricThroughput {
		metric = metricBandwidth
	}
	lines := make([]string, 0, len(kept))
	for _, run := range kept {
		read, readOK := phaseValue(run, askOpRead, metric)
		write, writeOK := phaseValue(run, askOpWrite, metric)
		if !readOK || !writeOK {
			why := "read or write " + metricLabel(metric) + " was not recorded"
			resp.Provenance = append(resp.Provenance, missingPoint(run, "READ+WRITE", metric, why))
			lines = append(lines, run.ID+" read/write split is missing because "+why)
			continue
		}
		sum := read + write
		resp.Provenance = append(resp.Provenance,
			askPoint{RunID: run.ID, Phase: "READ", Metric: metric, Value: floatPtr(read), Status: askStatusPresent},
			askPoint{RunID: run.ID, Phase: "WRITE", Metric: metric, Value: floatPtr(write), Status: askStatusPresent},
		)
		if sum == 0 {
			lines = append(lines, run.ID+" read and write are both zero, so the split ratio is not defined")
			continue
		}
		share := read / sum * 100
		lines = append(lines, fmt.Sprintf("%s read %s, write %s, read share %s%%.", run.ID, formatAskNumber(read), formatAskNumber(write), formatAskNumber(share)))
	}
	if len(lines) == 0 {
		resp.Answer = "No runs were available for a read/write split."
		return resp
	}
	resp.Answer = strings.Join(lines, " ")
	return resp
}

func phaseValue(run catalogRun, op, metric string) (float64, bool) {
	for _, phase := range run.Phases {
		if !phaseOpMatch(phase, op) {
			continue
		}
		value, ok := phaseMetricValue(phase, metric)
		if ok && value != nil {
			return *value, true
		}
	}
	return 0, false
}

func convertAsk(intent askIntent, runs []catalogRun) askResponse {
	resp := newAskResponse(intent)
	if intent.Convert == askConvertMBs && intent.Metric != metricBandwidth && intent.Metric != askMetricThroughput {
		resp.Answer = metricLabel(intent.Metric) + " is not bandwidth, so it cannot be converted to MB/s."
		resp.Provenance = []askPoint{{Metric: intent.Metric, Status: askStatusMissing, Detail: "conversion does not apply"}}
		return resp
	}
	if intent.Convert == askConvertMs && intent.Metric != metricP50Latency && intent.Metric != metricP99Latency {
		resp.Answer = metricLabel(intent.Metric) + " is not a latency in microseconds, so it cannot be converted to milliseconds."
		resp.Provenance = []askPoint{{Metric: intent.Metric, Status: askStatusMissing, Detail: "conversion does not apply"}}
		return resp
	}
	base := aggregateAsk(intent, runs)
	resp.Window = base.Window
	resp.Provenance = append([]askPoint(nil), base.Provenance...)
	unit := "MB/s"
	factor := 1024.0 * 1024.0 / 1_000_000.0
	from := "MiB/s"
	if intent.Convert == askConvertMs {
		unit = "ms"
		factor = 0.001
		from = "µs"
	}
	lines := make([]string, 0, len(base.Provenance))
	for _, point := range base.Provenance {
		if point.Status != askStatusPresent || point.Value == nil {
			continue
		}
		converted := *point.Value * factor
		resp.Provenance = append(resp.Provenance, askPoint{
			RunID: point.RunID, Phase: point.Phase, Metric: point.Metric + "_" + intent.Convert,
			Value: floatPtr(converted), Status: askStatusPresent, Source: point.Source,
			Detail: formatAskNumber(*point.Value) + " " + from,
		})
		lines = append(lines, fmt.Sprintf("%s %s is %s %s (%s %s).", point.RunID, point.Phase, formatAskNumber(converted), unit, formatAskNumber(*point.Value), from))
	}
	if len(lines) == 0 {
		resp.Answer = "No recorded " + from + " values were available to convert."
		return resp
	}
	resp.Answer = strings.Join(lines, " ")
	return resp
}

func compareGroupAsk(a *app, intent askIntent, runs []catalogRun) askResponse {
	ids := intent.RunIDs
	metrics := intent.Metrics
	if len(metrics) == 0 && intent.Metric != "" {
		metrics = []string{intent.Metric}
	}
	if len(ids) < 2 {
		if len(metrics) <= 1 {
			return compareAsk(a, intent, runs)
		}
		ids = []string{intent.RunA, intent.RunB}
	}
	resp := newAskResponse(intent)
	resp.Window = "catalog totals, baseline " + ids[0]
	var answers []string
	for _, metric := range metrics {
		for _, id := range ids[1:] {
			one := intent
			one.RunA, one.RunB, one.Metric, one.RunIDs, one.Metrics = ids[0], id, metric, nil, nil
			part := compareAsk(a, one, runs)
			resp.Comparisons = append(resp.Comparisons, part.Comparisons...)
			resp.Provenance = append(resp.Provenance, part.Provenance...)
			answers = append(answers, part.Answer)
		}
	}
	resp.Answer = strings.Join(answers, " ")
	return resp
}
