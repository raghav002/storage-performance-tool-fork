import { lazy, Suspense, useMemo, useState } from "react";
import { NativeSelect, NumberInput, Table } from "@mantine/core";
import {
  ArrowLeft,
  ArrowLeftRight,
  Download,
  Info,
  TrendingDown,
} from "lucide-react";
import { Button } from "./ui";
import { chartColors } from "../design";
import {
  download,
  number,
  phasePlan,
  phaseSummary,
  sameSettings,
  samples,
  snapshot,
  type Point,
  type Run,
} from "../lib/demo";
const Chart = lazy(() => import("./Chart"));
const metrics = [
  { key: "iops" as const, label: "Throughput", unit: "ops/s", higher: true },
  {
    key: "bandwidth" as const,
    label: "Bandwidth",
    unit: "MiB/s",
    higher: true,
  },
  { key: "p50" as const, label: "P50 latency", unit: "ms", higher: false },
  { key: "p99" as const, label: "P99 latency", unit: "ms", higher: false },
];
type Metric = (typeof metrics)[number]["key"];
export default function Compare({
  runs,
  onBack,
  onOpen,
}: {
  runs: Run[];
  onBack: () => void;
  onOpen: (id: string) => void;
}) {
  const [baseline, setBaseline] = useState(runs[0]?.id ?? "");
  const [selectedPhase, setSelectedPhase] = useState("Write"),
    [metric, setMetric] = useState<Metric>("iops"),
    [threshold, setThreshold] = useState<number>(10);
  const base = runs.find((r) => r.id === baseline) ?? runs[0];
  const phases = base
    ? phasePlan(base).filter(
        (p) => p.kind === "operations" && p.name !== "Cleanup",
      )
    : [];
  const phaseName = phases.some((p) => p.name === selectedPhase)
    ? selectedPhase
    : phases[0]?.name;
  const definition = metrics.find((m) => m.key === metric)!;
  const times = useMemo(() => {
    const all = runs.flatMap((run) => {
      const p = phasePlan(run).find((p) => p.name === phaseName);
      return p ? samples(run, p).map((r) => r.t) : [];
    });
    return [...new Set(all.map((t) => Number(t.toFixed(4))))].sort(
      (a, b) => a - b,
    );
  }, [runs, phaseName]);
  const lines = useMemo(
    () =>
      runs.map((run, index) => {
        const phase = phasePlan(run).find((p) => p.name === phaseName);
        return {
          label: run.config.name,
          color: chartColors.clients[index % chartColors.clients.length],
          values: times.map((t) =>
            phase && t <= phase.end - phase.start
              ? snapshot(run, phase, phase.start + t)[metric]
              : null,
          ),
        };
      }),
    [runs, phaseName, times, metric],
  );
  function rowFor(run: Run): Point | null {
    const phase = phasePlan(run).find((p) => p.name === phaseName);
    return phase ? phaseSummary(run, phase) : null;
  }
  const baseRow = base ? rowFor(base) : null;
  function delta(run: Run, key: Metric) {
    const row = rowFor(run),
      baselineValue = baseRow?.[key],
      actual = row?.[key];
    if (run.id === base?.id)
      return { text: "Baseline", className: "neutral", percent: null };
    if (!base || !sameSettings(base, run) || !row)
      return { text: "Not comparable", className: "neutral", percent: null };
    if (
      actual === null ||
      actual === undefined ||
      baselineValue === null ||
      baselineValue === undefined ||
      baselineValue === 0
    )
      return { text: "No data", className: "neutral", percent: null };
    if (
      run.fixture === "incomplete-results" ||
      run.fixture === "missing-client" ||
      run.status === "stopped" ||
      row.success < 10 ||
      !baseRow ||
      baseRow.success < 10
    )
      return { text: "Insufficient data", className: "neutral", percent: null };
    const percent = ((actual - baselineValue) / Math.abs(baselineValue)) * 100;
    const higher = metrics.find((m) => m.key === key)!.higher;
    const worse = higher ? percent < -threshold : percent > threshold;
    const better = higher ? percent > threshold : percent < -threshold;
    return {
      text:
        key.startsWith("p") && Math.abs(actual - baselineValue) < 0.5
          ? "Within threshold"
          : worse
            ? "Regressed"
            : better
              ? "Improved"
              : "Within threshold",
      className:
        key.startsWith("p") && Math.abs(actual - baselineValue) < 0.5
          ? "neutral"
          : worse
            ? "regressed"
            : better
              ? "improved"
              : "neutral",
      percent,
    };
  }
  function exportComparison() {
    const escape = (v: unknown) => {
      const s = String(v ?? "");
      return `"${(/^[=+@-]/.test(s) ? "'" : "") + s.replaceAll('"', '""')}"`;
    };
    const header =
      "simulated,baseline,run,phase,metric,value,unit,delta_percent,flag";
    const rows = runs.flatMap((run) =>
      metrics.map((m) => {
        const d = delta(run, m.key);
        return [
          true,
          base?.config.name,
          run.config.name,
          phaseName,
          m.label,
          rowFor(run)?.[m.key],
          m.unit,
          d.percent,
          d.text,
        ]
          .map(escape)
          .join(",");
      }),
    );
    download(
      "run-comparison-simulated.csv",
      [header, ...rows].join("\n"),
      "text/csv",
    );
  }
  if (runs.length < 2)
    return (
      <main className="workspace">
        <button className="text-button back-link" onClick={onBack}>
          <ArrowLeft size={15} />
          All runs
        </button>
        <div className="empty-state compare-empty">
          <span className="icon-box">
            <ArrowLeftRight size={25} />
          </span>
          <h1>Compare benchmark runs</h1>
          <p>
            Select 2–6 finished runs in your history. Choose a baseline to see
            how throughput, bandwidth, and latency changed.
          </p>
          <Button onClick={onBack}>
            Choose runs <ArrowLeftRight size={16} />
          </Button>
          <small>
            Try “Write & verify baseline” and “Write & verify follow-up” for a
            matching example.
          </small>
        </div>
      </main>
    );
  return (
    <main className="workspace">
      <button className="text-button back-link" onClick={onBack}>
        <ArrowLeft size={15} />
        All runs
      </button>
      <div className="page-heading">
        <div>
          <p className="eyebrow">Review changes</p>
          <h1>Compare runs</h1>
          <p className="muted mt-2">
            See what changed against a baseline, one phase at a time.
          </p>
        </div>
        <Button variant="secondary" onClick={exportComparison}>
          <Download size={16} />
          Export comparison
        </Button>
      </div>
      <div className="compare-controls panel">
        <NativeSelect
          label="Baseline run"
          description="Other runs are compared with this one."
          value={base.id}
          data={runs.map((r) => ({ value: r.id, label: r.config.name }))}
          onChange={(e) => setBaseline(e.target.value)}
        />
        <NativeSelect
          label="Phase"
          description="Only compare the same operation."
          value={phaseName}
          data={phases.map((p) => p.name)}
          onChange={(e) => setSelectedPhase(e.target.value)}
        />
        <NumberInput
          label="Change threshold (%)"
          description="A simple flag, not a statistical test."
          value={threshold}
          min={0}
          max={100}
          onChange={(v) =>
            setThreshold(Math.max(0, Math.min(100, Number(v) || 0)))
          }
        />
      </div>
      {runs.some((r) => !sameSettings(base, r)) && (
        <div className="message warning">
          <Info size={18} />
          <p>
            Some settings differ: workload, object count, object size,
            concurrency, client count, or target. Those runs are marked “Not
            comparable.”
          </p>
        </div>
      )}
      {runs.some((r) => r.fixture === "corruption") && (
        <div className="message danger">
          <Info size={18} />
          <p>
            One selected run contains corrupt objects. Treat its integrity
            failure as a failure regardless of performance.
          </p>
        </div>
      )}
      <section className="panel comparison-chart">
        <div className="panel-heading">
          <div>
            <h2>{phaseName} performance over time</h2>
            <p className="muted mt-1">
              Time starts at zero for each phase so runs align.
            </p>
          </div>
          <NativeSelect
            aria-label="Comparison metric"
            value={metric}
            data={metrics.map((m) => ({ value: m.key, label: m.label }))}
            onChange={(e) => setMetric(e.target.value as Metric)}
          />
        </div>
        <Suspense fallback={<div className="empty-state">Loading chart…</div>}>
          <Chart
            height={200}
            key={`${phaseName}-${metric}`}
            title={definition.label}
            unit={definition.unit}
            times={times}
            lines={lines}
            syncKey={`compare-${phaseName}-${metric}`}
            inspectedTime={null}
            onInspect={() => {}}
          />
        </Suspense>
        <p className="panel-footnote">
          Each line ends when that run’s phase ends. Missing values stay
          unavailable.
        </p>
      </section>
      <section className="panel mt-6">
        <div className="panel-heading">
          <div>
            <h2>What changed?</h2>
            <p className="muted mt-1">
              Higher throughput and bandwidth are generally better. Lower
              latency is generally better.
            </p>
          </div>
        </div>
        <div className="table-scroll">
          <Table aria-label="Comparison results">
            <Table.Thead>
              <Table.Tr>
                <Table.Th>Run</Table.Th>
                {metrics.map((m) => (
                  <Table.Th key={m.key}>
                    {m.label}
                    <small className="block font-normal mt-1">{m.unit}</small>
                  </Table.Th>
                ))}
                <Table.Th>Integrity</Table.Th>
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {runs.map((run, i) => (
                <Table.Tr key={run.id}>
                  <Table.Td>
                    <button className="run-name" onClick={() => onOpen(run.id)}>
                      <i
                        className="legend-dot"
                        style={{
                          background:
                            chartColors.clients[i % chartColors.clients.length],
                        }}
                      />
                      {run.config.name}
                    </button>
                    <small className="block muted mt-1">
                      {run.id === base.id ? "Baseline" : `${phaseName} phase`}
                    </small>
                  </Table.Td>
                  {metrics.map((m) => {
                    const d = delta(run, m.key),
                      actual = rowFor(run)?.[m.key];
                    return (
                      <Table.Td key={m.key}>
                        <strong>
                          {actual === null || actual === undefined
                            ? "—"
                            : number(actual, 2)}
                        </strong>
                        {d.percent !== null && (
                          <span className="delta-percent">
                            {d.percent > 0 ? "+" : ""}
                            {number(d.percent, 1)}%
                          </span>
                        )}
                        <span className={`comparison-flag ${d.className}`}>
                          {d.text === "Regressed" && <TrendingDown size={12} />}{" "}
                          {d.text}
                        </span>
                      </Table.Td>
                    );
                  })}
                  <Table.Td>
                    <span
                      className={
                        run.fixture === "corruption" ? "error-text" : "muted"
                      }
                    >
                      {run.fixture === "corruption"
                        ? "1 corrupt object"
                        : ["write-verify", "read-verify"].includes(
                              run.config.workload,
                            )
                          ? "Passed"
                          : "Not applicable"}
                    </span>
                  </Table.Td>
                </Table.Tr>
              ))}
            </Table.Tbody>
          </Table>
        </div>
      </section>
      <div className="message info mt-5">
        <Info size={18} />
        <p>
          Flags use a {threshold}% change threshold, a 0.5 ms latency floor, and
          at least 10 successful operations per phase. One run per side cannot
          establish statistical significance. Repeat tests before drawing
          conclusions.
        </p>
      </div>
    </main>
  );
}
