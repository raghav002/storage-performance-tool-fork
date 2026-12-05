import { lazy, Suspense, useEffect, useMemo, useState } from "react";
import { NativeSelect, NumberInput, Slider, Table } from "@mantine/core";
import {
  Activity,
  AlertTriangle,
  ArrowLeft,
  ArrowRight,
  Check,
  ChevronDown,
  ChevronRight,
  BookOpen,
  Clock3,
  Download,
  FileJson,
  FileSpreadsheet,
  Folder,
  Info,
  Layers,
  ListChecks,
  RotateCcw,
  Server,
  Settings2,
  ShieldCheck,
  Square,
  Terminal,
} from "lucide-react";
import { Button, Drawer } from "./ui";
import Status from "./Status";
import { chartColors } from "../design";
import {
  clients,
  download,
  exportSamples,
  number,
  phaseIndex,
  phasePlan,
  phaseState,
  phaseSummary,
  safeName,
  samples,
  sizeLabel,
  snapshot,
  stamp,
  time,
  verification,
  workloadName,
  type Phase,
  type Point,
  type Run,
} from "../lib/demo";
const Chart = lazy(() => import("./Chart"));
type Tab = "overview" | "clients" | "logs" | "files" | "configuration";
const tabs: { id: Tab; label: string; icon: typeof Activity }[] = [
  { id: "overview", label: "Overview", icon: Activity },
  { id: "clients", label: "Clients", icon: Server },
  { id: "logs", label: "Logs", icon: Terminal },
  { id: "files", label: "Files", icon: Folder },
  { id: "configuration", label: "Configuration", icon: Settings2 },
];
const value = (v: number | null | undefined, digits = 1) =>
  v === null || v === undefined ? "—" : number(v, digits);
type Limits = {
  iops: number | null;
  bandwidth: number | null;
  p50: number | null;
};
function limitKey(run: Run) {
  return `spt-guided-limits:${JSON.stringify([run.config.endpoint, run.config.bucket, run.config.size, run.config.threads])}`;
}
function readLimits(run: Run): Limits {
  try {
    const raw = JSON.parse(localStorage.getItem(limitKey(run)) || "null");
    if (
      raw &&
      ["iops", "bandwidth", "p50"].every(
        (k) => raw[k] === null || (Number.isFinite(raw[k]) && raw[k] >= 0),
      )
    )
      return raw;
  } catch {
    /* Browser storage is optional. */
  }
  return { iops: null, bandwidth: null, p50: null };
}
function PerformanceLimits({ run, row }: { run: Run; row: Point }) {
  const [limits, setLimits] = useState(() => readLimits(run)),
    [draft, setDraft] = useState(limits),
    [editing, setEditing] = useState(false),
    [message, setMessage] = useState("");
  const metrics = [
    {
      key: "iops" as const,
      name: "Throughput",
      unit: "ops/s",
      label: "Minimum throughput (ops/s)",
      lower: true,
    },
    {
      key: "bandwidth" as const,
      name: "Bandwidth",
      unit: "MiB/s",
      label: "Minimum bandwidth (MiB/s)",
      lower: true,
    },
    {
      key: "p50" as const,
      name: "P50 latency",
      unit: "ms",
      label: "Maximum P50 latency (ms)",
      lower: false,
    },
  ];
  return (
    <section className="summary-panel">
      <div className="section-heading">
        <h3>Performance targets</h3>
        <button
          className="text-button"
          onClick={() => {
            setDraft(limits);
            setEditing((v) => !v);
            setMessage("");
          }}
        >
          {editing ? "Close" : "Set targets"}
        </button>
      </div>
      <p className="field-help mt-2">
        Optional personal thresholds for this configuration.
      </p>
      {editing ? (
        <div className="form-stack mt-4">
          {metrics.map((m) => (
            <NumberInput
              key={m.key}
              label={m.label}
              placeholder="No target"
              value={draft[m.key] ?? ""}
              min={0}
              onChange={(v) =>
                setDraft((d) => ({
                  ...d,
                  [m.key]: v === "" ? null : Number(v),
                }))
              }
            />
          ))}
          <div className="flex gap-2">
            <Button
              size="sm"
              onClick={() => {
                if (
                  Object.values(draft).some(
                    (v) => v !== null && (!Number.isFinite(v) || v < 0),
                  )
                ) {
                  setMessage(
                    "Use a non-negative value, or leave the field blank.",
                  );
                  return;
                }
                setLimits(draft);
                try {
                  localStorage.setItem(limitKey(run), JSON.stringify(draft));
                  setMessage("Targets saved in this browser.");
                } catch {
                  setMessage(
                    "Targets applied for this visit. Browser storage is unavailable.",
                  );
                }
                setEditing(false);
              }}
            >
              Save targets
            </Button>
            <Button
              size="sm"
              variant="ghost"
              onClick={() => {
                const empty = { iops: null, bandwidth: null, p50: null };
                setDraft(empty);
                setLimits(empty);
                try {
                  localStorage.removeItem(limitKey(run));
                } catch {}
                setEditing(false);
              }}
            >
              Clear
            </Button>
          </div>
        </div>
      ) : (
        <dl className="target-values">
          {metrics.map((m) => {
            const actual = row[m.key],
              target = limits[m.key],
              status =
                target === null
                  ? "No target"
                  : actual === null
                    ? "Not measured"
                    : (m.lower ? actual >= target : actual <= target)
                      ? "Within target"
                      : "Outside target";
            return (
              <div key={m.key}>
                <dt>{m.name}</dt>
                <dd
                  className={status === "Outside target" ? "warning-text" : ""}
                >
                  {status}
                  {target !== null && (
                    <small>
                      {m.lower ? "≥" : "≤"} {value(target)} {m.unit}
                    </small>
                  )}
                </dd>
              </div>
            );
          })}
        </dl>
      )}
      {message && (
        <p className="field-help mt-3" role="status">
          {message}
        </p>
      )}
    </section>
  );
}
function Summary({
  run,
  phase,
  row,
  final,
  onDetails,
}: {
  run: Run;
  phase: Phase;
  row: Point;
  final: boolean;
  onDetails: () => void;
}) {
  const verified = verification(run);
  return (
    <>
      <section className="summary-panel">
        <div className="section-heading">
          <h3>{phase.name} results</h3>
          <span className="tag">
            {final ? "Final summary" : "Latest sample"}
          </span>
        </div>
        <dl className="phase-numbers">
          <div>
            <dt>{final ? "Average throughput" : "Throughput"}</dt>
            <dd>
              {value(row.iops)}
              <small>operations / second</small>
            </dd>
          </div>
          <div>
            <dt>Bandwidth</dt>
            <dd>
              {value(row.bandwidth)}
              <small>MiB / second</small>
            </dd>
          </div>
          <div>
            <dt>P50 latency</dt>
            <dd>
              {value(row.p50, 2)}
              <small>milliseconds · half of requests</small>
            </dd>
          </div>
          <div>
            <dt>P99 latency</dt>
            <dd>
              {value(row.p99, 2)}
              <small>milliseconds · 99% of requests</small>
            </dd>
          </div>
        </dl>
        {phase.kind === "operations" && (
          <div className="counter-row">
            <span>
              Successful<strong>{number(row.success)}</strong>
            </span>
            <span>
              Failed
              <strong className={row.failed > 0 ? "error-text" : ""}>
                {number(row.failed)}
              </strong>
            </span>
          </div>
        )}
        <p className="field-help mt-3">
          {phase.kind === "operations"
            ? "Counters belong to this phase. Lower latency means faster responses."
            : "This phase has no operation-rate measurements."}
        </p>
      </section>
      {verified && (
        <section className="summary-panel">
          <div className="section-heading">
            <h3>
              <ShieldCheck size={16} />
              Integrity check
            </h3>
            <span className={verified.corrupt ? "error-text" : "muted"}>
              {verified.corrupt
                ? "Failed"
                : verified.complete
                  ? "Passed"
                  : "Pending"}
            </span>
          </div>
          <p className="field-help mt-2">
            Readback checks whether stored contents match what was written.
          </p>
          <dl className="verification-counts">
            <div>
              <dt>Verified</dt>
              <dd>{number(verified.verified)}</dd>
            </div>
            <div>
              <dt>Corrupt</dt>
              <dd className={verified.corrupt ? "error-text" : ""}>
                {verified.corrupt}
              </dd>
            </div>
            <div>
              <dt>Remaining</dt>
              <dd>{number(verified.remaining)}</dd>
            </div>
          </dl>
        </section>
      )}
      <PerformanceLimits run={run} row={row} />
      <button className="detail-link" onClick={onDetails}>
        <Layers size={16} />
        All phase results & measured details
        <ChevronRight size={16} />
      </button>
    </>
  );
}
export default function RunView({
  run,
  onBack,
  onRerun,
  onStop,
  disabled,
  onHelp,
}: {
  run: Run;
  onBack: () => void;
  onRerun: () => void;
  onStop: () => void;
  disabled: boolean;
  onHelp: () => void;
}) {
  const plan = phasePlan(run),
    current = phaseIndex(run);
  const [tab, setTab] = useState<Tab>("overview"),
    [selected, setSelected] = useState(
      run.status === "running"
        ? current
        : plan.findIndex((p) => p.kind === "operations"),
    );
  const [following, setFollowing] = useState(run.status === "running"),
    [details, setDetails] = useState(false),
    [client, setClient] = useState<number | null>(null);
  const [inspected, setInspected] = useState<number | null>(null),
    [window, setWindow] = useState("all"),
    [zoomKey, setZoomKey] = useState(0),
    [range, setRange] = useState<[number, number] | null>(null);
  const [logLevel, setLogLevel] = useState("all");
  useEffect(() => {
    if (following) {
      setSelected(current);
      setInspected(null);
      setWindow("all");
      setRange(null);
    }
  }, [current, following]);
  const phase = plan[selected] ?? plan[0];
  const rows = useMemo(() => samples(run, phase), [run, selected]);
  const shown = useMemo(
    () =>
      window === "all"
        ? rows
        : rows.filter((r) => r.t >= (rows.at(-1)?.t ?? 0) - Number(window)),
    [rows, window],
  );
  const visible = range
    ? shown.filter((r) => r.t >= range[0] && r.t <= range[1])
    : shown;
  const inspectedRow =
    inspected === null
      ? null
      : shown.reduce<Point | null>(
          (best, r) =>
            best === null ||
            Math.abs(r.t - inspected) < Math.abs(best.t - inspected)
              ? r
              : best,
          null,
        );
  const final = run.elapsed >= phase.end && inspected === null;
  const row =
    inspectedRow ??
    (final ? phaseSummary(run, phase) : (rows.at(-1) ?? snapshot(run, phase)));
  const progress =
    phase.kind === "operations" && run.elapsed >= phase.start
      ? Math.min(
          100,
          Math.floor(
            ((snapshot(run, phase).success + snapshot(run, phase).failed) /
              run.config.count) *
              100,
          ),
        )
      : null;
  const names = clients(run.config),
    verify = verification(run);
  const missing = run.fixture === "missing-client";
  const incomplete = run.fixture === "incomplete-results";
  function choosePhase(index: number) {
    setSelected(index);
    setFollowing(false);
    setWindow("all");
    setInspected(null);
    setRange(null);
    setZoomKey((v) => v + 1);
  }
  const chartRows = shown;
  const times = useMemo(() => chartRows.map((r) => r.t), [chartRows]);
  const syncKey = `${run.id}-${selected}-${window}-${zoomKey}`;
  const logRows = [
    ...plan
      .filter((p) => run.elapsed >= p.start)
      .map((p) => ({
        level: "INFO",
        phase: p.name,
        message: `${p.name}: ${phaseState(run, p).toLowerCase()}.`,
        time: time(p.start),
      })),
    ...(missing
      ? [
          {
            level: "WARN",
            phase: phase.name,
            message:
              "client-02 stopped reporting. Its measurements are unavailable; fleet evidence is partial.",
            time: time(run.elapsed),
          },
        ]
      : []),
    ...(verify?.corrupt
      ? [
          {
            level: "ERROR",
            phase: "Verify",
            message:
              "1 object failed the integrity check. Its contents do not match the expected data.",
            time: time(run.elapsed),
          },
        ]
      : []),
    ...(incomplete
      ? [
          {
            level: "WARN",
            phase: "Collect results",
            message:
              "Some result files are missing. Completed does not mean all evidence was collected.",
            time: time(run.elapsed),
          },
        ]
      : []),
    ...(run.status === "stopped"
      ? [
          {
            level: "WARN",
            phase: phase.name,
            message:
              run.stopReason === "reload"
                ? "Run ended when the page was reloaded."
                : run.stopReason === "time-limit"
                  ? "Safety time limit reached."
                  : "Run stopped. Partial results retained.",
            time: time(run.elapsed),
          },
        ]
      : []),
  ].filter((r) => logLevel === "all" || r.level === logLevel);
  const tabKey = (
    event: React.KeyboardEvent<HTMLButtonElement>,
    index: number,
  ) => {
    if (!["ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key)) return;
    event.preventDefault();
    const next =
      event.key === "Home"
        ? 0
        : event.key === "End"
          ? tabs.length - 1
          : (index + (event.key === "ArrowRight" ? 1 : -1) + tabs.length) %
            tabs.length;
    setTab(tabs[next].id);
    document.getElementById(`tab-${tabs[next].id}`)?.focus();
  };
  return (
    <main className="workspace run-workspace">
      <button className="text-button back-link" onClick={onBack}>
        <ArrowLeft size={15} />
        All runs
      </button>
      <div className="page-heading run-heading">
        <div>
          <div className="run-title">
            <h1>{run.config.name}</h1>
            <Status status={run.status} />
          </div>
          <div className="run-context">
            <span>{workloadName(run.config.workload)}</span>
            <span>
              <Server size={14} />
              {names.length} clients
            </span>
            <span>
              {number(run.config.count)} objects × {sizeLabel(run.config.size)}
            </span>
            <span>
              <Clock3 size={14} />
              {time(run.elapsed)} elapsed
            </span>
          </div>
        </div>
        <div className="run-actions">
          <Button variant="secondary" onClick={() => exportSamples(run)}>
            <Download size={15} />
            Export CSV
          </Button>
          {run.status === "running" ? (
            <Button variant="destructive" onClick={onStop}>
              <Square size={14} />
              Stop run
            </Button>
          ) : (
            <Button disabled={disabled} onClick={onRerun}>
              <RotateCcw size={15} />
              Edit & rerun
            </Button>
          )}
        </div>
      </div>
      {(missing || incomplete || verify?.corrupt || run.stopReason) && (
        <div
          className={`message ${verify?.corrupt ? "danger" : "warning"} run-message`}
          role="status"
        >
          <AlertTriangle size={19} />
          <div>
            <strong>
              {verify?.corrupt
                ? "1 corrupt object found"
                : missing
                  ? "One client stopped reporting"
                  : incomplete
                    ? "Run completed, but results are incomplete"
                    : run.stopReason === "reload"
                      ? "Run stopped on page reload"
                      : run.stopReason === "time-limit"
                        ? "Safety time limit reached"
                        : "Run stopped early"}
            </strong>
            <p>
              {verify?.corrupt
                ? "Write completed, but readback found a mismatch. Review the Verify phase and logs."
                : missing
                  ? "Missing measurements appear as unavailable, not zero. Remaining samples are retained."
                  : incomplete
                    ? "Some result artifacts are missing. Treat the recorded numbers as incomplete evidence."
                    : "Completed samples are retained. Remaining phases did not finish."}
            </p>
          </div>
        </div>
      )}
      <section className="phase-navigation" aria-label="Benchmark phases">
        {plan.map((p, i) => {
          const state = phaseState(run, p),
            isFailed = p.name === "Verify" && !!verify?.corrupt;
          return (
            <button
              key={p.name}
              className={`phase-step ${selected === i ? "selected" : ""} ${state === "Complete" ? "complete" : ""} ${isFailed ? "failed" : ""}`}
              aria-pressed={selected === i}
              onClick={() => choosePhase(i)}
            >
              <span className="phase-number">
                {state === "Complete" ? <Check size={15} /> : i + 1}
              </span>
              <span>
                <strong>{p.name}</strong>
                <small>{isFailed ? "Integrity failed" : state}</small>
              </span>
              {state === "In progress" && <span className="live-dot" />}
            </button>
          );
        })}
      </section>
      <div className="run-tabs">
        <div role="tablist" aria-label="Run views">
          {tabs.map((t, i) => (
            <button
              role="tab"
              key={t.id}
              id={`tab-${t.id}`}
              aria-selected={tab === t.id}
              aria-controls={`panel-${t.id}`}
              tabIndex={tab === t.id ? 0 : -1}
              onClick={() => setTab(t.id)}
              onKeyDown={(e) => tabKey(e, i)}
            >
              <t.icon size={16} />
              {t.label}
              {t.id === "clients" && <span>{names.length}</span>}
            </button>
          ))}
        </div>
        <button className="text-button help-link" onClick={onHelp}>
          <BookOpen size={15} />
          What do these numbers mean?
        </button>
      </div>
      <div id={`panel-${tab}`} role="tabpanel" aria-labelledby={`tab-${tab}`}>
        {tab === "overview" ? (
          <div className="run-layout">
            <section
              className="performance-area"
              aria-label="Performance charts"
            >
              <div className="chart-toolbar">
                <div>
                  <h2>{phase.name} performance</h2>
                  <p className="field-help">
                    {phase.kind !== "operations"
                      ? "Setup and collection are separate from measured operations."
                      : final
                        ? "Recorded samples over this phase. Summary values shown on the right."
                        : progress !== null
                          ? `${progress}% of phase objects processed · interval samples`
                          : "Waiting for this phase to start."}
                  </p>
                </div>
                <div className="chart-toolbar-actions">
                  {run.status === "running" && (
                    <Button
                      size="sm"
                      variant={following ? "secondary" : "ghost"}
                      onClick={() => {
                        if (!following) choosePhase(current);
                        setFollowing(!following);
                      }}
                      aria-pressed={following}
                    >
                      Follow current phase
                    </Button>
                  )}
                  <NativeSelect
                    aria-label="Chart time window"
                    data={[
                      { value: "all", label: "Full phase" },
                      { value: "15", label: "Last 15 seconds" },
                      { value: "30", label: "Last 30 seconds" },
                    ]}
                    value={window}
                    onChange={(e) => {
                      setWindow(e.target.value);
                      setRange(null);
                      setZoomKey((v) => v + 1);
                    }}
                  />
                </div>
              </div>
              <div className="chart-panel">
                <Suspense
                  fallback={
                    <div className="empty-state" role="status">
                      Loading charts…
                    </div>
                  }
                >
                  <Chart
                    key={`iops-${syncKey}`}
                    title="Throughput"
                    unit="ops/s"
                    times={times}
                    lines={[
                      {
                        label: "Cluster",
                        color: chartColors.clients[0],
                        values: chartRows.map((r) => r.iops),
                      },
                    ]}
                    syncKey={syncKey}
                    onInspect={setInspected}
                    inspectedTime={inspectedRow?.t ?? null}
                    onWindowChange={(r) => setRange(r)}
                  />
                  <Chart
                    key={`bandwidth-${syncKey}`}
                    title="Bandwidth"
                    unit="MiB/s"
                    times={times}
                    lines={[
                      {
                        label: "Cluster",
                        color: chartColors.clients[0],
                        values: chartRows.map((r) => r.bandwidth),
                      },
                    ]}
                    syncKey={syncKey}
                    onInspect={setInspected}
                    inspectedTime={inspectedRow?.t ?? null}
                  />
                  <Chart
                    key={`latency-${syncKey}`}
                    title="Latency"
                    unit="ms · lower is faster"
                    times={times}
                    lines={[
                      {
                        label: "P50 · typical",
                        color: chartColors.percentiles.p50,
                        values: chartRows.map((r) => r.p50),
                      },
                      {
                        label: "P99 · slow tail",
                        color: chartColors.percentiles.p99,
                        values: chartRows.map((r) => r.p99),
                      },
                    ]}
                    syncKey={syncKey}
                    onInspect={setInspected}
                    inspectedTime={inspectedRow?.t ?? null}
                  />
                </Suspense>
                <div className="chart-inspector">
                  <label htmlFor="sample-slider">Inspect sample</label>
                  <Slider
                    id="sample-slider"
                    aria-label="Inspect recorded sample"
                    min={0}
                    max={Math.max(1, shown.length - 1)}
                    step={1}
                    value={Math.max(
                      0,
                      inspectedRow
                        ? shown.findIndex((r) => r.t === inspectedRow.t)
                        : shown.length - 1,
                    )}
                    disabled={!shown.length}
                    onChange={(i) => setInspected(shown[i]?.t ?? null)}
                    label={(i) => time(shown[i]?.t ?? 0)}
                  />
                  <span>{inspectedRow ? time(inspectedRow.t) : "Latest"}</span>
                  <button
                    className="text-button"
                    onClick={() => setInspected(null)}
                  >
                    Latest
                  </button>
                </div>
              </div>
              <div className="chart-footer">
                <span>
                  {visible.length
                    ? `${time(visible[0].t)}–${time(visible.at(-1)!.t)} · ${visible.length} samples`
                    : "No interval samples yet"}{" "}
                  <small>· from phase start</small>
                </span>
                <div>
                  <button
                    className="text-button"
                    onClick={() => {
                      setRange(null);
                      setZoomKey((v) => v + 1);
                      setInspected(null);
                    }}
                  >
                    Reset zoom
                  </button>
                  <button
                    className="text-button"
                    disabled={!visible.length}
                    onClick={() => exportSamples(run, phase, visible)}
                  >
                    <Download size={14} />
                    Export window
                  </button>
                </div>
              </div>
              <p className="field-help">
                Drag a plot to zoom all three charts. Use the sample slider to
                inspect values by keyboard. Missing values remain gaps.
              </p>
              <div className="client-summary">
                <Server size={18} />
                <span>
                  <strong>
                    {missing
                      ? `${Math.max(0, names.length - 1)} of ${names.length} clients reporting`
                      : `${names.length} client machines`}
                  </strong>
                  <small>
                    {missing
                      ? "Fleet evidence is partial. Inspect the unavailable client."
                      : "Inspect each client to check whether the load is balanced."}
                  </small>
                </span>
                <button
                  className="text-button"
                  onClick={() => setTab("clients")}
                >
                  View clients <ArrowRight size={15} />
                </button>
              </div>
            </section>
            <aside className="run-summary" aria-label="Selected phase summary">
              <Summary
                run={run}
                phase={phase}
                row={row}
                final={final}
                onDetails={() => setDetails(true)}
              />
            </aside>
          </div>
        ) : tab === "clients" ? (
          <section className="panel">
            <div className="panel-heading">
              <div>
                <h2>Client breakdown</h2>
                <p className="muted mt-1">
                  {phase.name} phase ·{" "}
                  {final ? "final phase summary" : "latest available sample"}
                </p>
              </div>
              <span className="tag">{names.length} clients</span>
            </div>
            <div className="table-scroll">
              <Table aria-label="Client measurements">
                <Table.Thead>
                  <Table.Tr>
                    {[
                      "Client",
                      "State",
                      "Successful",
                      "Throughput",
                      "Bandwidth",
                      "P50",
                      "P99",
                      "Failed",
                      "",
                    ].map((h, i) => (
                      <Table.Th key={i}>{h}</Table.Th>
                    ))}
                  </Table.Tr>
                </Table.Thead>
                <Table.Tbody>
                  {names.map((name, i) => {
                    const unavailable = missing && i === 1;
                    const success =
                      Math.floor(row.success / names.length) +
                      (i < row.success % names.length ? 1 : 0);
                    return (
                      <Table.Tr key={name}>
                        <Table.Td>
                          <strong>{name}</strong>
                        </Table.Td>
                        <Table.Td>
                          <span
                            className={unavailable ? "warning-text" : "muted"}
                          >
                            {unavailable
                              ? "Unavailable"
                              : run.status === "running"
                                ? "Reporting"
                                : "Recorded"}
                          </span>
                        </Table.Td>
                        <Table.Td>
                          {unavailable ? "—" : number(success)}
                        </Table.Td>
                        <Table.Td>
                          {unavailable
                            ? "—"
                            : `${value(row.iops === null ? null : row.iops / names.length)} ops/s`}
                        </Table.Td>
                        <Table.Td>
                          {unavailable
                            ? "—"
                            : `${value(row.bandwidth === null ? null : row.bandwidth / names.length)} MiB/s`}
                        </Table.Td>
                        <Table.Td>
                          {unavailable
                            ? "—"
                            : `${value(row.p50 === null ? null : row.p50 * (0.96 + i * 0.03), 2)} ms`}
                        </Table.Td>
                        <Table.Td>
                          {unavailable
                            ? "—"
                            : `${value(row.p99 === null ? null : row.p99 * (0.95 + i * 0.03), 2)} ms`}
                        </Table.Td>
                        <Table.Td>
                          {unavailable ? "—" : i === 0 ? row.failed : 0}
                        </Table.Td>
                        <Table.Td>
                          <Button
                            variant="ghost"
                            size="sm"
                            onClick={() => setClient(i)}
                            aria-label={`Inspect ${name}`}
                          >
                            Inspect <ChevronRight size={14} />
                          </Button>
                        </Table.Td>
                      </Table.Tr>
                    );
                  })}
                  <Table.Tr className="cluster-row">
                    <Table.Td>
                      <strong>Cluster total</strong>
                    </Table.Td>
                    <Table.Td>{missing ? "Partial" : "Aggregate"}</Table.Td>
                    <Table.Td>{number(row.success)}</Table.Td>
                    <Table.Td>{value(row.iops)} ops/s</Table.Td>
                    <Table.Td>{value(row.bandwidth)} MiB/s</Table.Td>
                    <Table.Td>{value(row.p50, 2)} ms</Table.Td>
                    <Table.Td>{value(row.p99, 2)} ms</Table.Td>
                    <Table.Td>{row.failed}</Table.Td>
                    <Table.Td />
                  </Table.Tr>
                </Table.Tbody>
              </Table>
            </div>
            <p className="panel-footnote">
              Cluster totals already include their contributors. Do not add them
              to client rows. Cluster latency percentiles are not averages of
              client percentiles.
            </p>
          </section>
        ) : tab === "logs" ? (
          <section className="panel">
            <div className="panel-heading">
              <div>
                <h2>Run logs</h2>
                <p className="muted mt-1">
                  Phase events, warnings, and errors.
                </p>
              </div>
              <NativeSelect
                aria-label="Filter log level"
                data={[
                  { value: "all", label: "All levels" },
                  { value: "WARN", label: "Warnings" },
                  { value: "ERROR", label: "Errors" },
                ]}
                value={logLevel}
                onChange={(e) => setLogLevel(e.target.value)}
              />
            </div>
            <div className="log-list">
              {logRows.length ? (
                logRows.map((log, i) => (
                  <div
                    key={i}
                    className={`log-line ${log.level.toLowerCase()}`}
                  >
                    <time>{log.time}</time>
                    <span>{log.level}</span>
                    <p>{log.message}</p>
                  </div>
                ))
              ) : (
                <div className="empty-state">
                  <Check size={22} />
                  <h3>No {logLevel.toLowerCase()} events</h3>
                  <p>Try another log level to see the phase events.</p>
                </div>
              )}
            </div>
          </section>
        ) : tab === "files" ? (
          <section className="panel">
            <div className="panel-heading">
              <div>
                <h2>Run files</h2>
              </div>
            </div>
            <div className="file-row">
              <FileSpreadsheet />
              <div>
                <strong>Measurements CSV</strong>
                <p>All available interval samples across measured phases.</p>
              </div>
              <Button variant="secondary" onClick={() => exportSamples(run)}>
                <Download size={15} />
                Download
              </Button>
            </div>
            <div className="file-row">
              <FileJson />
              <div>
                <strong>Run configuration</strong>
                <p>Settings and outcome metadata.</p>
              </div>
              <Button
                variant="secondary"
                onClick={() =>
                  download(
                    `${safeName(run)}-configuration-simulated.json`,
                    JSON.stringify({ simulated: true, ...run }, null, 2),
                    "application/json",
                  )
                }
              >
                <Download size={15} />
                Download
              </Button>
            </div>
            {incomplete && (
              <div className="message warning mx-5 mb-5">
                <AlertTriangle size={18} />
                <p>
                  An engine artifact is missing. Available measurements can
                  still be exported.
                </p>
              </div>
            )}
          </section>
        ) : (
          <section className="panel">
            <div className="panel-heading">
              <div>
                <h2>Configuration & run record</h2>
                <p className="muted mt-1">The settings used for this run.</p>
              </div>
            </div>
            <div className="configuration-grid">
              <dl className="review-grid">
                <dt>Workload</dt>
                <dd>{workloadName(run.config.workload)}</dd>
                <dt>Endpoint</dt>
                <dd>{run.config.endpoint}</dd>
                <dt>Bucket</dt>
                <dd>{run.config.bucket}</dd>
                <dt>Clients</dt>
                <dd>{run.config.hosts}</dd>
                <dt>Test data</dt>
                <dd>
                  {number(run.config.count)} × {sizeLabel(run.config.size)}
                </dd>
                <dt>Concurrency</dt>
                <dd>{run.config.threads} requests per client</dd>
                <dt>Safety limit</dt>
                <dd>{run.config.maxRuntimeSeconds} seconds</dd>
                <dt>Cleanup</dt>
                <dd>{run.config.cleanup ? "Included" : "Not included"}</dd>
              </dl>
              <dl className="review-grid">
                <dt>Run ID</dt>
                <dd>{run.id}</dd>
                <dt>Started</dt>
                <dd>{stamp(run.created)}</dd>
                <dt>Elapsed</dt>
                <dd>{time(run.elapsed)}</dd>
                <dt>Finished</dt>
                <dd>
                  {run.status === "running"
                    ? "In progress"
                    : stamp(
                        new Date(
                          Date.parse(run.created) + run.elapsed * 1000,
                        ).toISOString(),
                      )}
                </dd>
                <dt>Outcome</dt>
                <dd>
                  <Status status={run.status} />
                </dd>
                <dt>Evidence</dt>
                <dd>
                  {incomplete
                    ? "Incomplete"
                    : missing
                      ? "Partial client data"
                      : "Available"}
                </dd>
              </dl>
            </div>
          </section>
        )}
      </div>
      <Drawer
        open={details}
        onClose={() => setDetails(false)}
        title="Phase results & measured details"
        size={680}
      >
        <p className="muted mb-5">
          Each phase has independent counters. Final averages stay separate from
          interval samples.
        </p>
        <div className="table-scroll">
          <Table aria-label="Phase summaries">
            <Table.Thead>
              <Table.Tr>
                {["Phase", "State", "Successful", "Failed", "Avg ops/s"].map(
                  (h) => (
                    <Table.Th key={h}>{h}</Table.Th>
                  ),
                )}
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {plan
                .filter((p) => p.kind === "operations")
                .map((p) => {
                  const summary = phaseSummary(run, p);
                  return (
                    <Table.Tr key={p.name}>
                      <Table.Td>{p.name}</Table.Td>
                      <Table.Td>{phaseState(run, p)}</Table.Td>
                      <Table.Td>{number(summary.success)}</Table.Td>
                      <Table.Td>{summary.failed}</Table.Td>
                      <Table.Td>{value(summary.iops)}</Table.Td>
                    </Table.Tr>
                  );
                })}
            </Table.Tbody>
          </Table>
        </div>
        <h3 className="mt-6 mb-3">
          Selected {phase.name.toLowerCase()} measurement
        </h3>
        <dl className="review-grid">
          <dt>View</dt>
          <dd>
            {inspectedRow
              ? "Inspected interval sample"
              : final
                ? "Final phase summary"
                : "Latest interval sample"}
          </dd>
          <dt>Time</dt>
          <dd>{time(row.t)} from phase start</dd>
          <dt>P50 / P99</dt>
          <dd>
            {value(row.p50, 2)} / {value(row.p99, 2)} ms
          </dd>
          <dt>Data source</dt>
          <dd>Interval measurements</dd>
        </dl>
        <details className="source-details">
          <summary>Source values (JSON)</summary>
          <pre>
            {JSON.stringify(
              { simulated: true, run_id: run.id, phase: phase.name, ...row },
              null,
              2,
            )}
          </pre>
        </details>
      </Drawer>
      <Drawer
        open={client !== null}
        onClose={() => setClient(null)}
        title={client === null ? "Client details" : names[client]}
      >
        <p className="muted mb-5">{phase.name} phase · client measurements.</p>
        {missing && client === 1 ? (
          <div className="message warning">
            <AlertTriangle size={18} />
            <p>
              This client stopped reporting. Its current rates and latency are
              unavailable, not zero. Check the client and its API.
            </p>
          </div>
        ) : (
          <dl className="review-grid">
            <dt>State</dt>
            <dd>{run.status === "running" ? "Reporting" : "Recorded"}</dd>
            <dt>Requests in flight</dt>
            <dd>{run.status === "running" ? run.config.threads : 0}</dd>
            <dt>Configured limit</dt>
            <dd>{run.config.threads} concurrent requests</dd>
            <dt>Throughput</dt>
            <dd>
              {value(row.iops === null ? null : row.iops / names.length)} ops/s
            </dd>
            <dt>Bandwidth</dt>
            <dd>
              {value(
                row.bandwidth === null ? null : row.bandwidth / names.length,
              )}{" "}
              MiB/s
            </dd>
            <dt>Last sample</dt>
            <dd>{time(row.t)} from phase start</dd>
          </dl>
        )}
      </Drawer>
    </main>
  );
}
