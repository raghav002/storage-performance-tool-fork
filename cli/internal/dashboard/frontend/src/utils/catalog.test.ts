import { describe, expect, it } from "vitest";
import type { CatalogRun, CompareDelta, SeriesPoint } from "../types";
import {
  catalogQuery,
  compareQuery,
  deltaText,
  groupDeltas,
  logURL,
  maxCompare,
  overlayExtent,
  phasesOf,
  previousRun,
  runWorkloadType,
  regressionCount,
  runSettings,
  sameRunShape,
  toggleSelection,
  workloadLabel,
} from "./catalog";

const pt = (t: number, iops: number | null): SeriesPoint => ({
  t,
  iops,
  bandwidth_mib_s: null,
  p50_latency_us: null,
  p99_latency_us: null,
});

const delta = (over: Partial<CompareDelta>): CompareDelta => ({
  run_id: "b",
  phase: "WRITE",
  metric: "iops",
  label: "IOPS",
  baseline: 100,
  value: 90,
  delta_pct: -10,
  flag: "regressed",
  ...over,
});

describe("catalog queries", () => {
  it("omits empty filters and trims search", () => {
    expect(catalogQuery({ q: "", source: "", status: "" })).toBe(
      "/api/catalog",
    );
    expect(
      catalogQuery({ q: "  1MiB ", source: "cli", status: "failed" }),
    ).toBe("/api/catalog?q=1MiB&source=cli&status=failed");
  });
  it("repeats id and only sends finite rule overrides", () => {
    expect(
      compareQuery(["a", "b c"], "a", {
        threshold_pct: 5,
        latency_floor_us: Number.NaN,
        min_ops: 0,
      }),
    ).toBe(
      "/api/catalog/compare?id=a&id=b+c&baseline=a&threshold_pct=5&min_ops=0",
    );
  });
  it("adds level and tail to log URLs without dropping the id", () => {
    expect(logURL("/api/catalog/log?id=x", "warn", 200)).toBe(
      "/api/catalog/log?id=x&level=warn&tail=200",
    );
    expect(logURL("/api/runs/r/log", "error", 50, { source: "console" })).toBe(
      "/api/runs/r/log?source=console&level=error&tail=50",
    );
  });
});

describe("selection", () => {
  it("toggles and caps at maxCompare", () => {
    let s: string[] = [];
    for (let i = 0; i < maxCompare + 2; i++) s = toggleSelection(s, `r${i}`);
    expect(s).toHaveLength(maxCompare);
    expect(toggleSelection(s, "r0")).not.toContain("r0");
  });
});

describe("deltas", () => {
  it("formats signed percentages and missing values", () => {
    expect(deltaText({ delta_pct: 3.333 })).toBe("+3.3%");
    expect(deltaText({ delta_pct: -10 })).toBe("-10.0%");
    expect(deltaText({ delta_pct: null })).toBe("—");
  });
  it("groups by phase then metric and counts regressions", () => {
    const ds = [
      delta({}),
      delta({ metric: "p99_latency_us", flag: "within" }),
      delta({ phase: "READ", flag: "improved" }),
      delta({ run_id: "c" }),
    ];
    const g = groupDeltas(ds);
    expect([...g.keys()]).toEqual(["WRITE", "READ"]);
    expect(g.get("WRITE")?.get("iops")).toHaveLength(2);
    expect(regressionCount(ds)).toBe(2);
  });
});

describe("series helpers", () => {
  it("orders phases by SPT step order", () => {
    expect(
      phasesOf({ a: { DELETE: [], READ: [] }, b: { CREATE: [], ZZZ: [] } }),
    ).toEqual(["CREATE", "READ", "DELETE", "ZZZ"]);
  });
  it("keeps missing sample times in the shared elapsed extent", () => {
    expect(
      overlayExtent([[pt(0, 5), pt(4, null)], [pt(2, 9)]], "iops"),
    ).toEqual({
      maxT: 4,
      maxV: 9,
      count: 2,
    });
    expect(overlayExtent([[pt(0, null)]], "iops").count).toBe(0);
  });
  it("counts zero as measured and ignores invalid sample times", () => {
    expect(
      overlayExtent([[pt(0, 0), pt(1, null), pt(Number.NaN, 10)]], "iops"),
    ).toEqual({
      maxT: 1,
      maxV: 0,
      count: 1,
    });
  });
});

describe("labels", () => {
  it("names workloads", () => {
    expect(workloadLabel(undefined)).toBe("Write + verify");
    expect(workloadLabel("write-verify")).toBe("Write + verify");
    expect(workloadLabel("mock")).toBe("Mock driver");
    expect(workloadLabel("live SPT run")).toBe("Live SPT run");
  });
  it("labels a mock run stopped before its first metrics as the mock driver", () => {
    const job = {
      options: {
        object_count: 320,
        object_size: "16MiB",
        threads: 1,
        max_runtime_seconds: 600,
        driver: "mock" as const,
      },
    };
    expect(workloadLabel(runWorkloadType(null, job))).toBe("Mock driver");
    expect(runWorkloadType({ workload_type: "write-verify" }, job)).toBe(
      "write-verify",
    );
    expect(workloadLabel(runWorkloadType(null, { options: undefined }))).toBe(
      "Write + verify",
    );
  });
  it("summarises run settings", () => {
    const run = {
      workload: "write-verify",
      object_count: 25,
      object_size: "1MiB",
      threads: 1,
      host_count: 2,
    } as CatalogRun;
    expect(runSettings(run)).toBe(
      "write-verify · 25 × 1MiB · 1 thread · 2 hosts",
    );
    expect(runSettings({} as CatalogRun)).toBe("Settings not recorded");
  });
});

const cat = (id: string, over: Partial<CatalogRun> = {}): CatalogRun => ({
  id,
  name: id,
  source: "cli",
  status: "complete",
  integrity: "passed",
  started_at: "2026-10-16T22:02:30Z",
  workload: "write-verify",
  object_size: "1MiB",
  object_count: 25,
  threads: 1,
  host_count: 1,
  s3_driver: "s3",
  endpoint_host: "s3.example.test",
  duration: "60s",
  phases: [],
  issues: [],
  modified_at: "2026-10-16T22:03:00Z",
  ...over,
});

describe("previousRun", () => {
  it("prefers the next older complete run with the same shape", () => {
    const runs = [
      cat("new"),
      cat("partial", { status: "partial" }),
      cat("different-duration", { duration: "120s" }),
      cat("same-shape"),
      cat("oldest-match"),
    ];
    expect(previousRun(runs, "new")?.id).toBe("same-shape");
  });
  it("does not fall back to an unrelated older run", () => {
    expect(
      previousRun([cat("new", { threads: 8 }), cat("only")], "new"),
    ).toBeNull();
  });

  it("does not suggest a baseline for a partial current run", () => {
    expect(
      previousRun(
        [cat("partial", { status: "partial" }), cat("older")],
        "partial",
      ),
    ).toBeNull();
  });

  it.each([
    { duration: "120s" },
    { endpoint_host: "other.example.test" },
    { endpoint_host: undefined },
    { host_count: undefined },
    { object_count: undefined },
    { s3_driver: undefined },
    { duration: undefined },
  ])("rejects mismatched or missing comparison metadata: %j", (change) => {
    expect(sameRunShape(cat("a"), cat("b", change))).toBe(false);
  });

  it("allows duration-only runs and mock runs without an S3 target", () => {
    expect(
      sameRunShape(
        cat("a", { object_count: undefined }),
        cat("b", { object_count: undefined }),
      ),
    ).toBe(true);
    const mock = {
      workload: "mock",
      endpoint_host: undefined,
      s3_driver: undefined,
      object_size: undefined,
    };
    expect(sameRunShape(cat("a", mock), cat("b", mock))).toBe(true);
  });

  it("requires a known duration or object count", () => {
    const unbounded = { duration: undefined, object_count: undefined };
    expect(sameRunShape(cat("a", unbounded), cat("b", unbounded))).toBe(false);
    const countOnly = { duration: undefined };
    expect(sameRunShape(cat("a", countOnly), cat("b", countOnly))).toBe(true);
  });

  it("does not trust two S3 runs whose target host is unrecorded", () => {
    const unknownTarget = { endpoint_host: undefined };
    expect(sameRunShape(cat("a", unknownTarget), cat("b", unknownTarget))).toBe(
      false,
    );
  });
});
