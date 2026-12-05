import { lazy, Suspense, useEffect, useRef, useState } from "react";
import {
  Activity,
  ArrowLeftRight,
  BookOpen,
  Clock3,
  List,
  Server,
  X,
} from "lucide-react";
import Runs from "./components/Runs";
import RunView from "./components/RunView";
import { Button, Modal } from "./components/ui";
import {
  loadRuns,
  saveRuns,
  validate,
  type Config,
  type Run,
} from "./lib/demo";
type Page = "runs" | "run" | "compare";
const NewRun = lazy(() => import("./components/NewRun"));
const Compare = lazy(() => import("./components/Compare"));
export default function App() {
  const [runs, setRuns] = useState<Run[]>(loadRuns),
    [page, setPage] = useState<Page>("runs");
  const [selectedId, setSelectedId] = useState(""),
    [compareIDs, setCompareIDs] = useState<string[]>([]);
  const [creating, setCreating] = useState(false),
    [initial, setInitial] = useState<Config>();
  const [help, setHelp] = useState(false),
    [stop, setStop] = useState<string | null>(null);
  const [storageWarning, setStorageWarning] = useState(false);
  const [notice, setNotice] = useState("");
  const heading = useRef<HTMLDivElement>(null);
  const active = runs.find((r) => r.status === "running"),
    selected = runs.find((r) => r.id === selectedId);
  useEffect(() => {
    setStorageWarning(!saveRuns(runs));
  }, [runs]);
  useEffect(() => {
    if (!active) return;
    const timer = setInterval(
      () =>
        setRuns((current) =>
          current.map((run) => {
            if (run.status !== "running") return run;
            const elapsed = Math.min(
              run.duration,
              run.elapsed + run.duration / 45,
            );
            if (
              elapsed >= run.config.maxRuntimeSeconds &&
              run.config.maxRuntimeSeconds < run.duration
            )
              return {
                ...run,
                elapsed: run.config.maxRuntimeSeconds,
                status: "stopped",
                stopReason: "time-limit",
              };
            return {
              ...run,
              elapsed,
              status: elapsed >= run.duration ? "completed" : "running",
            };
          }),
        ),
      1000,
    );
    return () => clearInterval(timer);
  }, [active?.id]);
  useEffect(() => {
    if (!notice) return;
    const id = setTimeout(() => setNotice(""), 4500);
    return () => clearTimeout(id);
  }, [notice]);
  function navigate(next: Page) {
    setPage(next);
    window.scrollTo({ top: 0, behavior: "instant" });
    requestAnimationFrame(() =>
      heading.current?.focus({ preventScroll: true }),
    );
  }
  function openRun(id: string) {
    setSelectedId(id);
    navigate("run");
  }
  function newRun(config?: Config) {
    setInitial(config);
    setCreating(true);
  }
  function start(config: Config) {
    if (active || Object.keys(validate(config)).length) return;
    const run: Run = {
      id: crypto.randomUUID(),
      config,
      created: new Date().toISOString(),
      status: "running",
      elapsed: 0,
      duration: 60,
    };
    setRuns((current) => [run, ...current].slice(0, 100));
    setCreating(false);
    openRun(run.id);
    setNotice("Run started.");
  }
  function toggleCompare(id: string) {
    setCompareIDs((ids) =>
      ids.includes(id)
        ? ids.filter((v) => v !== id)
        : ids.length < 6
          ? [...ids, id]
          : ids,
    );
  }
  return (
    <>
      <a href="#main-content" className="skip-link">
        Skip to content
      </a>
      <header className="app-header">
        <div className="header-inner">
          <button
            className="brand"
            aria-label="Storage Performance Tool home"
            onClick={() => navigate("runs")}
          >
            <span className="brand-symbol">
              <Activity size={23} />
            </span>
            <span>
              <strong>Storage Performance Tool</strong>
              <small>Benchmark workspace</small>
            </span>
          </button>
          <nav aria-label="Main navigation">
            <button
              className={
                page === "runs" || page === "run"
                  ? "nav-item active"
                  : "nav-item"
              }
              aria-current={page === "runs" ? "page" : undefined}
              onClick={() => navigate("runs")}
            >
              <List size={16} />
              Runs
            </button>
            <button
              className={page === "compare" ? "nav-item active" : "nav-item"}
              aria-current={page === "compare" ? "page" : undefined}
              onClick={() => navigate("compare")}
            >
              <ArrowLeftRight size={16} />
              Compare
              {compareIDs.length > 0 && (
                <span className="nav-count">{compareIDs.length}</span>
              )}
            </button>
          </nav>
        </div>
      </header>
      <div
        id="main-content"
        ref={heading}
        tabIndex={-1}
        className="content-focus"
      >
        {storageWarning && (
          <div role="status" className="storage-warning">
            Browser storage is unavailable. You can still explore; new runs will
            not be saved after closing this page.
          </div>
        )}
        {page === "runs" ? (
          <Runs
            runs={runs}
            selected={compareIDs}
            onSelect={toggleCompare}
            onOpen={openRun}
            onNew={() => newRun()}
            onCompare={() => navigate("compare")}
            onHelp={() => setHelp(true)}
          />
        ) : page === "compare" ? (
          <Suspense
            fallback={
              <main className="workspace" role="status">
                Loading comparison…
              </main>
            }
          >
            <Compare
              runs={runs.filter((r) => compareIDs.includes(r.id))}
              onBack={() => navigate("runs")}
              onOpen={openRun}
            />
          </Suspense>
        ) : selected ? (
          <RunView
            key={selected.id}
            run={selected}
            onBack={() => navigate("runs")}
            onRerun={() => newRun(selected.config)}
            onStop={() => setStop(selected.id)}
            disabled={!!active}
            onHelp={() => setHelp(true)}
          />
        ) : (
          <Runs
            runs={runs}
            selected={compareIDs}
            onSelect={toggleCompare}
            onOpen={openRun}
            onNew={() => newRun()}
            onCompare={() => navigate("compare")}
            onHelp={() => setHelp(true)}
          />
        )}
      </div>
      {creating && (
        <Suspense
          fallback={
            <div className="toast" role="status">
              Loading setup…
            </div>
          }
        >
          <NewRun
            open
            onClose={() => setCreating(false)}
            onStart={start}
            initial={initial}
          />
        </Suspense>
      )}
      <Modal
        open={!!stop}
        onOpenChange={(v) => !v && setStop(null)}
        title="Stop this run?"
        description="Completed measurements stay in your run history. Remaining phases will not finish."
      >
        <div className="dialog-actions">
          <Button variant="ghost" onClick={() => setStop(null)}>
            Keep running
          </Button>
          <Button
            variant="destructive"
            onClick={() => {
              setRuns((current) =>
                current.map((r) =>
                  r.id === stop && r.status === "running"
                    ? { ...r, status: "stopped", stopReason: "user" }
                    : r,
                ),
              );
              setStop(null);
              setNotice("Run stopped. Partial results have been kept.");
            }}
          >
            Stop run
          </Button>
        </div>
      </Modal>
      <Modal
        open={help}
        onOpenChange={setHelp}
        title="Understand a benchmark"
        wide
      >
        <div className="help-content">
          <p className="muted">
            A benchmark sends requests to storage and records how quickly they
            finish.
          </p>
          <div className="help-item">
            <Activity />
            <div>
              <h3>Throughput · operations per second</h3>
              <p>
                How many requests finish each second. Higher usually means the
                storage handles more work.
              </p>
            </div>
          </div>
          <div className="help-item">
            <BookOpen />
            <div>
              <h3>Bandwidth · MiB per second</h3>
              <p>
                How much data moves each second. Larger objects can increase
                bandwidth without increasing request count.
              </p>
            </div>
          </div>
          <div className="help-item">
            <Clock3 />
            <div>
              <h3>Latency · milliseconds</h3>
              <p>
                How long a request takes. P50 means half the requests finish
                within this time. P99 means 99% finish within this time; the
                slowest 1% take longer. Lower usually means faster responses.
              </p>
            </div>
          </div>
          <div className="help-item">
            <Server />
            <div>
              <h3>Clients and cluster totals</h3>
              <p>
                Clients are machines generating load. Cluster means the combined
                view. Never add client rows to a cluster total or average client
                percentiles.
              </p>
            </div>
          </div>
          <div className="message info">
            <p>
              A completed run can still have incomplete results. Check errors,
              verification, and missing-client notices before drawing
              conclusions.
            </p>
          </div>
        </div>
      </Modal>
      {notice && (
        <div className="toast" role="status">
          <span>{notice}</span>
          <button
            aria-label="Dismiss notification"
            onClick={() => setNotice("")}
          >
            <X size={16} />
          </button>
        </div>
      )}
    </>
  );
}
