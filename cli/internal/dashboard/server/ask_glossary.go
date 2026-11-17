package server

// Glossary text describes what the dashboard already records. It does not quote a measurement.
var askGlossary = map[string]string{
	"iops":              "IOPS is the operations-per-second rate SPT recorded for a phase. On catalog totals this is TPAvg from the phase totals file. It is not a capacity rating, and a missing totals file is not zero IOPS.",
	"bandwidth":         "Bandwidth is the MiB/s SPT recorded for a phase (BWAvg on catalog totals, or the live sample's bandwidth_mib_s). It is reported separately from IOPS. A missing sample is not zero bandwidth.",
	"throughput":        "In this dashboard, throughput is not one number. It is the pair of recorded rates: IOPS and bandwidth (MiB/s). Ask reports them separately and does not add them together.",
	"p50":               "P50 latency is the median operation latency in microseconds (half of the recorded operations completed at or below it). It is not the average and not the maximum.",
	"p99":               "P99 latency is the 99th percentile operation latency in microseconds: about 99% of recorded operations completed at or below it. It is not the maximum, not the average, and not a service-level guarantee.",
	"latency":           "Latency in this dashboard is the time an operation took, in microseconds. The cards and compare view use P50 (median) and P99 (99th percentile). Say which one you want before asking for a number.",
	"failed_ops":        "Failed operations are the count SPT recorded in CountFail for a phase, or failed_count on a live sample. A phase that was not recorded is missing, not a failure count of zero. A recorded zero means the totals file contained zero.",
	"corrupt_ops":       "Corrupt objects are the integrity failures SPT recorded (CountCorrupt). Nil means the run did not record a corrupt count. A recorded zero is a real zero, and any count above zero is the number in the totals file.",
	"successful_ops":    "Successful operations are SPT's CountSucc for a phase, or the live sample's cumulative success count. A run with no phase totals has no successful-operation measurement.",
	"data_status":       "Data status says whether a live sample is present, missing, or delayed. No data means the poll had nothing to show. It is not a measured zero. Delayed means an older sample is being shown and is labeled as delayed.",
	"fleet_partial":     "Incomplete fleet aggregate means SPT marked the merged fleet metrics partial, so the aggregate is incomplete or its contributor list does not line up. The warning quotes the fields SPT sent. It does not invent a cause.",
	"metrics_gap":       "A telemetry gap means the run is active and this poll has no live sample. The empty sample is a gap, not a measured zero.",
	"sample_delayed":    "Delayed telemetry means the newest live timestamp is older than the dashboard's staleness window. The UI keeps the old numbers and labels them delayed instead of replacing them with zero.",
	"node_no_data":      "Client metrics unavailable means that machine's /metrics/json did not return a usable live sample on this poll. Its cells are no data, not zero.",
	"failed_operations": "Failed operations reported is the run warning raised when a live sample's failed-operation count is present and greater than zero. The text quotes that count. A missing count does not become a warning of zero.",
	"missing_vs_zero":   "No. Missing IOPS means that phase total was not recorded. It is not the same as a measured zero, and it is not counted as zero.",
}
