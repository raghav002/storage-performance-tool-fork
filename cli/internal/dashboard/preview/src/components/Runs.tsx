import { useState } from "react";
import { Checkbox, NativeSelect, Table, TextInput } from "@mantine/core";
import {
  ArrowRight,
  ArrowLeftRight,
  BookOpen,
  Play,
  Plus,
  Search,
  ShieldCheck,
} from "lucide-react";
import { Button } from "./ui";
import Status from "./Status";
import {
  clients,
  number,
  phaseIndex,
  phasePlan,
  sizeLabel,
  stamp,
  workloadName,
  type Run,
} from "../lib/demo";
type Props = {
  runs: Run[];
  selected: string[];
  onSelect: (id: string) => void;
  onOpen: (id: string) => void;
  onNew: () => void;
  onCompare: () => void;
  onHelp: () => void;
};
export default function Runs({
  runs,
  selected,
  onSelect,
  onOpen,
  onNew,
  onCompare,
  onHelp,
}: Props) {
  const [search, setSearch] = useState(""),
    [status, setStatus] = useState("all"),
    [page, setPage] = useState(1);
  const active = runs.find((r) => r.status === "running");
  const history = runs
    .filter((r) => r.status !== "running")
    .filter(
      (r) =>
        (r.config.name + " " + workloadName(r.config.workload))
          .toLowerCase()
          .includes(search.toLowerCase()) &&
        (status === "all" ||
          (status === "incomplete" && r.fixture === "incomplete-results") ||
          r.status === status),
    );
  const currentPage = Math.min(
    page,
    Math.max(1, Math.ceil(history.length / 8)),
  );
  const visible = history.slice((currentPage - 1) * 8, currentPage * 8);
  return (
    <main className="workspace">
      <div className="page-heading">
        <div>
          <p className="eyebrow">Benchmark workspace</p>
          <h1>Your benchmark runs</h1>
          <p className="muted mt-2">
            Start a guided test. Watch what happens. Understand the results.
          </p>
        </div>
        <Button onClick={onNew} disabled={!!active}>
          <Plus size={17} />
          New run
        </Button>
      </div>
      {active ? (
        <section className="active-card" aria-label="Active run">
          <span className="icon-box">
            <Play size={19} />
          </span>
          <div>
            <span className="eyebrow">Run in progress</span>
            <h2>{active.config.name}</h2>
            <p>
              {phasePlan(active)[phaseIndex(active)].name} ·{" "}
              {Math.floor(active.elapsed)} seconds elapsed
            </p>
          </div>
          <Status status="running" />
          <Button onClick={() => onOpen(active.id)}>
            View live run <ArrowRight size={16} />
          </Button>
        </section>
      ) : (
        <section className="start-card">
          <span className="icon-box">
            <ShieldCheck size={23} />
          </span>
          <div>
            <h2>Start with a quick check.</h2>
            <p>
              Quick check writes a small dataset, reads it back, and checks for
              corruption.
            </p>
          </div>
          <Button variant="secondary" onClick={onNew}>
            Choose a test <ArrowRight size={16} />
          </Button>
        </section>
      )}
      <div className="section-heading history-heading">
        <div>
          <h2>
            Run history{" "}
            <span className="count-label">
              {runs.filter((r) => r.status !== "running").length}
            </span>
          </h2>
        </div>
        <button className="text-button" onClick={onHelp}>
          <BookOpen size={16} />
          How to read a benchmark
        </button>
      </div>
      <div className="history-panel">
        <div className="table-toolbar">
          <TextInput
            aria-label="Search runs"
            placeholder="Find a run…"
            leftSection={<Search size={16} />}
            value={search}
            onChange={(e) => {
              setSearch(e.target.value);
              setPage(1);
            }}
          />
          <NativeSelect
            aria-label="Filter outcomes"
            value={status}
            data={[
              { value: "all", label: "All outcomes" },
              { value: "completed", label: "Completed" },
              { value: "failed", label: "Failed" },
              { value: "stopped", label: "Stopped" },
              { value: "incomplete", label: "Results incomplete" },
            ]}
            onChange={(e) => {
              setStatus(e.target.value);
              setPage(1);
            }}
          />
          <div className="compare-hint">
            <ArrowLeftRight size={15} />
            <span>Select 2–6 finished runs to compare</span>
          </div>
        </div>
        <div className="mobile-runs">
          {visible.map((run) => (
            <article className="mobile-run" key={run.id}>
              <div className="mobile-run-title">
                <Checkbox
                  aria-label={`Compare ${run.config.name}`}
                  checked={selected.includes(run.id)}
                  disabled={
                    run.status === "stopped" ||
                    run.fixture === "incomplete-results" ||
                    (selected.length >= 6 && !selected.includes(run.id))
                  }
                  onChange={() => onSelect(run.id)}
                />
                <button className="run-name" onClick={() => onOpen(run.id)}>
                  {run.config.name}
                </button>
                <Button
                  variant="ghost"
                  size="icon"
                  aria-label={`Open ${run.config.name}`}
                  onClick={() => onOpen(run.id)}
                >
                  <ArrowRight size={16} />
                </Button>
              </div>
              <div className="mobile-run-state">
                <Status status={run.status} />

                {run.fixture === "incomplete-results" && (
                  <small className="warning-text">Results incomplete</small>
                )}
                {run.fixture === "missing-client" && (
                  <small className="warning-text">Missing client data</small>
                )}
              </div>
              <p>
                {workloadName(run.config.workload)} ·{" "}
                {clients(run.config).length} clients
              </p>
              <small>
                {number(run.config.count)} objects ×{" "}
                {sizeLabel(run.config.size)} · {stamp(run.created)}
              </small>
            </article>
          ))}
        </div>
        {visible.length ? (
          <div className="table-scroll history-table">
            <Table aria-label="Run history">
              <Table.Thead>
                <Table.Tr>
                  <Table.Th>
                    <span className="sr-only">Select for comparison</span>
                  </Table.Th>
                  <Table.Th>Run</Table.Th>
                  <Table.Th>Outcome</Table.Th>
                  <Table.Th>Workload</Table.Th>
                  <Table.Th>Clients</Table.Th>
                  <Table.Th>Test data</Table.Th>
                  <Table.Th>Started</Table.Th>
                  <Table.Th>
                    <span className="sr-only">Open run</span>
                  </Table.Th>
                </Table.Tr>
              </Table.Thead>
              <Table.Tbody>
                {visible.map((run) => (
                  <Table.Tr key={run.id}>
                    <Table.Td>
                      <Checkbox
                        aria-label={`Compare ${run.config.name}`}
                        checked={selected.includes(run.id)}
                        disabled={
                          run.status === "stopped" ||
                          run.fixture === "incomplete-results" ||
                          (selected.length >= 6 && !selected.includes(run.id))
                        }
                        onChange={() => onSelect(run.id)}
                      />
                    </Table.Td>
                    <Table.Td>
                      <button
                        className="run-name"
                        onClick={() => onOpen(run.id)}
                      >
                        {run.config.name}
                      </button>
                      <small className="run-subtitle">
                        {run.config.bucket}
                      </small>
                    </Table.Td>
                    <Table.Td>
                      <Status status={run.status} />
                      {run.fixture === "incomplete-results" && (
                        <small className="warning-text block mt-1">
                          Results incomplete
                        </small>
                      )}
                      {run.fixture === "missing-client" && (
                        <small className="warning-text block mt-1">
                          Missing client data
                        </small>
                      )}
                    </Table.Td>
                    <Table.Td>{workloadName(run.config.workload)}</Table.Td>
                    <Table.Td>{clients(run.config).length}</Table.Td>
                    <Table.Td>
                      {number(run.config.count)} × {sizeLabel(run.config.size)}
                    </Table.Td>
                    <Table.Td>
                      <span className="muted text-xs whitespace-nowrap">
                        {stamp(run.created)}
                      </span>
                    </Table.Td>
                    <Table.Td>
                      <Button
                        variant="ghost"
                        size="icon"
                        aria-label={`Open ${run.config.name}`}
                        onClick={() => onOpen(run.id)}
                      >
                        <ArrowRight size={17} />
                      </Button>
                    </Table.Td>
                  </Table.Tr>
                ))}
              </Table.Tbody>
            </Table>
          </div>
        ) : (
          <div className="empty-state">
            <Search size={24} />
            <h3>No matching runs</h3>
            <p>Try another name or clear the outcome filter.</p>
            <Button
              variant="secondary"
              onClick={() => {
                setSearch("");
                setStatus("all");
              }}
            >
              Clear filters
            </Button>
          </div>
        )}
        <div className="table-footer">
          <span>
            {history.length
              ? `${(currentPage - 1) * 8 + 1}–${Math.min(currentPage * 8, history.length)} of ${history.length} runs`
              : "0 runs"}{" "}
            · Saved in this browser
          </span>
          {history.length > 8 && (
            <div className="flex gap-2">
              <Button
                variant="ghost"
                size="sm"
                disabled={currentPage === 1}
                onClick={() => setPage(currentPage - 1)}
              >
                Previous
              </Button>
              <Button
                variant="ghost"
                size="sm"
                disabled={currentPage * 8 >= history.length}
                onClick={() => setPage(currentPage + 1)}
              >
                Next
              </Button>
            </div>
          )}
        </div>
      </div>
      {selected.length > 0 && (
        <div className="selection-bar" role="region" aria-label="Selected runs">
          <span>
            <strong>
              {selected.length} {selected.length === 1 ? "run" : "runs"}{" "}
              selected
            </strong>
            <small>
              {selected.length === 1
                ? "Choose one more run to compare."
                : "Compare matching workloads to make a fair comparison."}
            </small>
          </span>
          <button
            className="text-button"
            onClick={() => selected.forEach(onSelect)}
          >
            Clear
          </button>
          <Button disabled={selected.length < 2} onClick={onCompare}>
            <ArrowLeftRight size={16} />
            Compare runs
          </Button>
        </div>
      )}
    </main>
  );
}
