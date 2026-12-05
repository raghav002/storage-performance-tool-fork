import { useEffect, useRef, useState } from "react";
import { Button, Modal } from "./ui";
import { Checkbox, NativeSelect, NumberInput, TextInput } from "@mantine/core";
import {
  ArrowLeft,
  ArrowRight,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Gauge,
  HardDrive,
  Monitor,
  Server,
  Settings2,
  ShieldCheck,
  Zap,
} from "lucide-react";
import {
  clients,
  defaults,
  number,
  sizeLabel,
  validate,
  workloadDescription,
  workloadName,
  workloads,
  type Config,
} from "../lib/demo";
type Props = {
  open: boolean;
  onClose: () => void;
  onStart: (config: Config) => void;
  initial?: Config;
};
const presets = [
  {
    name: "Quick check",
    description: "Check that writing and reading back work as expected.",
    detail: "100 objects · 256 KiB each · includes verification",
    icon: Zap,
    config: { ...defaults },
  },
  {
    name: "Write performance",
    description: "See how quickly the target accepts new objects.",
    detail: "250 objects · 1 MiB each · includes cleanup",
    icon: Gauge,
    config: {
      ...defaults,
      name: "Write performance check",
      workload: "write" as const,
      count: 250,
      size: 1,
    },
  },
  {
    name: "Read performance",
    description: "See how quickly a prepared dataset can be read.",
    detail: "250 objects · 1 MiB each · read only",
    icon: HardDrive,
    config: {
      ...defaults,
      name: "Read performance check",
      workload: "read" as const,
      count: 250,
      size: 1,
      cleanup: false,
    },
  },
];
export default function NewRun({ open, onClose, onStart, initial }: Props) {
  const [config, setConfig] = useState<Config>(() =>
    initial
      ? { ...initial, name: `${initial.name.slice(0, 60)} copy` }
      : { ...defaults },
  );
  const [step, setStep] = useState(initial ? 2 : -1);
  const [preset, setPreset] = useState(
    initial ? "Previous configuration" : "Quick check",
  );
  const [advanced, setAdvanced] = useState(false);
  const [editingTarget, setEditingTarget] = useState(false);
  const [checking, setChecking] = useState(false);
  const [verified, setVerified] = useState(false);
  const [checkFailure, setCheckFailure] = useState("");
  const [attempted, setAttempted] = useState(false);
  const [showChecks, setShowChecks] = useState(false);
  const [unit, setUnit] = useState("MiB");
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const errors = validate(config);
  useEffect(
    () => () => {
      if (timer.current) clearTimeout(timer.current);
    },
    [],
  );
  function update<K extends keyof Config>(key: K, value: Config[K]) {
    setConfig((current) => ({ ...current, [key]: value }));
    if (["endpoint", "hosts", "bucket"].includes(key)) {
      setVerified(false);
      setChecking(false);
      setCheckFailure("");
      if (timer.current) clearTimeout(timer.current);
    }
  }
  function check() {
    setAttempted(true);
    if (errors.hosts || errors.endpoint || errors.bucket) {
      setEditingTarget(true);
      return;
    }
    setChecking(true);
    setCheckFailure("");
    timer.current = setTimeout(() => {
      const failed = /offline|unreachable/.test(
        config.hosts + " " + config.endpoint,
      );
      setChecking(false);
      setVerified(!failed);
      setShowChecks(failed);
      setCheckFailure(
        failed
          ? "A client is unreachable. Check the client address and try again."
          : "",
      );
    }, 900);
  }
  const meaningful = Object.keys(errors).filter(
    (key) => !["hosts", "endpoint", "bucket"].includes(key),
  );
  const fieldError = (key: keyof Config) =>
    attempted ? errors[key] : undefined;
  const choose = (choice: (typeof presets)[number]) => {
    if (timer.current) clearTimeout(timer.current);
    setVerified(false);
    setChecking(false);
    setCheckFailure("");
    setShowChecks(false);
    setConfig({ ...choice.config });
    setPreset(choice.name);
    setStep(0);
    setUnit(choice.config.size < 1 ? "KiB" : "MiB");
    setAttempted(false);
  };
  return (
    <Modal
      open={open}
      onOpenChange={(value) => !value && onClose()}
      title={
        step === -1 ? "What would you like to check?" : "Set up a benchmark"
      }
      wide
    >
      {step >= 0 && (
        <ol className="setup-steps" aria-label="Setup progress">
          {["Connection", "Workload", "Review"].map((name, i) => (
            <li
              key={name}
              className={i === step ? "selected" : i < step ? "done" : ""}
              aria-current={i === step ? "step" : undefined}
            >
              <span>{i < step ? <Check size={13} /> : i + 1}</span>
              {name}
            </li>
          ))}
        </ol>
      )}
      <div className="setup-content">
        {step === -1 ? (
          <>
            <p className="muted mb-5">
              Start with a recommended test. You can adjust its settings before
              starting.
            </p>
            <div className="preset-options">
              {presets.map((p) => (
                <button
                  key={p.name}
                  className="preset-card"
                  onClick={() => choose(p)}
                >
                  <span className="preset-icon">
                    <p.icon size={21} />
                  </span>
                  <span>
                    <strong>{p.name}</strong>
                    <span>{p.description}</span>
                    <small>{p.detail}</small>
                  </span>
                  <ChevronRight size={18} />
                </button>
              ))}
            </div>
            <button
              className="text-button mt-5"
              onClick={() => {
                setPreset("Custom test");
                setAdvanced(true);
                setStep(0);
              }}
            >
              Choose a custom test <ArrowRight size={15} />
            </button>
          </>
        ) : step === 0 ? (
          <>
            <p className="eyebrow">{preset}</p>
            <h3>Choose where the test runs</h3>
            <p className="muted mt-2 mb-5">
              A client generates requests. The storage target receives them.
            </p>
            <div className="target-preview">
              <span className="icon-box">
                <Server size={21} />
              </span>
              <div>
                <strong>Storage target</strong>
                <p>{config.endpoint}</p>
                <small>
                  {config.bucket} · {clients(config).length} clients
                </small>
              </div>
            </div>
            <button
              className="text-button my-4"
              aria-expanded={editingTarget}
              onClick={() => setEditingTarget((v) => !v)}
            >
              <Settings2 size={15} />
              {editingTarget ? "Hide connection settings" : "Edit connection"}
              <ChevronDown size={14} />
            </button>
            {editingTarget && (
              <div className="form-stack mb-5">
                <TextInput
                  label="Storage endpoint"
                  description="The address of the S3-compatible storage service."
                  value={config.endpoint}
                  onChange={(e) => update("endpoint", e.target.value)}
                  error={fieldError("endpoint")}
                />
                <TextInput
                  label="Bucket"
                  description="A dedicated container for test objects."
                  value={config.bucket}
                  onChange={(e) => update("bucket", e.target.value)}
                  error={fieldError("bucket")}
                />
                <TextInput
                  label="Client machines"
                  description="Machines that generate load. Use commas between names; up to 8 clients."
                  value={config.hosts}
                  onChange={(e) => update("hosts", e.target.value)}
                  error={fieldError("hosts")}
                />
              </div>
            )}
            <div className="verify-row">
              <Button onClick={check} disabled={checking}>
                <ShieldCheck size={16} />
                {checking
                  ? "Checking connection…"
                  : verified
                    ? "Check again"
                    : "Verify connection"}
              </Button>
              {verified && (
                <span className="success-text" role="status">
                  <CheckCircle2 size={17} />
                  Connection verified
                </span>
              )}
            </div>
            {checking && (
              <p role="status" className="muted mt-3">
                Checking SSH, Docker, SPT API, and endpoint…
              </p>
            )}
            {checkFailure && (
              <div className="message danger" role="alert">
                {checkFailure}
              </div>
            )}
            {verified && (
              <button
                className="text-button mt-4"
                onClick={() => setShowChecks((v) => !v)}
                aria-expanded={showChecks}
              >
                {showChecks ? "Hide" : "Show"} check details{" "}
                <ChevronDown size={14} />
              </button>
            )}
            {showChecks && (
              <div className="check-details">
                {clients(config).map((host) => (
                  <div key={host}>
                    <Monitor size={15} />
                    <strong>{host}</strong>
                    <span>
                      {/offline|unreachable/.test(host)
                        ? "Unreachable"
                        : "SSH · Docker · SPT API passed"}
                    </span>
                  </div>
                ))}
              </div>
            )}
          </>
        ) : step === 1 ? (
          <>
            <div className="section-heading">
              <div>
                <p className="eyebrow">{preset}</p>
                <h3>Configure the workload</h3>
              </div>
              <button className="text-button" onClick={() => setStep(-1)}>
                Change test
              </button>
            </div>
            <p className="muted mt-2 mb-5">
              {workloadDescription(config.workload)}
            </p>
            <TextInput
              label="Run name"
              value={config.name}
              onChange={(e) => update("name", e.target.value)}
              error={fieldError("name")}
            />
            <div className="form-grid mt-5">
              {advanced ? (
                <NumberInput
                  label="Number of objects"
                  description="How many test objects to process."
                  value={config.count}
                  min={1}
                  max={100000}
                  allowDecimal={false}
                  onChange={(v) => update("count", Number(v))}
                  error={fieldError("count")}
                />
              ) : (
                <NativeSelect
                  label="Number of objects"
                  description="How many test objects to process."
                  value={config.count}
                  data={[...new Set([25, 50, 100, 250, 320, config.count])]
                    .sort((a, b) => a - b)
                    .map((v) => ({ value: String(v), label: number(v) }))}
                  onChange={(e) => update("count", Number(e.target.value))}
                />
              )}
              {advanced ? (
                <div className="size-fields">
                  <NumberInput
                    label="Object size"
                    description="Size of each test object."
                    value={
                      unit === "KiB"
                        ? config.size * 1024
                        : unit === "GiB"
                          ? config.size / 1024
                          : config.size
                    }
                    min={0}
                    onChange={(v) =>
                      update(
                        "size",
                        Number(v) *
                          (unit === "KiB"
                            ? 1 / 1024
                            : unit === "GiB"
                              ? 1024
                              : 1),
                      )
                    }
                    error={fieldError("size")}
                  />
                  <NativeSelect
                    label="Unit"
                    value={unit}
                    data={["KiB", "MiB", "GiB"]}
                    onChange={(e) => setUnit(e.target.value)}
                  />
                </div>
              ) : (
                <NativeSelect
                  label="Object size"
                  description="Size of each test object."
                  value={String(config.size)}
                  data={[0.0625, 0.25, 1, 4, 16].map((v) => ({
                    value: String(v),
                    label: sizeLabel(v),
                  }))}
                  onChange={(e) => update("size", Number(e.target.value))}
                />
              )}
            </div>
            <div className="data-estimate">
              <HardDrive size={17} />
              <span>
                <strong>
                  {number(
                    (config.count * config.size) /
                      (config.count * config.size >= 1024 ? 1024 : 1),
                    2,
                  )}{" "}
                  {config.count * config.size >= 1024 ? "GiB" : "MiB"} of test
                  data
                </strong>
                <small>
                  Total across {clients(config).length} clients, not per client.
                </small>
              </span>
            </div>
            <button
              className="advanced-toggle"
              onClick={() => setAdvanced((v) => !v)}
              aria-expanded={advanced}
            >
              <Settings2 size={16} />
              <span>
                Advanced settings{" "}
                <small>
                  {advanced
                    ? "Custom workload and concurrency"
                    : "Optional · recommended defaults are already set"}
                </small>
              </span>
              <ChevronDown size={16} />
            </button>
            {advanced && (
              <div className="advanced-fields">
                <NativeSelect
                  label="Workload"
                  description="Choose the storage operation."
                  value={config.workload}
                  data={workloads.map((v) => ({
                    value: v,
                    label: workloadName(v),
                  }))}
                  onChange={(e) => {
                    update("workload", e.target.value as Config["workload"]);
                    update(
                      "cleanup",
                      ["write", "write-verify", "mixed"].includes(
                        e.target.value,
                      ),
                    );
                  }}
                />
                <div className="form-grid mt-4">
                  <NumberInput
                    label="Concurrent requests per client"
                    description="More requests add more load. This is SPT’s thread setting."
                    value={config.threads}
                    min={1}
                    max={64}
                    allowDecimal={false}
                    onChange={(v) => update("threads", Number(v))}
                    error={fieldError("threads")}
                  />
                  <NumberInput
                    label="Safety time limit (seconds)"
                    description="Stop early if this limit is reached."
                    value={config.maxRuntimeSeconds}
                    min={10}
                    max={3600}
                    allowDecimal={false}
                    onChange={(v) => update("maxRuntimeSeconds", Number(v))}
                    error={fieldError("maxRuntimeSeconds")}
                  />
                </div>
                {["write", "write-verify", "mixed"].includes(
                  config.workload,
                ) && (
                  <Checkbox
                    className="mt-5"
                    label="Clean up test objects after the run"
                    description="Objects that fail verification are preserved."
                    checked={config.cleanup}
                    onChange={(e) => update("cleanup", e.currentTarget.checked)}
                  />
                )}
                <p className="field-help mt-4">
                  Limits: 100,000 objects, 1 KiB–1 GiB each, 64 concurrent
                  requests, 100 GiB total.
                </p>
              </div>
            )}
            {!advanced && (
              <p className="field-help mt-4">
                Uses {config.threads} concurrent requests per client ·{" "}
                {config.maxRuntimeSeconds}s safety limit
                {config.cleanup ? " · cleanup included" : ""}.
              </p>
            )}
            {attempted && meaningful.length > 0 && (
              <p className="error-text mt-3" role="alert">
                Check the highlighted settings before continuing.
              </p>
            )}
          </>
        ) : (
          <>
            <p className="eyebrow">Ready when you are</p>
            <h3>Review your benchmark</h3>
            <p className="muted mt-2 mb-5">
              {workloadDescription(config.workload)}
            </p>
            <dl className="review-grid">
              <dt>Run name</dt>
              <dd>{config.name}</dd>
              <dt>Workload</dt>
              <dd>{workloadName(config.workload)}</dd>
              <dt>Test data</dt>
              <dd>
                {number(config.count)} objects × {sizeLabel(config.size)}
              </dd>
              <dt>Client machines</dt>
              <dd>
                {clients(config).length} · {config.hosts}
              </dd>
              <dt>Concurrent requests</dt>
              <dd>{config.threads} per client</dd>
              <dt>Time limit</dt>
              <dd>{config.maxRuntimeSeconds} seconds</dd>
              <dt>Cleanup</dt>
              <dd>{config.cleanup ? "Included" : "Not included"}</dd>
            </dl>
            {!verified && (
              <div className="message warning">
                <ShieldCheck size={18} />
                <div>
                  <strong>Verify this connection first</strong>
                  <p>Verify the connection before starting the run.</p>
                  <button
                    className="text-button mt-2"
                    onClick={() => {
                      setStep(0);
                      setAttempted(false);
                    }}
                  >
                    Review connection <ArrowRight size={14} />
                  </button>
                </div>
              </div>
            )}
          </>
        )}
      </div>
      <div className="dialog-actions">
        <Button
          variant="ghost"
          onClick={
            step === -1
              ? onClose
              : () => {
                  setStep(step - 1);
                  setAttempted(false);
                }
          }
        >
          {step === -1 ? (
            "Cancel"
          ) : (
            <>
              <ArrowLeft size={15} />
              Back
            </>
          )}
        </Button>
        <span>{step >= 0 ? `Step ${step + 1} of 3` : "Recommended tests"}</span>
        {step >= 0 && (
          <Button
            disabled={
              step === 0
                ? checking || !verified
                : step === 2
                  ? !verified || Object.keys(errors).length > 0
                  : false
            }
            onClick={() => {
              setAttempted(true);
              if (step === 0) {
                setStep(1);
                setAttempted(false);
              } else if (step === 1 && meaningful.length === 0) {
                setStep(2);
                setAttempted(false);
              } else if (
                step === 2 &&
                verified &&
                Object.keys(errors).length === 0
              )
                onStart({
                  ...config,
                  name: config.name.trim(),
                  cleanup:
                    ["write", "write-verify", "mixed"].includes(
                      config.workload,
                    ) && config.cleanup,
                });
            }}
          >
            {step === 2 ? "Start run" : step === 1 ? "Review run" : "Continue"}
            <ArrowRight size={15} />
          </Button>
        )}
      </div>
    </Modal>
  );
}
