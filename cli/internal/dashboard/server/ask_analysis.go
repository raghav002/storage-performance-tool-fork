package server

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

func noMatchAnswer(intent askIntent, excluded int) string {
	switch {
	case intent.Threads != 0:
		return fmt.Sprintf("No runs match threads=%d. %d runs in the window were left out and were not averaged.", intent.Threads, excluded)
	case intent.ObjectSize != "":
		return fmt.Sprintf("No runs match object size %s. %d runs in the window were left out and were not averaged.", intent.ObjectSize, excluded)
	default:
		return "No catalog runs matched that window. There is no average to invent, and missing runs are not zero."
	}
}

func driverClass(run catalogRun) string {
	blob := strings.ToLower(run.Workload + " " + run.S3Driver)
	switch {
	case strings.Contains(blob, "mock"):
		return "mock"
	case strings.TrimSpace(blob) == "":
		return ""
	default:
		return "s3"
	}
}

func cohortNote(runs []catalogRun) string {
	var mockN, s3N int
	for _, run := range runs {
		switch driverClass(run) {
		case "mock":
			mockN++
		case "s3":
			s3N++
		}
	}
	if mockN > 0 && s3N > 0 {
		return fmt.Sprintf(" This mixes %d mock and %d S3 runs, so it is not a matched cohort.", mockN, s3N)
	}
	return ""
}

func analyzeAsk(intent askIntent, runs []catalogRun) askResponse {
	switch intent.Analysis {
	case askAnalysisUnsupported:
		return unsupportedAnalysis(intent)
	case askAnalysisCoverage:
		return coverageAsk(intent, runs)
	case askAnalysisTail:
		return tailRatioAsk(intent, runs)
	case askAnalysisFailure:
		return failureFractionAsk(intent, runs)
	case askAnalysisScaling:
		return threadScalingAsk(intent, runs)
	case askAnalysisRegression:
		return regressionAsk(intent, runs)
	case askAnalysisTradeoff:
		return tradeoffAsk(intent, runs)
	case askAnalysisIQR:
		return iqrAsk(intent, runs)
	case askAnalysisPeers:
		return peerRegressionAsk(intent, runs)
	default:
		return clarifyAsk(askMissingUnknown)
	}
}

func unsupportedAnalysis(intent askIntent) askResponse {
	resp := newAskResponse(intent)
	resp.Notice = "This part is not supported. No substitute total was computed."
	switch intent.Metric {
	case "per_client":
		resp.Answer = "Unsupported: per-client series are not in the catalog. Overall IOPS was not substituted for a per-client figure."
	case "eta":
		resp.Answer = "Unsupported: there is no remaining-time estimate. A progress percent was not turned into an ETA."
	case "http_error":
		resp.Answer = "Unsupported: HTTP status codes are not a catalog field. Failed operations were not reported as HTTP errors."
	case "log":
		resp.Answer = "Unsupported: log text is not read. An engine error log cannot be pasted from Ask."
	case "cause":
		resp.Answer = "Unsupported: hardware and version are not evidence of a cause. No cause was assigned from the IOPS values."
	default:
		resp.Answer = "That analysis is not supported. No number was computed."
	}
	return resp
}

// phaseContract reads the run's recorded expectedStepIds. A workload name does
// not say which phases were planned: write-verify cleanup is optional, and a
// recorded DELETE total is kept even when the name never mentions delete.
// known is false when that plan was not stored.
func phaseContract(run catalogRun, op string) (expected, known bool) {
	if !run.PlanKnown {
		return false, false
	}
	want := op
	if op == askOpCreate {
		want = askOpWrite
	}
	for _, role := range run.ExpectedRoles {
		if role == want {
			return true, true
		}
	}
	return false, true
}

func runHasPhase(run catalogRun, op string) bool {
	for _, phase := range run.Phases {
		if phaseOpMatch(phase, op) {
			return true
		}
	}
	return false
}

func coverageAsk(intent askIntent, runs []catalogRun) askResponse {
	if len(intent.Ops) > 0 || intent.Op == askOpVerify || intent.Op == askOpDelete || intent.Op == askOpRead {
		return phaseCoverageAsk(intent, runs)
	}
	return metricCoverageAsk(intent, runs)
}

func phaseCoverageAsk(intent askIntent, runs []catalogRun) askResponse {
	resp := newAskResponse(intent)
	selected, window := selectAskRuns(intent, runs)
	resp.Window = window
	ops := intent.Ops
	if len(ops) == 0 {
		ops = []string{intent.Op}
	}
	lines := make([]string, 0, len(ops))
	for _, op := range ops {
		line, summary, point := phaseCoverage(op, selected)
		lines = append(lines, line)
		resp.Summaries = append(resp.Summaries, summary)
		resp.Provenance = append(resp.Provenance, point)
	}
	resp.Answer = strings.Join(lines, " ")
	if len(ops) > 1 {
		resp.Answer += " Each named phase is reported on its own, in the order asked."
	}
	return resp
}

func phaseCoverage(op string, selected []catalogRun) (string, askSummary, askPoint) {
	label := strings.ToUpper(op)
	observed, absent := 0, 0
	expected, expectedMissing, notInPlan, observedOutsidePlan, unknown, unparsed := 0, 0, 0, 0, 0, 0
	for _, run := range selected {
		has := runHasPhase(run, op)
		if has {
			observed++
		} else {
			absent++
		}
		exp, known := phaseContract(run, op)
		if !known {
			if run.UnparsedPlan {
				unparsed++
			} else {
				unknown++
			}
			continue
		}
		if exp {
			expected++
			if !has {
				expectedMissing++
			}
			continue
		}
		notInPlan++
		if has {
			observedOutsidePlan++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s totals are recorded on %d of %d runs in this window. %d runs have no %s totals.", label, observed, len(selected), absent, label)
	if expected > 0 || notInPlan > 0 {
		fmt.Fprintf(&b, " The recorded plan expects %s on %d runs and it is absent on %d of those.", label, expected, expectedMissing)
		if notInPlan > 0 {
			fmt.Fprintf(&b, " %d runs have a recorded plan that does not list %s.", notInPlan, label)
		}
		if observedOutsidePlan > 0 {
			fmt.Fprintf(&b, " %d of those still have recorded %s totals, and those totals are counted.", observedOutsidePlan, label)
		}
	}
	if unknown > 0 {
		fmt.Fprintf(&b, " The recorded step plan is absent for %d runs, so expectation is unknown: this cannot determine whether these absent totals were expected.", unknown)
	}
	if unparsed > 0 {
		fmt.Fprintf(&b, " %d runs list expected steps but none have a recognized phase role, so expectation is unknown: this cannot determine whether these absent totals were expected.", unparsed)
	}
	b.WriteString(" A workload name is not a phase plan. A missing phase is not zero. No cause was assigned.")
	line := b.String()
	detail := fmt.Sprintf("recorded %d; no totals %d; plan expects %d; absent from plan %d; recorded outside plan %d; plan unknown %d; unparsed plan %d; window %d",
		observed, absent, expected, expectedMissing, observedOutsidePlan, unknown, unparsed, len(selected))
	summary := askSummary{
		Phase: label, Metric: "coverage", Stat: "recorded", Value: floatPtr(float64(observed)),
		Status: askStatusPresent, Included: observed, Missing: expectedMissing, Detail: detail,
	}
	point := askPoint{
		Phase: label, Metric: "coverage", Label: label + " recorded", Value: floatPtr(float64(observed)),
		Status: askStatusPresent, Detail: detail,
	}
	return line, summary, point
}

func metricCoverageAsk(intent askIntent, runs []catalogRun) askResponse {
	resp := newAskResponse(intent)
	selected, window := selectAskRuns(intent, runs)
	resp.Window = window
	metric := intent.Metric
	if metric == "" {
		metric = metricIOPS
	}
	phase := firstPhaseKey(selected, intent.Op, intent.Phase)
	_, points := reducePhase(askStatReport, metric, phase, selected, intent.Op, intent.Phase)
	present, missing := 0, 0
	for _, point := range points {
		if point.Status == askStatusPresent {
			present++
		} else {
			missing++
		}
	}
	resp.Provenance = points
	resp.Answer = fmt.Sprintf("%s on %s is recorded for %d of %d runs in this window. %d are missing and were not treated as zero. An average of the recorded subset is not a complete-population figure.",
		metricLabel(metric), phase, present, len(selected), missing)
	resp.Summaries = []askSummary{{
		Phase: phase, Metric: metric, Stat: "coverage", Value: floatPtr(float64(present)),
		Status: askStatusPresent, Included: present, Missing: missing,
	}}
	return resp
}

func recordedMetric(run catalogRun, op, metric string) (catalogPhase, float64, bool) {
	for _, phase := range run.Phases {
		if !phaseOpMatch(phase, op) {
			continue
		}
		value, ok := phaseMetricValue(phase, metric)
		if ok && value != nil {
			return phase, *value, true
		}
		return phase, 0, false
	}
	return catalogPhase{}, 0, false
}

func tailRatioAsk(intent askIntent, runs []catalogRun) askResponse {
	resp := newAskResponse(intent)
	selected, window := selectAskRuns(intent, runs)
	resp.Window = window
	op := intent.Op
	if op == "" {
		op = askOpWrite
	}
	var lines []string
	for _, run := range selected {
		p99Phase, p99, p99OK := recordedMetric(run, op, metricP99Latency)
		_, p50, p50OK := recordedMetric(run, op, metricP50Latency)
		phase := p99Phase.Key
		if phase == "" {
			phase = firstPhaseKey(selected, op, "")
		}
		if !p99OK || !p50OK || p50 == 0 {
			resp.Provenance = append(resp.Provenance, missingPoint(run, phase, "p99_p50", "P99 and P50 must both be recorded, and P50 must not be zero."))
			continue
		}
		ratio := p99 / p50
		resp.Provenance = append(resp.Provenance, askPoint{
			RunID: run.ID, Phase: phase, Metric: "p99_p50", Label: "P99/P50", Value: floatPtr(ratio), Status: askStatusPresent,
			Detail: fmt.Sprintf("%s µs / %s µs; recorded percentiles for this run only", formatAskNumber(p99), formatAskNumber(p50)),
		})
		lines = append(lines, fmt.Sprintf("%s %s P99/P50 is %s (%s µs / %s µs).", run.ID, phase, formatAskNumber(ratio), formatAskNumber(p99), formatAskNumber(p50)))
	}
	if len(lines) == 0 {
		resp.Answer = "P99/P50 is missing. Both percentiles have to be recorded on the run, and the ratio is not filled in."
		return resp
	}
	resp.Answer = strings.Join(lines, " ") + " Each ratio uses that run's own recorded percentiles. They are not combined into one pooled percentile."
	return resp
}

func failureFractionAsk(intent askIntent, runs []catalogRun) askResponse {
	resp := newAskResponse(intent)
	selected, window := selectAskRuns(intent, runs)
	resp.Window = window
	op := intent.Op
	if op == "" {
		op = askOpWrite
	}
	var lines []string
	for _, run := range selected {
		phase, ok := firstMatchingPhase(run, op)
		if !ok {
			resp.Provenance = append(resp.Provenance, missingPoint(run, "", metricFailed, "Phase not recorded, so the failure fraction is missing rather than zero."))
			continue
		}
		denom := phase.Successful + phase.Failed
		if denom <= 0 {
			resp.Provenance = append(resp.Provenance, missingPoint(run, phase.Key, metricFailed, "Successful and failed counts are both zero, so the fraction is undefined."))
			continue
		}
		fraction := phase.Failed / denom
		resp.Provenance = append(resp.Provenance, askPoint{
			RunID: run.ID, Phase: phase.Key, Metric: "failure_fraction", Label: "Failure fraction", Value: floatPtr(fraction), Status: askStatusPresent,
			Detail: fmt.Sprintf("%s failed / (%s successful + %s failed)", formatAskNumber(phase.Failed), formatAskNumber(phase.Successful), formatAskNumber(phase.Failed)),
		})
		lines = append(lines, fmt.Sprintf("%s %s failure fraction is %s (%s failed of %s operations).", run.ID, phase.Key, formatAskNumber(fraction), formatAskNumber(phase.Failed), formatAskNumber(denom)))
	}
	if len(lines) == 0 {
		resp.Answer = "Failure fraction is missing where the phase or the operation counts were not recorded. Those runs were not treated as zero."
		return resp
	}
	resp.Answer = strings.Join(lines, " ") + " A missing phase stays missing."
	return resp
}

func firstMatchingPhase(run catalogRun, op string) (catalogPhase, bool) {
	for _, phase := range run.Phases {
		if phaseOpMatch(phase, op) {
			return phase, true
		}
	}
	return catalogPhase{}, false
}

func threadScalingAsk(intent askIntent, runs []catalogRun) askResponse {
	resp := newAskResponse(intent)
	selected, window := selectAskRuns(intent, runs)
	resp.Window = window
	op := intent.Op
	if op == "" {
		op = askOpWrite
	}
	metric := intent.Metric
	if metric == "" || metric == askMetricThroughput {
		metric = metricIOPS
	}
	type bucket struct {
		threads int64
		values  []float64
		ids     []string
	}
	groups := map[string]map[int64]*bucket{}
	if intent.Phase == "write-verify" {
		matched := make([]catalogRun, 0, len(selected))
		for _, run := range selected {
			if strings.Contains(strings.ToLower(run.Workload), "write-verify") {
				matched = append(matched, run)
			}
		}
		selected = matched
	}
	for _, run := range selected {
		if run.Threads <= 0 {
			continue
		}
		_, value, ok := recordedMetric(run, op, metric)
		if !ok {
			continue
		}
		key := configFamily(run)
		if groups[key] == nil {
			groups[key] = map[int64]*bucket{}
		}
		item := groups[key][run.Threads]
		if item == nil {
			item = &bucket{threads: run.Threads}
			groups[key][run.Threads] = item
		}
		item.values = append(item.values, value)
		item.ids = append(item.ids, run.ID)
	}
	var bestKey string
	bestLevels := 0
	for key, levels := range groups {
		if len(levels) > bestLevels {
			bestKey = key
			bestLevels = len(levels)
		}
	}
	if bestLevels < 2 {
		resp.Answer = "Thread scaling needs at least two recorded thread counts on runs that match workload, object size, object count, host count, and driver. That comparison is not available. No efficiency number was invented."
		return resp
	}
	levels := make([]*bucket, 0, bestLevels)
	for _, item := range groups[bestKey] {
		levels = append(levels, item)
	}
	sort.Slice(levels, func(i, j int) bool { return levels[i].threads < levels[j].threads })
	base := levels[0]
	baseMedian := medianOf(base.values)
	baseRate := baseMedian / float64(base.threads)
	parts := []string{fmt.Sprintf("At %d threads the median %s is %s (%s per thread).", base.threads, metricLabel(metric), formatAskNumber(baseMedian), formatAskNumber(baseRate))}
	for _, level := range levels[1:] {
		med := medianOf(level.values)
		rate := med / float64(level.threads)
		eff := rate / baseRate
		resp.Provenance = append(resp.Provenance, askPoint{
			RunID: strings.Join(level.ids, ","), Metric: metric, Label: "IOPS per thread", Value: floatPtr(rate), Status: askStatusPresent,
			Detail: fmt.Sprintf("%d threads; median %s; efficiency %s versus %d threads", level.threads, formatAskNumber(med), formatAskNumber(eff), base.threads),
		})
		parts = append(parts, fmt.Sprintf("At %d threads the median is %s (%s per thread, %s of the %d-thread rate).", level.threads, formatAskNumber(med), formatAskNumber(rate), formatAskNumber(eff), base.threads))
	}
	resp.Answer = strings.Join(parts, " ") + " Workload, size, object count, host count, and driver match; only threads differ. Two or more thread counts are a comparison of recorded medians, not a fitted curve and not evidence of a hardware limit."
	return resp
}

func configFamily(run catalogRun) string {
	return strings.Join([]string{
		run.Workload, run.ObjectSize, fmt.Sprintf("%d", run.ObjectCount), fmt.Sprintf("%d", run.HostCount), run.S3Driver,
	}, "|")
}

func medianOf(values []float64) float64 {
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n%2 == 1 {
		return sorted[n/2]
	}
	return (sorted[n/2-1] + sorted[n/2]) / 2
}

func regressionAsk(intent askIntent, runs []catalogRun) askResponse {
	return baselineDeltaAsk(intent, runs, false)
}

func tradeoffAsk(intent askIntent, runs []catalogRun) askResponse {
	return baselineDeltaAsk(intent, runs, true)
}

func baselineDeltaAsk(intent askIntent, runs []catalogRun, tradeoff bool) askResponse {
	resp := newAskResponse(intent)
	selected, window := selectAskRuns(intent, runs)
	resp.Window = window
	base, ok := findCatalogID(runs, intent.Baseline)
	if !ok {
		resp.Answer = "The baseline run was not found. No comparison was guessed."
		return resp
	}
	op := intent.Op
	if op == "" {
		op = askOpWrite
	}
	metric := intent.Metric
	if metric == "" || metric == askMetricThroughput {
		metric = metricIOPS
	}
	_, baseValue, baseOK := recordedMetric(base, op, metric)
	_, baseP99, baseP99OK := recordedMetric(base, op, metricP99Latency)
	var excluded, missing int
	type row struct {
		id       string
		value    float64
		deltaPct float64
		p99      float64
		p99Pct   float64
		p99OK    bool
	}
	var worse []row
	var improvedP99 []row
	for _, run := range selected {
		if run.ID == base.ID {
			continue
		}
		if diffs := settingsDifferences(base, run); len(diffs) > 0 {
			excluded++
			resp.Provenance = append(resp.Provenance, missingPoint(run, "", metric, "Not comparable: "+strings.Join(diffs, "; ")+"."))
			continue
		}
		_, value, valueOK := recordedMetric(run, op, metric)
		if !baseOK || !valueOK || baseValue == 0 {
			missing++
			resp.Provenance = append(resp.Provenance, missingPoint(run, "", metric, "Metric missing on the run or the baseline."))
			continue
		}
		delta := (value - baseValue) / math.Abs(baseValue) * 100
		item := row{id: run.ID, value: value, deltaPct: delta}
		_, p99, p99OK := recordedMetric(run, op, metricP99Latency)
		if p99OK && baseP99OK && baseP99 != 0 {
			item.p99 = p99
			item.p99OK = true
			item.p99Pct = (p99 - baseP99) / math.Abs(baseP99) * 100
		}
		resp.Provenance = append(resp.Provenance, askPoint{
			RunID: run.ID, Metric: metric, Label: metricLabel(metric), Value: floatPtr(value), Status: askStatusPresent,
			Detail: fmt.Sprintf("baseline %s %s; delta %s%%", base.ID, formatAskNumber(baseValue), formatAskNumber(delta)),
		})
		if higherBetterMetric(metric) && delta < 0 || !higherBetterMetric(metric) && delta > 0 {
			worse = append(worse, item)
		}
		if tradeoff && higherBetterMetric(metric) && delta > 0 && item.p99OK && item.p99Pct > 0 {
			improvedP99 = append(improvedP99, item)
		}
	}
	if tradeoff {
		if len(improvedP99) == 0 {
			resp.Answer = fmt.Sprintf("No comparable run both improved %s and recorded a higher P99 than %s. P99 here is each run's own percentile, not a pooled percentile. This is not a causal tradeoff. %d runs were not comparable and %d were missing the metric.",
				metricLabel(metric), base.ID, excluded, missing)
			return resp
		}
		first := improvedP99[0]
		resp.Answer = fmt.Sprintf("%s improved %s by %s%% versus %s and its recorded P99 is higher (%s µs). That is an association of two recorded summaries, not a cause, and not a pooled percentile. %d runs were not comparable.",
			first.id, metricLabel(metric), formatAskNumber(first.deltaPct), base.ID, formatAskNumber(first.p99), excluded)
		return resp
	}
	if len(worse) == 0 {
		resp.Answer = fmt.Sprintf("No comparable run is worse than %s on %s. %d runs were excluded because the workload, size, object count, threads, host count, or driver did not match. %d comparable runs were missing the metric. No cause was inferred.",
			base.ID, metricLabel(metric), excluded, missing)
		return resp
	}
	sort.Slice(worse, func(i, j int) bool {
		return math.Abs(worse[i].deltaPct) > math.Abs(worse[j].deltaPct)
	})
	top := worse[0]
	resp.Answer = fmt.Sprintf("Largest %s regression versus %s is %s at %s (%s%%). Phase filter %s. %d comparable runs were worse, %d runs were not comparable, %d comparable runs were missing the metric. The figure is a change in the recorded phase total, not a cause.",
		metricLabel(metric), base.ID, top.id, formatAskNumber(top.value), formatAskNumber(top.deltaPct), op, len(worse), excluded, missing)
	return resp
}

func iqrAsk(intent askIntent, runs []catalogRun) askResponse {
	resp := newAskResponse(intent)
	selected, window := selectAskRuns(intent, runs)
	resp.Window = window
	base, ok := findCatalogID(runs, intent.Baseline)
	if intent.Baseline == "" {
		return windowIQRAsk(intent, runs)
	}
	if !ok {
		resp.Answer = "IQR needs an explicit reference run so the cohort stays comparable. None was found."
		return resp
	}
	op := intent.Op
	if op == "" {
		op = askOpWrite
	}
	metric := intent.Metric
	if metric == "" || metric == askMetricThroughput {
		metric = metricIOPS
	}
	var values []float64
	var excluded, missing int
	for _, run := range selected {
		if len(settingsDifferences(base, run)) > 0 {
			excluded++
			continue
		}
		_, value, valueOK := recordedMetric(run, op, metric)
		if !valueOK {
			missing++
			continue
		}
		values = append(values, value)
		resp.Provenance = append(resp.Provenance, askPoint{
			RunID: run.ID, Metric: metric, Label: metricLabel(metric), Value: floatPtr(value), Status: askStatusPresent,
			Detail: "included in the comparable cohort, including the reference run",
		})
	}
	if len(values) < 4 {
		resp.Answer = fmt.Sprintf("IQR was not computed. Comparable recorded %s values: %d. At least 4 are required. %d runs did not match %s and %d comparable runs were missing the metric. This would be a spread of run-level summaries, not a pooled percentile.",
			metricLabel(metric), len(values), excluded, base.ID, missing)
		return resp
	}
	sort.Float64s(values)
	med := medianOf(values)
	q1 := linearPercentile(values, 0.25)
	q3 := linearPercentile(values, 0.75)
	iqr := q3 - q1
	low := q1 - 1.5*iqr
	high := q3 + 1.5*iqr
	var outliers []string
	for _, point := range resp.Provenance {
		if point.Value == nil {
			continue
		}
		if *point.Value < low || *point.Value > high {
			outliers = append(outliers, point.RunID)
		}
	}
	outlierText := "No recorded value sits outside the 1.5 IQR fences."
	if len(outliers) > 0 {
		outlierText = "Outside the fences: " + strings.Join(outliers, ", ") + "."
	}
	resp.Answer = fmt.Sprintf("Among runs matching %s, median %s is %s and the IQR is %s (Q1 %s, Q3 %s). %s Fences are %s to %s. %d runs were not comparable and %d were missing the metric. The reference run only anchors the config. This is not a pooled percentile and not a cause.",
		base.ID, metricLabel(metric), formatAskNumber(med), formatAskNumber(iqr), formatAskNumber(q1), formatAskNumber(q3), outlierText, formatAskNumber(low), formatAskNumber(high), excluded, missing)
	resp.Summaries = []askSummary{{
		Metric: metric, Stat: "median", Value: floatPtr(med), Status: askStatusPresent, Included: len(values), Missing: missing,
		Detail: "IQR " + formatAskNumber(iqr),
	}}
	return resp
}

func linearPercentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if len(sorted) == 1 {
		return sorted[0]
	}
	rank := p * float64(len(sorted)-1)
	lo := int(math.Floor(rank))
	hi := int(math.Ceil(rank))
	if lo == hi {
		return sorted[lo]
	}
	weight := rank - float64(lo)
	return sorted[lo]*(1-weight) + sorted[hi]*weight
}

func windowIQRAsk(intent askIntent, runs []catalogRun) askResponse {
	resp := newAskResponse(intent)
	selected, window := selectAskRuns(intent, runs)
	resp.Window = window
	op := intent.Op
	if op == "" {
		op = askOpWrite
	}
	metric := intent.Metric
	if metric == "" || metric == askMetricThroughput {
		metric = metricIOPS
	}
	type point struct {
		id    string
		value float64
	}
	var points []point
	missing := 0
	for _, run := range selected {
		_, value, ok := recordedMetric(run, op, metric)
		if !ok {
			missing++
			continue
		}
		points = append(points, point{run.ID, value})
		resp.Provenance = append(resp.Provenance, askPoint{
			RunID: run.ID, Metric: metric, Label: metricLabel(metric), Value: floatPtr(value), Status: askStatusPresent,
		})
	}
	if len(points) < 4 {
		resp.Answer = fmt.Sprintf("IQR was not computed for this window. Recorded %s values: %d, missing: %d. At least 4 recorded values are required. No outlier was guessed.", metricLabel(metric), len(points), missing)
		return resp
	}
	values := make([]float64, len(points))
	for i, point := range points {
		values[i] = point.value
	}
	sort.Float64s(values)
	q1 := linearPercentile(values, 0.25)
	q3 := linearPercentile(values, 0.75)
	iqr := q3 - q1
	low, high := q1-1.5*iqr, q3+1.5*iqr
	var outliers []string
	for _, point := range points {
		if point.value < low || point.value > high {
			outliers = append(outliers, fmt.Sprintf("%s (%s)", point.id, formatAskNumber(point.value)))
		}
	}
	outlierText := "No recorded value is outside the 1.5 IQR fences."
	if len(outliers) > 0 {
		outlierText = "Outside 1.5 IQR: " + strings.Join(outliers, ", ") + "."
	}
	resp.Answer = fmt.Sprintf("Median %s is %s and the IQR is %s. %s Fences are %s to %s. This is a spread of run-level summaries, not a pooled percentile.%s",
		metricLabel(metric), formatAskNumber(medianOf(values)), formatAskNumber(iqr), outlierText, formatAskNumber(low), formatAskNumber(high), cohortNote(selected))
	return resp
}

func peerRegressionAsk(intent askIntent, runs []catalogRun) askResponse {
	resp := newAskResponse(intent)
	selected, window := selectAskRuns(intent, runs)
	resp.Window = window
	if len(selected) == 0 {
		resp.Answer = "No runs were in that window, so there is no matched cohort and no regression verdict."
		return resp
	}
	op := intent.Op
	if op == "" {
		op = askOpWrite
	}
	latest := selected[0]
	var peers []catalogRun
	for _, run := range selected[1:] {
		if run.Threads == latest.Threads && strings.EqualFold(run.ObjectSize, latest.ObjectSize) {
			peers = append(peers, run)
		}
	}
	_, latestValue, latestOK := recordedMetric(latest, op, metricIOPS)
	if !latestOK {
		resp.Answer = fmt.Sprintf("%s has no CREATE IOPS, so it cannot be scored against peers. Missing is not zero.", latest.ID)
		return resp
	}
	if len(peers) == 0 {
		resp.Answer = fmt.Sprintf("No other run in this window shares thread count %d and object size %s with %s. There is no matched cohort, so this is not a regression verdict.", latest.Threads, latest.ObjectSize, latest.ID)
		return resp
	}
	values := make([]float64, 0, len(peers))
	for _, peer := range peers {
		_, value, ok := recordedMetric(peer, op, metricIOPS)
		if !ok {
			continue
		}
		values = append(values, value)
		resp.Provenance = append(resp.Provenance, askPoint{
			RunID: peer.ID, Metric: metricIOPS, Label: "IOPS", Value: floatPtr(value), Status: askStatusPresent,
			Detail: "matched thread count and object size",
		})
	}
	if len(values) == 0 {
		resp.Answer = "Matched peers did not record CREATE IOPS. No regression number was invented."
		return resp
	}
	med := medianOf(values)
	delta := (latestValue - med) / math.Abs(med) * 100
	verdict := "No. It is not below the median of those peers."
	if med != 0 && delta < -10 {
		verdict = "Yes. It is more than 10% below the median of those peers."
	}
	resp.Answer = fmt.Sprintf("%s %s CREATE IOPS is %s. The median of peers with the same thread count and object size is %s (%s%%). %s%s",
		verdict, latest.ID, formatAskNumber(latestValue), formatAskNumber(med), formatAskNumber(delta), "Peers are only matched on thread count and object size.", cohortNote(append(peers, latest)))
	return resp
}
