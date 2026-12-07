import { test as base, expect, type Page, type Route } from "@playwright/test";
import type { Job, Options, State, Storage } from "../src/types";

const origin = "http://127.0.0.1:4173";
type Settings = Pick<Storage, "hosts" | "endpoint">;
type VerificationOutcome = "passed" | "failed" | "clients-only" | "running";

function initialState(): State {
  return {
    job: null,
    metrics: null,
    connection: { status: "connected", mode: "local" },
    branding: {
      product_name: "SPT browser fixture",
      environment_label: "Local test",
    },
    target: {
      ready: false,
      mock_ready: false,
      credentials_configured: true,
      endpoint: "https://s3.example.test:8333",
      endpoint_label: "s3.example.test:8333",
      endpoint_source: "dashboard",
      bucket: "browser-test",
    },
    storage: {
      hosts: ["client-one"],
      endpoint: "https://s3.example.test:8333",
      max_hosts: 8,
      verification: {
        status: "idle",
        summary: "Not verified yet.",
        nodes: [],
        endpoint: {
          label: "S3 endpoint",
          status: "pending",
          message: "Not checked",
        },
      },
    },
    limits: {
      guided: {
        object_counts: [10, 25, 50, 100, 250, 320],
        object_sizes: ["64KiB", "256KiB", "1MiB", "4MiB", "16MiB"],
        threads: [1, 2],
        max_runtime_seconds: [60, 120, 300, 600],
      },
      expert: {
        object_count: { min: 1, max: 100_000 },
        object_size_bytes: { min: 1024, max: 1024 ** 3 },
        threads: { min: 1, max: 64 },
        max_runtime_seconds: { min: 10, max: 3600 },
        max_total_bytes: 100 * 1024 ** 3,
      },
    },
  };
}

/** Per-test API state. It simulates responses, never SPT, SSH, Docker, or S3. */
export class DashboardAPI {
  state = initialState();
  stateFailure = false;
  stateReads = 0;
  verificationFailure = "";
  verificationOutcome: VerificationOutcome = "passed";
  runFailure = "";
  verifications: Settings[] = [];
  runs: Options[] = [];
  stops: string[] = [];
  unexpected: string[] = [];
  private releases: (() => void)[] = [];
  private verificationGate = Promise.resolve();
  private runGate = Promise.resolve();

  constructor(readonly page: Page) {}

  private gate(kind: "verificationGate" | "runGate"): () => void {
    let release!: () => void;
    this[kind] = new Promise<void>((resolve) => {
      release = resolve;
    });
    this.releases.push(release);
    return release;
  }

  holdVerification() {
    return this.gate("verificationGate");
  }
  holdRun() {
    return this.gate("runGate");
  }
  releasePending() {
    this.releases.forEach((release) => release());
  }

  verified(outcome: VerificationOutcome = "passed") {
    const storage = this.state.storage!;
    const running = outcome === "running";
    const clients = outcome === "passed" || outcome === "clients-only";
    const endpoint = outcome === "passed";
    storage.verification = {
      status: running ? "running" : endpoint ? "passed" : "failed",
      summary: running
        ? "Checking client machines."
        : clients
          ? "Client machines verified."
          : "Client verification failed.",
      nodes: storage.hosts.map((host) => ({
        host,
        status: running ? "pending" : clients ? "passed" : "failed",
        message: running
          ? "Checking"
          : clients
            ? "Ready"
            : "Docker check failed.",
        checks: [],
      })),
      endpoint: {
        label: storage.endpoint || "S3 endpoint",
        status: running ? "pending" : endpoint ? "passed" : "failed",
        message: running
          ? "Checking"
          : endpoint
            ? "Reachable"
            : "Not configured",
      },
    };
    this.state.target.mock_ready = clients;
    this.state.target.ready = endpoint;
  }

  finish(status: "completed" | "stopped" = "completed") {
    if (!this.state.job) throw new Error("Cannot finish before a run starts");
    Object.assign(this.state.job, {
      status,
      phase: "Finished",
      message: `Fixture run ${status}.`,
      returncode: 0,
    });
    if (this.state.metrics) this.state.metrics.is_active = false;
  }

  async open() {
    await this.page.goto("/");
    await expect(
      this.page.getByRole("heading", { name: "Configure a run", exact: true }),
    ).toBeVisible();
    await expect.poll(() => this.stateReads).toBeGreaterThan(0);
  }

  async route(route: Route) {
    const request = route.request();
    const url = new URL(request.url());
    if (url.origin !== origin)
      return this.reject(route, `External request: ${request.url()}`);
    if (!url.pathname.startsWith("/api/")) return route.continue();
    const key = `${request.method()} ${url.pathname}`;
    if (key === "GET /api/state") {
      this.stateReads++;
      return route.fulfill({
        status: this.stateFailure ? 503 : 200,
        json: this.stateFailure
          ? { error: "Fixture dashboard unavailable." }
          : this.state,
      });
    }
    if (key === "GET /api/runs") return route.fulfill({ json: { runs: [] } });
    if (key === "POST /api/storage/verify") {
      const settings = request.postDataJSON() as Settings;
      this.verifications.push(settings);
      await this.verificationGate;
      if (this.verificationFailure)
        return route.fulfill({
          status: 503,
          json: { error: this.verificationFailure },
        });
      Object.assign(this.state.storage!, settings);
      this.state.target.endpoint = settings.endpoint;
      this.verified(this.verificationOutcome);
      return route.fulfill({
        status: 202,
        json: { storage: this.state.storage },
      });
    }
    if (key === "POST /api/runs") {
      const options = request.postDataJSON() as Options;
      this.runs.push(options);
      await this.runGate;
      if (this.runFailure)
        return route.fulfill({ status: 409, json: { error: this.runFailure } });
      const job: Job = {
        run_id: "mt-browser-fixture",
        status: "running",
        phase: "Create / write",
        message: "Fixture run started.",
        options,
        can_stop: true,
        elapsed_seconds: 2,
      };
      this.state.job = job;
      this.state.metrics = {
        run_id: job.run_id,
        workload_type:
          options.driver === "mock"
            ? "mock"
            : (options.workload ?? "write-verify"),
        is_active: true,
        is_aggregate: false,
        phase: "CREATE",
        samples: [],
        chart_samples: [],
      };
      return route.fulfill({ status: 202, json: { job, message: "Started" } });
    }
    if (key === "POST /api/runs/mt-browser-fixture/stop") {
      this.stops.push("mt-browser-fixture");
      this.state.job!.stop_requested = true;
      return route.fulfill({
        status: 202,
        json: { job: this.state.job, message: "Stop requested" },
      });
    }
    return this.reject(route, `Unexpected API request: ${key}`);
  }

  private async reject(route: Route, message: string) {
    this.unexpected.push(message);
    await route.abort("blockedbyclient");
  }
}

export const test = base.extend<{ dashboard: DashboardAPI }>({
  dashboard: [
    async ({ page }, use) => {
      const api = new DashboardAPI(page);
      const errors: string[] = [];
      page.on("pageerror", (error) => errors.push(error.message));
      await page.context().route("**/*", (route) => api.route(route));
      try {
        await use(api);
      } finally {
        api.releasePending();
        expect(
          api.unexpected,
          "All API traffic must use an explicit fixture",
        ).toEqual([]);
        expect(errors, "The browser must not raise an uncaught error").toEqual(
          [],
        );
      }
    },
    { auto: true },
  ],
});

export { expect };
