package server

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
)

// askPoint is one measured or missing input. Value is nil when the metric was not recorded.
type askPoint struct {
	RunID  string   `json:"run_id,omitempty"`
	Phase  string   `json:"phase,omitempty"`
	Metric string   `json:"metric"`
	Label  string   `json:"label,omitempty"`
	Value  *float64 `json:"value"`
	Status string   `json:"status"`
	Source string   `json:"source,omitempty"`
	Detail string   `json:"detail,omitempty"`
}

type askSummary struct {
	Phase    string   `json:"phase,omitempty"`
	Metric   string   `json:"metric"`
	Stat     string   `json:"stat"`
	Value    *float64 `json:"value"`
	Status   string   `json:"status"`
	Included int      `json:"included"`
	Missing  int      `json:"missing"`
	Runs     []string `json:"runs,omitempty"`
	Unit     string   `json:"unit,omitempty"`
	Detail   string   `json:"detail,omitempty"`
}

type askCompareRow struct {
	RunID      string   `json:"run_id"`
	BaselineID string   `json:"baseline_id"`
	Phase      string   `json:"phase"`
	Metric     string   `json:"metric"`
	Label      string   `json:"label"`
	Baseline   *float64 `json:"baseline"`
	Value      *float64 `json:"value"`
	DeltaPct   *float64 `json:"delta_pct"`
	Flag       string   `json:"flag"`
	Reason     string   `json:"reason,omitempty"`
	Status     string   `json:"status"`
	Source     string   `json:"source,omitempty"`
}

type askWarningRow struct {
	RunID    string `json:"run_id,omitempty"`
	Code     string `json:"code"`
	Severity string `json:"severity,omitempty"`
	Observed string `json:"observed"`
	Host     string `json:"host,omitempty"`
	Metric   string `json:"metric,omitempty"`
	Source   string `json:"source,omitempty"`
	Phase    string `json:"phase,omitempty"`
}

type askResponse struct {
	OK            bool            `json:"ok"`
	Mode          string          `json:"mode"`
	Provider      string          `json:"provider,omitempty"`
	Model         string          `json:"model,omitempty"`
	Answer        string          `json:"answer,omitempty"`
	Intent        string          `json:"intent,omitempty"`
	Clarification string          `json:"clarification,omitempty"`
	Notice        string          `json:"notice,omitempty"`
	Error         string          `json:"error,omitempty"`
	Window        string          `json:"window,omitempty"`
	Provenance    []askPoint      `json:"provenance"`
	Summaries     []askSummary    `json:"summaries,omitempty"`
	Comparisons   []askCompareRow `json:"comparisons,omitempty"`
	Warnings      []askWarningRow `json:"warnings,omitempty"`
	InterpretedAs string          `json:"interpreted_as,omitempty"`
	// FallbackUsed is true when the primary provider failed and the other one
	// produced the interpretation. The answer text is still server-computed.
	FallbackUsed bool   `json:"fallback_used,omitempty"`
	FallbackFrom string `json:"fallback_from,omitempty"`
}

func newAskResponse(intent askIntent) askResponse {
	return askResponse{OK: true, Intent: intent.Tool, Provenance: []askPoint{}}
}

func executeAsk(a *app, intent askIntent, runs []catalogRun) askResponse {
	switch intent.Tool {
	case askToolExplain:
		return explainAsk(intent.Metric)
	case askToolAggregate:
		return aggregateAsk(intent, runs)
	case askToolCompare:
		return compareGroupAsk(a, intent, runs)
	case askToolLive:
		return liveAsk(a, intent)
	case askToolRank:
		return rankAsk(intent, runs)
	case askToolTrend:
		return trendAsk(a, intent, runs)
	case askToolLiveHist:
		return liveVsHistoryAsk(a, intent, runs)
	case askToolDetails:
		return runDetailsAsk(a, intent, runs)
	case askToolDerive:
		return deriveAsk(intent, runs)
	case askToolWarnings:
		return warningsAsk(a, intent, runs)
	case askToolSummary:
		return summaryAsk(runs)
	case askToolAnalyze:
		return analyzeAsk(intent, runs)
	default:
		return clarifyAsk(intent.Missing)
	}
}

func explainAsk(topic string) askResponse {
	resp := newAskResponse(askIntent{Tool: askToolExplain, Metric: topic})
	text, ok := askGlossary[topic]
	if !ok {
		return clarifyAsk(askMissingMetric)
	}
	resp.Answer = text
	resp.Provenance = []askPoint{{
		Metric: topic,
		Label:  metricLabel(topic),
		Status: askStatusPresent,
		Detail: "glossary",
		Source: "dashboard metric glossary",
	}}
	return resp
}

func clarifyAsk(missing string) askResponse {
	return clarifyIntent(askIntent{Tool: askToolClarify, Missing: missing})
}

func clarifyIntent(intent askIntent) askResponse {
	if intent.Missing == "" {
		intent.Missing = askMissingUnknown
	}
	resp := newAskResponse(intent)
	resp.Clarification = clarifyText(intent.Missing)
	if intent.Missing == askMissingNotFound {
		resp.Clarification = fmt.Sprintf("Run not found: %s. It is not in the catalog, and no other run was substituted.", intent.Baseline)
	}
	if intent.Missing == askMissingAmbiguous {
		resp.Clarification = fmt.Sprintf("Run id %s matches more than one catalog run. Name the full id. No run was substituted.", intent.Baseline)
	}
	resp.Answer = resp.Clarification
	return resp
}

func clarifyText(missing string) string {
	switch missing {
	case askMissingWindow:
		return "Which runs should I use? Name them, or say the last N runs, or all catalog runs. I will not assume a window."
	case askMissingMetric:
		return "Which metric should I use? I can read IOPS, bandwidth, throughput (IOPS and bandwidth separately), P50 latency, P99 latency, failed operations, corrupt objects, or successful operations."
	case askMissingRuns:
		return "I need two catalog runs, named clearly enough to match one run each. I will not pick a pair for you."
	case askMissingPhase:
		return "Which phase should I use: write, read, verify, or delete? Phases are reported separately and are not averaged together."
	case askMissingStat:
		return "Which statistic should I compute: average, minimum, maximum, or sum? I can also list each recorded value."
	default:
		return "I can explain a metric, aggregate recorded values over a window you name, compare two catalog runs, read the live sample, or list run warnings. I need one of those to be specific."
	}
}

func summaryAsk(runs []catalogRun) askResponse {
	resp := newAskResponse(askIntent{Tool: askToolSummary})
	resp.Window = "full catalog scan"
	resp.Answer = fmt.Sprintf("The results catalog has %d run%s.", len(runs), plural(len(runs)))
	resp.Summaries = []askSummary{{
		Metric: "catalog_runs", Stat: "count", Value: floatPtr(float64(len(runs))),
		Status: askStatusPresent, Included: len(runs),
	}}
	points := make([]askPoint, 0, len(runs))
	for _, run := range runs {
		points = append(points, askPoint{
			RunID: run.ID, Metric: "catalog_runs", Label: firstNonempty(run.Label, run.Name),
			Status: askStatusPresent, Source: run.Status, Detail: run.StartedAt,
		})
	}
	resp.Provenance = points
	return resp
}

func aggregateAsk(intent askIntent, runs []catalogRun) askResponse {
	resp := newAskResponse(intent)
	selected, window := selectAskRuns(intent, runs)
	kept, dropped := splitByFilter(selected, intent)
	resp.Window = window
	for _, drop := range dropped {
		resp.Provenance = append(resp.Provenance, missingPoint(drop.Run, "", intent.Metric, drop.Reason))
	}
	if len(dropped) > 0 {
		window += ". " + exclusionSentence(dropped)
		resp.Window = window
	}
	selected = kept
	if len(selected) == 0 {
		resp.Answer = noMatchAnswer(intent, len(dropped))
		resp.Summaries = []askSummary{}
		for _, metric := range expandAskMetrics(intent.Metric) {
			resp.Summaries = append(resp.Summaries, askSummary{Metric: metric, Stat: intent.Stat, Status: askStatusMissing})
		}
		return resp
	}
	phaseKeys := phaseKeysFor(selected, intent.Op, intent.Phase)
	var lines []string
	metrics := intent.Metrics
	if len(metrics) == 0 {
		metrics = expandAskMetrics(intent.Metric)
	}
	for _, metric := range metrics {
		if len(phaseKeys) == 0 {
			resp.Summaries = append(resp.Summaries, askSummary{Metric: metric, Stat: intent.Stat, Status: askStatusMissing, Missing: len(selected)})
			for _, run := range selected {
				resp.Provenance = append(resp.Provenance, missingPoint(run, "", metric, "No matching phase was recorded."))
			}
			lines = append(lines, fmt.Sprintf("%s is missing for every selected run. That is not zero.", metricLabel(metric)))
			continue
		}
		for _, key := range phaseKeys {
			summary, points := reducePhase(intent.Stat, metric, key, selected, intent.Op, intent.Phase)
			resp.Summaries = append(resp.Summaries, summary)
			resp.Provenance = append(resp.Provenance, points...)
			lines = append(lines, summarySentence(summary))
		}
	}
	resp.Answer = strings.Join(lines, " ") + " " + window + ". Recorded zeros stay zeros. A run with no matching phase is missing and was not counted as zero." + cohortNote(selected)
	return resp
}

func phaseKeysFor(runs []catalogRun, op, phase string) []string {
	seen := map[string]bool{}
	var keys []string
	for _, run := range runs {
		for _, p := range run.Phases {
			if !phaseSelected(p, op, phase) || seen[p.Key] {
				continue
			}
			seen[p.Key] = true
			keys = append(keys, p.Key)
		}
	}
	if phase != "" && len(keys) == 0 {
		return []string{phase}
	}
	return keys
}

func reducePhase(stat, metric, phase string, runs []catalogRun, op, phaseFilter string) (askSummary, []askPoint) {
	summary := askSummary{Phase: phase, Metric: metric, Stat: stat, Unit: metricUnit(metric), Status: askStatusMissing}
	points := make([]askPoint, 0, len(runs))
	hits := make([]askHit, 0, len(runs))
	for _, run := range runs {
		p, ok := findSelectedPhase(run, phase, op, phaseFilter)
		if !ok {
			summary.Missing++
			points = append(points, missingPoint(run, phase, metric, "Phase not recorded on this run."))
			continue
		}
		value, recorded := phaseMetricValue(p, metric)
		if !recorded {
			summary.Missing++
			points = append(points, missingPoint(run, phase, metric, "Metric not recorded in "+p.SourceFile+"."))
			continue
		}
		summary.Included++
		hits = append(hits, askHit{id: run.ID, v: *value})
		points = append(points, askPoint{
			RunID: run.ID, Phase: p.Key, Metric: metric, Label: metricLabel(metric),
			Value: value, Status: askStatusPresent, Source: p.SourceFile,
		})
	}
	if stat == askStatReport {
		summary.Status = askStatusPresent
		if summary.Included == 0 {
			summary.Status = askStatusMissing
		}
		summary.Runs = hitIDs(hits)
		if len(hits) == 1 {
			summary.Value = floatPtr(hits[0].v)
		} else if len(hits) > 1 {
			parts := make([]string, len(hits))
			for i, hit := range hits {
				parts[i] = hit.id + " " + formatAskNumber(hit.v)
			}
			summary.Detail = strings.Join(parts, "; ")
		}
		return summary, points
	}
	if len(hits) == 0 && stat != askStatCount {
		return summary, points
	}
	applyAskStat(&summary, hits)
	return summary, points
}

func summarySentence(s askSummary) string {
	where := metricLabel(s.Metric)
	if s.Phase != "" {
		where += " on " + s.Phase
	}
	if s.Status != askStatusPresent || (s.Stat != askStatReport && s.Stat != askStatCount && s.Value == nil) {
		why := fmt.Sprintf("%d run%s had no recorded value", s.Missing, plural(s.Missing))
		if s.Detail != "" {
			why = s.Detail
		}
		return fmt.Sprintf("%s is missing (%s; %d recorded, %d missing).", where, why, s.Included, s.Missing)
	}
	if s.Stat == askStatReport {
		if s.Included == 1 && s.Value != nil {
			return fmt.Sprintf("%s is %s.", where, formatAskNumber(*s.Value))
		}
		if s.Detail != "" {
			return fmt.Sprintf("%s is listed per run: %s (%d recorded, %d missing).", where, s.Detail, s.Included, s.Missing)
		}
		return fmt.Sprintf("%s is listed per run (%d recorded, %d missing).", where, s.Included, s.Missing)
	}
	who := ""
	if s.Stat == askStatMin || s.Stat == askStatMax {
		who = " from " + strings.Join(s.Runs, ", ")
	}
	return fmt.Sprintf("%s %s is %s%s (%d recorded, %d missing).", s.Stat, where, formatAskNumber(*s.Value), who, s.Included, s.Missing)
}

func compareAsk(a *app, intent askIntent, runs []catalogRun) askResponse {
	resp := newAskResponse(intent)
	base, okB := findCatalogID(runs, intent.RunA)
	other, okO := findCatalogID(runs, intent.RunB)
	if !okB || !okO {
		return clarifyAsk(askMissingRuns)
	}
	resp.Window = "catalog totals for " + base.ID + " (baseline) and " + other.ID
	rule := defaultCompareSettings()
	if a != nil {
		if candidate := a.effectiveSettings().Compare; candidate.validate() == nil {
			rule = candidate
		}
	}
	want := map[string]bool{}
	for _, metric := range expandAskMetrics(intent.Metric) {
		want[metric] = true
	}
	for _, delta := range compareRuns(base, []catalogRun{other}, rule) {
		if !want[delta.Metric] {
			continue
		}
		phase, ok := findSelectedPhase(other, delta.Phase, intent.Op, intent.Phase)
		if intent.Op != "" || intent.Phase != "" {
			if !ok || !phaseSelected(phase, intent.Op, intent.Phase) {
				continue
			}
		}
		row := askCompareRow{
			RunID: other.ID, BaselineID: base.ID, Phase: delta.Phase, Metric: delta.Metric,
			Label: delta.Label, Baseline: delta.Baseline, Value: delta.Value, DeltaPct: delta.DeltaPct,
			Flag: delta.Flag, Reason: delta.Reason, Source: phase.SourceFile,
			Status: askStatusPresent,
		}
		if delta.Flag == flagNoData || delta.Value == nil || delta.Baseline == nil {
			row.Status = askStatusMissing
		}
		resp.Comparisons = append(resp.Comparisons, row)
		resp.Provenance = append(resp.Provenance,
			comparePoint(base.ID, delta.Phase, delta.Metric, delta.Baseline, "baseline"),
			comparePoint(other.ID, delta.Phase, delta.Metric, delta.Value, "candidate"),
		)
	}
	if len(resp.Comparisons) == 0 {
		for metric := range want {
			resp.Comparisons = append(resp.Comparisons, askCompareRow{
				RunID: other.ID, BaselineID: base.ID, Metric: metric, Label: metricLabel(metric),
				Flag: flagNoData, Status: askStatusMissing, Reason: "No matching phase was recorded.",
			})
			resp.Provenance = append(resp.Provenance, missingPoint(other, intent.Phase, metric, "No matching phase was recorded."))
		}
	}
	resp.Answer = compareSentences(resp.Comparisons) + " The baseline is " + base.ID + ". Deltas use the dashboard threshold check, not a claim of statistical significance. Missing values are not shown as zero."
	return resp
}

func compareSentences(rows []askCompareRow) string {
	parts := make([]string, 0, len(rows))
	for _, row := range rows {
		name := row.Label
		if row.Phase != "" {
			name += " on " + row.Phase
		}
		if row.Status == askStatusMissing || row.Baseline == nil || row.Value == nil {
			parts = append(parts, name+" is missing ("+row.Flag+").")
			continue
		}
		delta := "no percentage (baseline is zero or was not comparable)"
		if row.DeltaPct != nil {
			delta = formatAskNumber(*row.DeltaPct) + "%"
		}
		parts = append(parts, fmt.Sprintf("%s is %s on the baseline and %s on %s (%s, flag %s).", name, formatAskNumber(*row.Baseline), formatAskNumber(*row.Value), row.RunID, delta, row.Flag))
	}
	return strings.Join(parts, " ")
}

func comparePoint(runID, phase, metric string, value *float64, role string) askPoint {
	status := askStatusPresent
	detail := role
	if value == nil {
		status = askStatusMissing
		detail = role + "; metric not recorded"
	}
	return askPoint{RunID: runID, Phase: phase, Metric: metric, Label: metricLabel(metric), Value: value, Status: status, Detail: detail}
}

func liveAsk(a *app, intent askIntent) askResponse {
	resp := newAskResponse(intent)
	resp.Window = "current live sample"
	snap, err := a.liveSnapshot()
	if err != nil {
		resp.OK = false
		resp.Error = "Could not read the live run."
		resp.Answer = resp.Error
		resp.Provenance = []askPoint{{Metric: intent.Metric, Status: askStatusMissing, Detail: "Live metrics could not be read."}}
		return resp
	}
	if !snap.Active {
		resp.Answer = "There is no live run. Current bandwidth and IOPS are missing, not zero."
		resp.Provenance = []askPoint{{Metric: intent.Metric, Status: askStatusMissing, Detail: "No run is active."}}
		return resp
	}
	if intent.Metric == askMetricRunStatus {
		resp.Answer = fmt.Sprintf("A live run is active: %s, phase %s, status %s.", snap.RunID, firstNonempty(snap.Phase, "unreported"), firstNonempty(snap.Status, "running"))
		resp.Provenance = []askPoint{{
			RunID: snap.RunID, Metric: askMetricRunStatus, Status: askStatusPresent,
			Detail: snap.Phase, Source: "live job",
		}}
		return resp
	}
	return fillLiveMetric(resp, snap, intent)
}

func fillLiveMetric(resp askResponse, snap askLiveSnap, intent askIntent) askResponse {
	metrics := snap.Metrics
	status := str(metrics[keyDataStatus])
	sample := newestLiveSample(metrics)
	opType := ""
	stamp := str(metrics[keyUpdatedAt])
	if sample != nil {
		opType = str(sample[keyOpType])
		if ts := str(sample[keyTimestamp]); ts != "" {
			stamp = ts
		}
	}
	source := firstNonempty(str(metrics[keySourceFile]), "live metrics")
	if status == dataNoData || sample == nil {
		resp.Answer = fmt.Sprintf("The live run %s has no current sample. %s is missing, not zero.", snap.RunID, metricLabel(intent.Metric))
		resp.Provenance = []askPoint{{RunID: snap.RunID, Metric: intent.Metric, Status: askStatusMissing, Source: source, Detail: "no sample"}}
		return resp
	}
	if !sampleOpMatches(opType, intent.Op) {
		resp.Answer = fmt.Sprintf("The current sample for %s is %s, so %s %s is missing. The %s value was not substituted.", snap.RunID, firstNonempty(opType, "an unreported operation"), intent.Op, metricLabel(intent.Metric), firstNonempty(opType, "other"))
		resp.Provenance = []askPoint{{RunID: snap.RunID, Phase: opType, Metric: intent.Metric, Status: askStatusMissing, Source: source, Detail: "current operation is " + opType + " at " + stamp}}
		return resp
	}
	var lines []string
	for _, metric := range expandAskMetrics(intent.Metric) {
		value, ok := sampleMetricValue(sample, metric)
		point := askPoint{RunID: snap.RunID, Phase: opType, Metric: metric, Label: metricLabel(metric), Source: source, Detail: stamp}
		if !ok {
			point.Status = askStatusMissing
			lines = append(lines, metricLabel(metric)+" was not in the live sample at "+stamp+". Missing, not zero.")
		} else if status == dataDelayed {
			point.Status = askStatusDelayed
			point.Value = floatPtr(value)
			lines = append(lines, fmt.Sprintf("%s at %s is %s, and the sample is delayed.", metricLabel(metric), stamp, formatAskNumber(value)))
		} else {
			point.Status = askStatusPresent
			point.Value = floatPtr(value)
			lines = append(lines, fmt.Sprintf("Current %s for %s (%s) at %s is %s.", metricLabel(metric), snap.RunID, firstNonempty(opType, snap.Phase), stamp, formatAskNumber(value)))
		}
		resp.Provenance = append(resp.Provenance, point)
	}
	resp.Answer = strings.Join(lines, " ")
	return resp
}

func warningsAsk(a *app, intent askIntent, runs []catalogRun) askResponse {
	resp := newAskResponse(intent)
	resp.Window = "saved run warnings, live warnings, and catalog totals with a recorded failure count above zero"
	switch intent.Scope {
	case askScopeLive:
		resp.Window = "warnings on the live run"
	case askScopeSaved:
		resp.Window = "warning files saved for dashboard runs"
	}
	var rows []askWarningRow
	if a != nil && intent.Scope != askScopeLive {
		rows = append(rows, a.savedWarningRows()...)
		if intent.Scope != askScopeSaved {
			rows = append(rows, catalogFailureWarnings(runs)...)
		}
	}
	if a != nil && intent.Scope != askScopeSaved {
		liveRows, note := a.liveWarningRows()
		rows = append(rows, liveRows...)
		if note != "" {
			resp.Notice = note
		}
	}
	resp.Warnings = rows
	if len(rows) == 0 {
		resp.Answer = "No run warnings were recorded for that scope. That is not a measurement of zero failures."
		return resp
	}
	resp.Answer = fmt.Sprintf("%d run warning%s. Each line is an observation the server already recorded.", len(rows), plural(len(rows)))
	for _, row := range rows {
		resp.Provenance = append(resp.Provenance, askPoint{
			RunID: row.RunID, Phase: row.Phase, Metric: firstNonempty(row.Metric, row.Code),
			Label: row.Code, Status: askStatusPresent, Source: row.Source, Detail: row.Observed,
		})
	}
	return resp
}

func catalogFailureWarnings(runs []catalogRun) []askWarningRow {
	var rows []askWarningRow
	for _, run := range runs {
		for _, phase := range run.Phases {
			if phase.Failed <= 0 {
				continue
			}
			rows = append(rows, askWarningRow{
				RunID: run.ID, Code: warnFailedOps, Severity: levelWarn, Phase: phase.Key,
				Metric: metricFailed, Source: phase.SourceFile,
				Observed: fmt.Sprintf("%s recorded %s failed operation(s) on %s.", run.ID, formatAskNumber(phase.Failed), phase.Key),
			})
		}
	}
	return rows
}

func (a *app) savedWarningRows() []askWarningRow {
	if a == nil || a.stateDir == "" {
		return nil
	}
	entries, err := os.ReadDir(a.stateDir)
	if err != nil {
		return nil
	}
	var rows []askWarningRow
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".warnings.json") {
			continue
		}
		runID := strings.TrimSuffix(name, ".warnings.json")
		for _, warning := range a.loadRunWarningStructs(runID) {
			rows = append(rows, askWarningRow{
				RunID: runID, Code: warning.Code, Severity: warning.Severity, Observed: warning.Observed,
				Host: warning.Host, Metric: warning.Metric, Source: warning.Source,
			})
		}
	}
	return rows
}

func (a *app) liveWarningRows() ([]askWarningRow, string) {
	snap, err := a.liveSnapshot()
	if err != nil {
		return nil, "Live warnings could not be read."
	}
	if !snap.Active || snap.Metrics == nil {
		return nil, ""
	}
	list := buildRunWarnings(snap.Metrics, time.Now())
	rows := make([]askWarningRow, 0, len(list))
	for _, warning := range list {
		rows = append(rows, askWarningRow{
			RunID: snap.RunID, Code: warning.Code, Severity: warning.Severity, Observed: warning.Observed,
			Host: warning.Host, Metric: warning.Metric, Source: warning.Source,
		})
	}
	return rows, ""
}

func selectAskRuns(intent askIntent, runs []catalogRun) ([]catalogRun, string) {
	if len(intent.RunIDs) > 0 {
		out := make([]catalogRun, 0, len(intent.RunIDs))
		for _, id := range intent.RunIDs {
			if run, ok := findCatalogID(runs, id); ok {
				out = append(out, run)
			}
		}
		return out, "named catalog runs"
	}
	if intent.All {
		return runs, "all catalog runs, newest first, up to the catalog limit"
	}
	n := intent.LastN
	if n > len(runs) {
		n = len(runs)
	}
	if n < 0 {
		n = 0
	}
	return append([]catalogRun(nil), runs[:n]...), fmt.Sprintf("newest %d catalog runs by started_at, or by folder time when no start was recorded", intent.LastN)
}

func findCatalogID(runs []catalogRun, id string) (catalogRun, bool) {
	for _, run := range runs {
		if run.ID == id {
			return run, true
		}
	}
	return catalogRun{}, false
}

func findSelectedPhase(run catalogRun, key, op, phase string) (catalogPhase, bool) {
	for _, p := range run.Phases {
		if key != "" && !strings.EqualFold(p.Key, key) {
			continue
		}
		if !phaseSelected(p, op, phase) {
			continue
		}
		return p, true
	}
	return catalogPhase{}, false
}

func phaseSelected(p catalogPhase, op, phase string) bool {
	if phase != "" && !strings.EqualFold(p.Key, phase) && !strings.EqualFold(p.OpType, phase) && !strings.EqualFold(p.Step, phase) {
		return false
	}
	return phaseOpMatch(p, op)
}

func phaseOpMatch(p catalogPhase, op string) bool {
	step := strings.ToUpper(p.Step)
	kind := strings.ToUpper(p.OpType)
	key := strings.ToUpper(p.Key)
	switch op {
	case "", askOpAny:
		return true
	case askOpRead:
		return kind == phaseRead || strings.Contains(key, phaseRead) || strings.Contains(step, phaseRead)
	case askOpWrite, askOpCreate:
		return kind == phaseCreate || kind == askPhaseWrite || strings.Contains(step, phaseCreate) || strings.Contains(step, askPhaseWrite) || key == phaseCreate || key == askPhaseWrite
	case askOpVerify:
		return strings.Contains(step, phaseVerify) || strings.Contains(key, phaseVerify) || kind == phaseVerify || kind == phaseRead
	case askOpDelete:
		return kind == phaseDelete || strings.Contains(step, phaseDelete) || strings.Contains(step, "CLEANUP") || strings.Contains(key, phaseDelete)
	default:
		return strings.EqualFold(kind, op) || strings.EqualFold(key, op)
	}
}

// phaseMetricValue reports a pointer only when the totals row recorded the field.
// Failed and successful counts are recorded for every parsed phase, including a real zero.
// IOPS, bandwidth, latency, and corrupt stay missing when the pointer is nil.
func phaseMetricValue(p catalogPhase, metric string) (*float64, bool) {
	switch metric {
	case metricIOPS:
		return p.IOPS, p.IOPS != nil
	case metricBandwidth:
		return p.Bandwidth, p.Bandwidth != nil
	case metricP50Latency:
		return p.P50, p.P50 != nil
	case metricP99Latency:
		return p.P99, p.P99 != nil
	case metricCorrupt:
		return p.Corrupt, p.Corrupt != nil
	case metricFailed:
		v := p.Failed
		return &v, true
	case keySuccessfulOps:
		v := p.Successful
		return &v, true
	default:
		return nil, false
	}
}

func missingPoint(run catalogRun, phase, metric, detail string) askPoint {
	return askPoint{RunID: run.ID, Phase: phase, Metric: metric, Label: metricLabel(metric), Status: askStatusMissing, Detail: detail}
}

func sampleOpMatches(opType, want string) bool {
	if want == "" || want == askOpAny {
		return true
	}
	return phaseOpMatch(catalogPhase{OpType: opType, Key: opType, Step: opType}, want)
}

func sampleMetricValue(sample map[string]any, metric string) (float64, bool) {
	switch metric {
	case metricIOPS:
		return num(sample, keyIntervalIOPS)
	case metricBandwidth:
		return num(sample, metricBandwidth)
	case metricP50Latency:
		return num(sample, metricP50Latency)
	case metricP99Latency:
		if v, ok := num(sample, sptP99Latency); ok {
			return v, true
		}
		return num(sample, metricP99Latency)
	case metricFailed:
		return num(sample, keyCountFailed)
	case metricCorrupt:
		return num(sample, metricCorrupt)
	case keySuccessfulOps:
		return num(sample, keyCumulativeOps)
	default:
		return 0, false
	}
}

func newestLiveSample(metrics map[string]any) map[string]any {
	if metrics == nil {
		return nil
	}
	if samples, ok := metrics[keySamples].([]map[string]any); ok && len(samples) > 0 {
		return samples[0]
	}
	raw, ok := metrics[keySamples].([]any)
	if !ok || len(raw) == 0 {
		return nil
	}
	sample, _ := raw[0].(map[string]any)
	return sample
}

func formatAskNumber(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "missing"
	}
	s := strconv.FormatFloat(v, 'f', 4, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	if s == "" || s == "-" {
		return "0"
	}
	return s
}

func floatPtr(v float64) *float64 { return &v }

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

type askHit struct {
	id string
	v  float64
}

func meanHits(hits []askHit) float64 {
	return sumHits(hits) / float64(len(hits))
}

func sumHits(hits []askHit) float64 {
	total := 0.0
	for _, h := range hits {
		total += h.v
	}
	return total
}

func hitIDs(hits []askHit) []string {
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = h.id
	}
	return out
}

func tiedIDs(hits []askHit, value float64) []string {
	var out []string
	for _, h := range hits {
		if h.v == value {
			out = append(out, h.id)
		}
	}
	return out
}

func metricUnit(metric string) string {
	switch metric {
	case metricIOPS:
		return "op/s"
	case metricBandwidth:
		return "MiB/s"
	case metricP50Latency, metricP99Latency:
		return "µs"
	default:
		return ""
	}
}
