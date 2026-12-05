export type Workload =
  | "write-verify"
  | "write"
  | "read"
  | "read-verify"
  | "mixed"
  | "delete"
  | "list"
  | "mock";
export type Config = {
  name: string;
  endpoint: string;
  bucket: string;
  hosts: string;
  workload: Workload;
  count: number;
  size: number;
  threads: number;
  maxRuntimeSeconds: number;
  cleanup: boolean;
};
export type Run = {
  id: string;
  config: Config;
  created: string;
  status: "running" | "completed" | "stopped" | "failed";
  elapsed: number;
  duration: number;
  fixture?: "corruption" | "missing-client" | "incomplete-results";
  example?: boolean;
  stopReason?: "reload" | "time-limit" | "user";
};
export type Phase = {
  name: string;
  kind: "setup" | "operations" | "collection";
  start: number;
  end: number;
};
export type Point = {
  t: number;
  iops: number | null;
  bandwidth: number | null;
  p50: number | null;
  p99: number | null;
  success: number;
  failed: number;
  corrupt: number;
};
export const defaults: Config = {
  name: "Quick storage check",
  endpoint: "https://storage.example:9000",
  bucket: "spt-bench",
  hosts: "client-01, client-02, client-03",
  workload: "write-verify",
  count: 100,
  size: 0.25,
  threads: 2,
  maxRuntimeSeconds: 600,
  cleanup: true,
};
export const workloads: Workload[] = [
  "write-verify",
  "write",
  "read",
  "read-verify",
  "mixed",
  "delete",
  "list",
  "mock",
];
export const workloadName = (value: Workload) =>
  ({
    "write-verify": "Write + verify",
    write: "Write",
    read: "Read",
    "read-verify": "Read + verify",
    mixed: "Mixed operations",
    delete: "Delete",
    list: "List objects",
    mock: "Mock driver",
  })[value];
export const workloadDescription = (value: Workload) =>
  ({
    "write-verify":
      "Write test objects, read them back to check their contents, then clean up.",
    write: "Create test objects and observe write performance.",
    read: "Read a prepared dataset and observe read performance.",
    "read-verify": "Read a dataset and check that its contents are intact.",
    mixed: "Run a fixed mix of 60% reads and 40% writes.",
    delete: "Delete the dataset created for this run.",
    list: "Enumerate object names without reading their contents.",
    mock: "Exercise the workflow with a mock driver.",
  })[value];
export const clients = (config: Config) =>
  config.hosts
    .split(",")
    .map((h) => h.trim())
    .filter(Boolean);
export const number = (value: number, digits = 0) =>
  new Intl.NumberFormat("en-US", { maximumFractionDigits: digits }).format(
    value,
  );
export const time = (value: number) =>
  `${String(Math.floor(value / 60)).padStart(2, "0")}:${String(Math.floor(value % 60)).padStart(2, "0")}`;
export const sizeLabel = (size: number) =>
  size < 1 ? `${number(size * 1024)} KiB` : `${number(size)} MiB`;
export const stamp = (date: string) =>
  new Intl.DateTimeFormat(undefined, {
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
  }).format(new Date(date));
export function validate(
  config: Config,
): Partial<Record<keyof Config, string>> {
  const errors: Partial<Record<keyof Config, string>> = {};
  if (!config.name.trim() || config.name.length > 70)
    errors.name = "Use a run name between 1 and 70 characters.";
  try {
    const url = new URL(config.endpoint);
    if (
      !["https:", "http:"].includes(url.protocol) ||
      url.username ||
      url.password
    )
      throw Error();
  } catch {
    errors.endpoint = "Use an HTTP or HTTPS URL without credentials.";
  }
  if (!/^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$/.test(config.bucket))
    errors.bucket =
      "Use a bucket name of 3–63 lowercase letters, numbers, dots, or hyphens.";
  const hosts = clients(config);
  if (
    !hosts.length ||
    hosts.length > 8 ||
    new Set(hosts).size !== hosts.length ||
    hosts.some(
      (h) => !/^([a-zA-Z0-9_-]+@)?[a-zA-Z0-9][a-zA-Z0-9.:-]*$/.test(h),
    ) ||
    config.hosts.split(",").some((h) => !h.trim())
  )
    errors.hosts = "Enter 1–8 unique client names, separated by commas.";
  if (!workloads.includes(config.workload))
    errors.workload = "Choose a supported workload.";
  if (
    !Number.isInteger(config.count) ||
    config.count < 1 ||
    config.count > 100000
  )
    errors.count = "Choose between 1 and 100,000 objects.";
  if (
    !Number.isFinite(config.size) ||
    config.size < 1 / 1024 ||
    config.size > 1024 ||
    !Number.isInteger(config.size * 1024)
  )
    errors.size = "Use 1 KiB–1 GiB, in whole KiB.";
  if (config.size * config.count > 102400)
    errors.count = "Keep total test data at or below 100 GiB.";
  if (
    !Number.isInteger(config.threads) ||
    config.threads < 1 ||
    config.threads > 64
  )
    errors.threads = "Choose between 1 and 64 concurrent requests per client.";
  if (
    !Number.isInteger(config.maxRuntimeSeconds) ||
    config.maxRuntimeSeconds < 10 ||
    config.maxRuntimeSeconds > 3600
  )
    errors.maxRuntimeSeconds =
      "Choose a time limit between 10 and 3,600 seconds.";
  return errors;
}
export function phasePlan(run: Run): Phase[] {
  const names = [
    "Prepare",
    ...(run.config.workload === "write-verify"
      ? ["Write", "Verify"]
      : run.config.workload === "read-verify"
        ? ["Verify"]
        : run.config.workload === "delete"
          ? ["Seed", "Delete"]
          : [workloadName(run.config.workload)]),
    ...(run.config.cleanup &&
    ["write", "write-verify", "mixed"].includes(run.config.workload)
      ? ["Cleanup"]
      : []),
    "Collect results",
  ];
  const weights = names.map((n) =>
    n === "Prepare" || n === "Collect results" ? 4 : n === "Cleanup" ? 8 : 22,
  );
  const total = weights.reduce((a, b) => a + b, 0);
  let cursor = 0;
  return names.map((name, i) => {
    const start = cursor;
    cursor += (run.duration * weights[i]) / total;
    return {
      name,
      kind:
        name === "Prepare"
          ? "setup"
          : name === "Collect results"
            ? "collection"
            : "operations",
      start,
      end: i === names.length - 1 ? run.duration : cursor,
    };
  });
}
export const phaseIndex = (run: Run) => {
  const phases = phasePlan(run);
  const index = phases.findIndex((p) => run.elapsed < p.end);
  return index < 0 ? phases.length - 1 : index;
};
export function phaseState(run: Run, phase: Phase) {
  return run.elapsed >= phase.end
    ? "Complete"
    : run.elapsed >= phase.start
      ? run.status === "running"
        ? "In progress"
        : "Partial"
      : "Not started";
}
export function snapshot(run: Run, phase: Phase, elapsed = run.elapsed): Point {
  const seconds = Math.max(0, Math.min(elapsed, phase.end) - phase.start);
  const fraction = seconds / (phase.end - phase.start);
  const count =
    phase.name === "Cleanup" && run.fixture === "corruption"
      ? run.config.count - 1
      : run.config.count;
  const attempted = Math.floor(
    count * fraction * fraction * (3 - 2 * fraction),
  );
  const corrupt =
    run.fixture === "corruption" && phase.name === "Verify" && fraction > 0.7
      ? 1
      : 0;
  const failed = corrupt;
  const gap =
    run.fixture === "missing-client" && fraction > 0.45 && fraction < 0.8;
  const operative = phase.kind === "operations" && fraction > 0;
  const base = run.id === "example-followup" ? 2.8 : 2.1;
  const iops = operative
    ? (count * 6 * fraction * (1 - fraction)) / (phase.end - phase.start)
    : null;
  return {
    t: seconds,
    iops,
    bandwidth:
      operative && !["Cleanup", "Delete", "List objects"].includes(phase.name)
        ? (iops ?? 0) * run.config.size
        : null,
    p50: operative && !gap ? base * (1 + 0.08 * Math.sin(seconds * 0.6)) : null,
    p99:
      operative && !gap
        ? base * 4 * (1 + 0.12 * Math.sin(seconds * 1.1))
        : null,
    success: phase.kind === "operations" ? attempted - failed : 0,
    failed,
    corrupt,
  };
}
export function samples(run: Run, phase: Phase): Point[] {
  if (phase.kind !== "operations" || run.elapsed <= phase.start) return [];
  const end = Math.min(run.elapsed, phase.end) - phase.start;
  const stride = Math.max(0.5, end / 240);
  const rows = Array.from({ length: Math.floor(end / stride) + 1 }, (_, i) =>
    snapshot(run, phase, phase.start + i * stride),
  );
  if (rows.at(-1)?.t !== end)
    rows.push(snapshot(run, phase, phase.start + end));
  return rows;
}
export function phaseSummary(run: Run, phase: Phase): Point {
  const last = snapshot(run, phase),
    duration = Math.max(0, Math.min(run.elapsed, phase.end) - phase.start);
  const iops =
    duration > 0 && phase.kind === "operations"
      ? last.success / duration
      : null;
  const available = last.success > 0 && phase.kind === "operations";
  const base = run.id === "example-followup" ? 2.8 : 2.1;
  return {
    ...last,
    iops,
    bandwidth:
      available && !["Cleanup", "Delete", "List objects"].includes(phase.name)
        ? (iops ?? 0) * run.config.size
        : null,
    p50: available ? base : null,
    p99: available ? base * 4 : null,
  };
}
export const primaryPhase = (run: Run) =>
  phasePlan(run).find((p) => p.kind === "operations" && p.name !== "Seed")!;
export function verification(run: Run) {
  const phase = phasePlan(run).find((p) => p.name === "Verify");
  if (!phase) return null;
  const row = snapshot(run, phase);
  return {
    verified: row.success,
    corrupt: row.corrupt,
    remaining: Math.max(0, run.config.count - row.success - row.corrupt),
    complete: run.elapsed >= phase.end,
  };
}
const common = { ...defaults, count: 10000, size: 1, threads: 4 };
export const seedRuns: Run[] = [
  {
    id: "example-baseline",
    config: { ...common, name: "Write & verify baseline" },
    created: "2026-11-17T16:00:00Z",
    status: "completed",
    elapsed: 126,
    duration: 126,
    example: true,
  },
  {
    id: "example-followup",
    config: { ...common, name: "Write & verify follow-up" },
    created: "2026-11-17T17:00:00Z",
    status: "completed",
    elapsed: 154,
    duration: 154,
    example: true,
  },
  {
    id: "example-integrity",
    config: { ...common, name: "Integrity failure" },
    created: "2026-11-17T15:00:00Z",
    status: "failed",
    elapsed: 126,
    duration: 126,
    fixture: "corruption",
    example: true,
  },
  {
    id: "example-client",
    config: { ...common, name: "Client stopped reporting" },
    created: "2026-11-17T14:00:00Z",
    status: "stopped",
    elapsed: 42,
    duration: 126,
    fixture: "missing-client",
    example: true,
  },
  {
    id: "example-incomplete",
    config: { ...common, name: "Results incomplete" },
    created: "2026-11-17T13:00:00Z",
    status: "completed",
    elapsed: 126,
    duration: 126,
    fixture: "incomplete-results",
    example: true,
  },
  {
    id: "example-read",
    config: {
      ...common,
      name: "Read throughput",
      workload: "read",
      cleanup: false,
      size: 4,
    },
    created: "2026-11-17T12:00:00Z",
    status: "completed",
    elapsed: 94,
    duration: 94,
    example: true,
  },
];
const storageKey = "spt-guided-preview-runs-v1";
export function loadRuns(): Run[] {
  try {
    const raw: unknown = JSON.parse(localStorage.getItem(storageKey) || "null");
    if (!Array.isArray(raw) || raw.length > 100)
      return structuredClone(seedRuns);
    const valid = raw.filter(
      (r): r is Run =>
        !!r &&
        typeof r === "object" &&
        typeof r.id === "string" &&
        typeof r.created === "string" &&
        Number.isFinite(Date.parse(r.created)) &&
        ["running", "completed", "failed", "stopped"].includes(r.status) &&
        Number.isFinite(r.duration) &&
        r.duration > 0 &&
        Number.isFinite(r.elapsed) &&
        r.elapsed >= 0 &&
        r.elapsed <= r.duration &&
        r.config &&
        typeof r.config.name === "string" &&
        typeof r.config.endpoint === "string" &&
        typeof r.config.hosts === "string" &&
        typeof r.config.bucket === "string" &&
        typeof r.config.cleanup === "boolean" &&
        Object.keys(validate(r.config)).length === 0,
    );
    return valid.map((r) =>
      r.status === "running"
        ? { ...r, status: "stopped" as const, stopReason: "reload" as const }
        : r,
    );
  } catch {
    return structuredClone(seedRuns);
  }
}
export function saveRuns(runs: Run[]) {
  try {
    localStorage.setItem(storageKey, JSON.stringify(runs.slice(0, 100)));
    return true;
  } catch {
    return false;
  }
}
export function download(name: string, value: string, mime = "text/plain") {
  const url = URL.createObjectURL(new Blob([value], { type: mime }));
  const link = document.createElement("a");
  link.href = url;
  link.download = name;
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
export const safeName = (run: Run) =>
  run.config.name.replace(/[^a-zA-Z0-9_-]/g, "-").slice(0, 70) || "run";
export function exportSamples(run: Run, phase?: Phase, rows?: Point[]) {
  const groups = phase
    ? [{ phase, rows: rows ?? samples(run, phase) }]
    : phasePlan(run)
        .filter((p) => p.kind === "operations")
        .map((phase) => ({ phase, rows: samples(run, phase) }));
  const csv = [
    "simulated,phase,phase_elapsed_seconds,operations_per_second,bandwidth_mib_s,p50_ms,p99_ms,successful_operations,failed_operations,corrupt_operations",
    ...groups.flatMap(({ phase, rows }) =>
      rows.map((r) =>
        [
          true,
          phase.name,
          r.t,
          r.iops ?? "",
          r.bandwidth ?? "",
          r.p50 ?? "",
          r.p99 ?? "",
          r.success,
          r.failed,
          r.corrupt,
        ].join(","),
      ),
    ),
  ].join("\n");
  download(
    `${safeName(run)}${phase ? "-window" : ""}-simulated.csv`,
    csv,
    "text/csv",
  );
}
export const sameSettings = (a: Run, b: Run) =>
  a.config.workload === b.config.workload &&
  a.config.count === b.config.count &&
  a.config.size === b.config.size &&
  a.config.threads === b.config.threads &&
  clients(a.config).length === clients(b.config).length &&
  a.config.endpoint === b.config.endpoint &&
  a.config.bucket === b.config.bucket;
