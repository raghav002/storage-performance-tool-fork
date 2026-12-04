import type {
  CatalogRun,
  CompareDelta,
  CompareFlag,
  Job,
  Metrics,
  SeriesPoint,
} from "../types";

export const maxCompare = 6;

export type CatalogFilters = {
  q: string;
  source: "" | "dashboard" | "cli";
  status: "" | "complete" | "partial" | "malformed" | "failed";
};

export function catalogQuery(f: CatalogFilters): string {
  const p = new URLSearchParams();
  if (f.q.trim()) p.set("q", f.q.trim());
  if (f.source) p.set("source", f.source);
  if (f.status) p.set("status", f.status);
  const s = p.toString();
  return s ? `/api/catalog?${s}` : "/api/catalog";
}

export type RuleOverrides = {
  threshold_pct?: number;
  latency_floor_us?: number;
  min_ops?: number;
};

export function compareQuery(
  ids: string[],
  baseline: string,
  rule: RuleOverrides = {},
): string {
  const p = new URLSearchParams();
  for (const id of ids) p.append("id", id);
  if (baseline) p.set("baseline", baseline);
  for (const [k, v] of Object.entries(rule))
    if (typeof v === "number" && Number.isFinite(v)) p.set(k, String(v));
  return `/api/catalog/compare?${p.toString()}`;
}

/** Toggle a run in the compare selection, keeping at most maxCompare runs. */
export function toggleSelection(selected: string[], id: string): string[] {
  if (selected.includes(id)) return selected.filter((s) => s !== id);
  if (selected.length >= maxCompare) return selected;
  return [...selected, id];
}

export const flagText: Record<CompareFlag, string> = {
  regressed: "Regressed",
  improved: "Improved",
  within: "Within threshold",
  insufficient: "Too few operations",
  no_data: "No data",
  not_comparable: "Not comparable",
};

export function deltaText(d: Pick<CompareDelta, "delta_pct">): string {
  if (d.delta_pct === null || !Number.isFinite(d.delta_pct)) return "—";
  const sign = d.delta_pct > 0 ? "+" : "";
  return `${sign}${d.delta_pct.toFixed(1)}%`;
}

/** Group deltas by phase, then by metric, in the server's order. */
export function groupDeltas(
  deltas: CompareDelta[],
): Map<string, Map<string, CompareDelta[]>> {
  const out = new Map<string, Map<string, CompareDelta[]>>();
  for (const d of deltas) {
    const phase = out.get(d.phase) ?? new Map<string, CompareDelta[]>();
    const list = phase.get(d.metric) ?? [];
    list.push(d);
    phase.set(d.metric, list);
    out.set(d.phase, phase);
  }
  return out;
}

export function regressionCount(deltas: CompareDelta[]): number {
  return deltas.filter((d) => d.flag === "regressed").length;
}

export function phasesOf(
  series: Record<string, Record<string, SeriesPoint[]>>,
): string[] {
  const order = ["CREATE", "WRITE", "READ", "VERIFY", "DELETE"];
  const keys = new Set<string>();
  for (const run of Object.values(series))
    for (const k of Object.keys(run)) keys.add(k);
  return [...keys].sort((a, b) => {
    const ia = order.indexOf(a.split(":")[0]),
      ib = order.indexOf(b.split(":")[0]);
    return (ia < 0 ? 99 : ia) - (ib < 0 ? 99 : ib) || a.localeCompare(b);
  });
}

export type OverlayMetric =
  "iops" | "bandwidth_mib_s" | "p50_latency_us" | "p99_latency_us";

/** Shared elapsed extent, including gaps, and range of reported values. */
export function overlayExtent(
  lines: SeriesPoint[][],
  metric: OverlayMetric,
): { maxT: number; maxV: number; count: number } {
  let maxT = 0,
    maxV = 0,
    count = 0;
  for (const line of lines)
    for (const p of line) {
      if (!Number.isFinite(p.t) || p.t < 0) continue;
      maxT = Math.max(maxT, p.t);
      const v = p[metric];
      if (v === null || !Number.isFinite(v)) continue;
      count++;
      maxV = Math.max(maxV, v);
    }
  return { maxT, maxV, count };
}

export function runSettings(run: CatalogRun): string {
  const parts = [
    run.workload,
    run.object_count !== undefined && run.object_size
      ? `${run.object_count} × ${run.object_size}`
      : run.object_size,
    run.threads !== undefined
      ? `${run.threads} thread${run.threads === 1 ? "" : "s"}`
      : "",
    run.host_count !== undefined
      ? `${run.host_count} host${run.host_count === 1 ? "" : "s"}`
      : "",
  ];
  return parts.filter(Boolean).join(" · ") || "Settings not recorded";
}

export function logURL(
  base: string,
  level: "all" | "warn" | "error",
  tail: number,
  extra: Record<string, string> = {},
): string {
  const [path, existing = ""] = base.split("?");
  const p = new URLSearchParams(existing);
  for (const [k, v] of Object.entries(extra)) p.set(k, v);
  p.set("level", level);
  p.set("tail", String(tail));
  return `${path}?${p.toString()}`;
}

/** Human label for metrics.workload_type ("write-verify", "mock", or a saved label). */
export function workloadLabel(type?: string): string {
  const t = (type ?? "").trim();
  if (!t || t === "write-verify") return "Write + verify";
  if (t === "mock") return "Mock driver";
  return t.charAt(0).toUpperCase() + t.slice(1);
}

/**
 * Workload type to label for a run: the measured run's own type, else the job's
 * chosen driver. A mock run stopped during setup has no metrics yet and must not
 * read as write + verify.
 */
export function runWorkloadType(
  metrics?: Pick<Metrics, "workload_type"> | null,
  job?: Pick<Job, "options"> | null,
): string | undefined {
  if (metrics?.workload_type) return metrics.workload_type;
  return job?.options?.driver === "mock" ? "mock" : undefined;
}

/** A conservative match for the automatic baseline, not for manual comparison. */
export function sameRunShape(a: CatalogRun, b: CatalogRun): boolean {
  if (!a.workload || a.workload !== b.workload) return false;
  if (!(a.threads && a.threads > 0) || a.threads !== b.threads) return false;
  if (!(a.host_count && a.host_count > 0) || a.host_count !== b.host_count)
    return false;

  // Runs may be bounded by duration, object count, or both. Never infer an
  // unrecorded comparison when neither bound is known.
  const aDuration = a.duration?.trim() ?? "";
  const bDuration = b.duration?.trim() ?? "";
  const aCount = a.object_count ?? 0;
  const bCount = b.object_count ?? 0;
  if (aDuration !== bDuration || aCount !== bCount) return false;
  if (!(aDuration || aCount > 0)) return false;
  if (a.object_size !== b.object_size || a.s3_driver !== b.s3_driver)
    return false;

  // Mock runs do not need an S3 target. Only the recorded hostname (not
  // the full endpoint URL or bucket) is available for S3 runs.
  if (a.workload === "mock") return true;
  const aHost = a.endpoint_host?.trim().toLowerCase();
  const bHost = b.endpoint_host?.trim().toLowerCase();
  return Boolean(a.object_size && a.s3_driver && aHost && aHost === bHost);
}

/** Find the nearest older complete run with a known matching shape. */
export function previousRun(runs: CatalogRun[], id: string): CatalogRun | null {
  const idx = runs.findIndex((r) => r.id === id);
  if (idx < 0) return null;
  const cur = runs[idx];
  if (cur.status !== "complete") return null;
  return (
    runs
      .slice(idx + 1)
      .find((r) => r.status === "complete" && sameRunShape(r, cur)) ?? null
  );
}
