import type { Page } from "@playwright/test";
import type { Row } from "../src/types";
import { test, expect, type DashboardAPI } from "./fixtures";

async function review(page: Page) {
  await page.getByRole("button", { name: "Review run", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Review your run", exact: true }),
  ).toBeVisible();
}

async function start(page: Page, dashboard: DashboardAPI) {
  dashboard.verified();
  await dashboard.open();
  await review(page);
  await page.getByRole("button", { name: "Start run", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Run in progress", exact: true }),
  ).toBeVisible();
}

for (const workload of [
  { label: "S3 write + verify", extra: {} },
  { label: "S3 write", extra: { workload: "write" } },
  { label: "Mock driver", extra: { driver: "mock", workload: "mock" } },
]) {
  test(`reviews, edits, and submits exact guided ${workload.label} settings`, async ({
    page,
    dashboard,
  }) => {
    dashboard.verified();
    await dashboard.open();
    await page
      .getByRole("radio", { name: workload.label, exact: true })
      .check();
    await page
      .getByRole("combobox", { name: "Maximum objects", exact: true })
      .selectOption("50");
    await page
      .getByRole("combobox", { name: "Object size", exact: true })
      .selectOption("1MiB");
    await page
      .getByRole("combobox", { name: "Parallel threads", exact: true })
      .selectOption("2");
    await page
      .getByRole("combobox", { name: "Safety time limit", exact: true })
      .selectOption("120");
    await review(page);
    expect(dashboard.runs).toEqual([]);
    await expect(page.getByRole("definition")).toHaveText([
      "50",
      "1MiB",
      "2",
      "120s",
    ]);
    await page
      .getByRole("button", { name: "Edit settings", exact: true })
      .click();
    await expect(
      page.getByRole("combobox", { name: "Object size", exact: true }),
    ).toHaveValue("1MiB");
    await page
      .getByRole("combobox", { name: "Maximum objects", exact: true })
      .selectOption("25");
    await review(page);
    await page.getByRole("button", { name: "Start run", exact: true }).click();
    await expect(
      page.getByRole("heading", { name: "Run in progress", exact: true }),
    ).toBeVisible();
    expect(dashboard.runs).toEqual([
      {
        mode: "guided",
        object_count: 25,
        object_size: "1MiB",
        threads: 2,
        max_runtime_seconds: 120,
        ...workload.extra,
      },
    ]);
    expect(dashboard.verifications).toEqual([]);
  });
}

test("mock review needs verified clients but no S3 endpoint or credentials", async ({
  page,
  dashboard,
}) => {
  dashboard.state.storage!.endpoint = "";
  Object.assign(dashboard.state.target, {
    endpoint: "",
    endpoint_label: "",
    bucket: "",
    credentials_configured: false,
  });
  dashboard.verificationOutcome = "clients-only";
  await dashboard.open();
  await page.getByRole("radio", { name: "Mock driver", exact: true }).check();
  const count = page.getByRole("combobox", {
    name: "Maximum objects",
    exact: true,
  });
  await expect(count).toBeDisabled();
  await page
    .getByRole("button", { name: "Verify connection", exact: true })
    .click();
  await expect(count).toBeEnabled();
  await review(page);
  await expect(
    page.getByText("Mock run: no data is written to S3.", { exact: false }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Start run", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Run in progress", exact: true }),
  ).toBeVisible();
  expect(dashboard.verifications).toEqual([
    { hosts: ["client-one"], endpoint: "" },
  ]);
  expect(dashboard.runs).toEqual([
    {
      mode: "guided",
      object_count: 100,
      object_size: "64KiB",
      threads: 1,
      max_runtime_seconds: 60,
      driver: "mock",
      workload: "mock",
    },
  ]);
});

for (const boundary of [
  { name: "minimum", count: 1, threads: 1, seconds: 10 },
  { name: "maximum", count: 100_000, threads: 64, seconds: 3600 },
]) {
  test(`submits valid expert ${boundary.name} values as numbers`, async ({
    page,
    dashboard,
  }) => {
    dashboard.verified();
    await dashboard.open();
    await page
      .getByRole("radiogroup", { name: "Display mode" })
      .getByText("Expert", { exact: true })
      .click();
    await page
      .getByRole("spinbutton", { name: /^Maximum objects/ })
      .fill(String(boundary.count));
    await page
      .getByRole("spinbutton", { name: "Object size amount", exact: true })
      .fill("1");
    await page
      .getByRole("combobox", { name: "Object size unit", exact: true })
      .selectOption("KiB");
    await page
      .getByRole("spinbutton", { name: /^Parallel threads/ })
      .fill(String(boundary.threads));
    await page
      .getByRole("spinbutton", { name: /^Safety time limit/ })
      .fill(String(boundary.seconds));
    await review(page);
    await page.getByRole("button", { name: "Start run", exact: true }).click();
    await expect(
      page.getByRole("heading", { name: "Run in progress", exact: true }),
    ).toBeVisible();
    expect(dashboard.runs).toEqual([
      {
        mode: "expert",
        object_count: boundary.count,
        object_size: "1KiB",
        threads: boundary.threads,
        max_runtime_seconds: boundary.seconds,
      },
    ]);
  });
}

test("switching modes exits review and keeps each mode's draft separate", async ({
  page,
  dashboard,
}) => {
  dashboard.verified();
  await dashboard.open();
  await page
    .getByRole("combobox", { name: "Maximum objects", exact: true })
    .selectOption("25");
  await review(page);
  const modes = page.getByRole("radiogroup", { name: "Display mode" });
  await modes.getByText("Expert", { exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Review your run", exact: true }),
  ).toHaveCount(0);
  await page.getByRole("spinbutton", { name: /^Maximum objects/ }).fill("123");
  await modes.getByText("Guided", { exact: true }).click();
  await expect(
    page.getByRole("combobox", { name: "Maximum objects", exact: true }),
  ).toHaveValue("25");
  await modes.getByText("Expert", { exact: true }).click();
  await expect(
    page.getByRole("spinbutton", { name: /^Maximum objects/ }),
  ).toHaveValue("123");
  expect(dashboard.runs).toEqual([]);
});

test("keeps reviewed settings after a launch conflict and allows an explicit retry", async ({
  page,
  dashboard,
}) => {
  dashboard.verified();
  dashboard.runFailure = "Fixture launch conflict: another run started.";
  await dashboard.open();
  await page
    .getByRole("combobox", { name: "Maximum objects", exact: true })
    .selectOption("25");
  await review(page);
  await page.getByRole("button", { name: "Start run", exact: true }).click();
  await expect(page.getByRole("alert")).toContainText(dashboard.runFailure);
  await expect(
    page.getByRole("heading", { name: "Review your run", exact: true }),
  ).toBeVisible();
  expect(dashboard.runs).toHaveLength(1);
  dashboard.runFailure = "";
  await page.getByRole("button", { name: "Start run", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Run in progress", exact: true }),
  ).toBeVisible();
  expect(dashboard.runs).toHaveLength(2);
  expect(dashboard.runs[0].object_count).toBe(25);
  expect(dashboard.runs[1]).toEqual(dashboard.runs[0]);
});

test("blocks reviewed launch while disconnected and unlocks after polling recovers", async ({
  page,
  dashboard,
}) => {
  dashboard.verified();
  await dashboard.open();
  await review(page);
  const launch = page.getByRole("button", { name: "Start run", exact: true });
  await expect(launch).toBeEnabled();
  dashboard.stateFailure = true;
  await expect(page.getByRole("alert")).toContainText(
    "Connection unavailable.",
  );
  await expect(launch).toBeDisabled();
  await expect(
    page.getByRole("heading", { name: "Review your run", exact: true }),
  ).toBeVisible();
  expect(dashboard.runs).toEqual([]);
  dashboard.stateFailure = false;
  await expect(page.getByRole("alert")).toHaveCount(0);
  await expect(launch).toBeEnabled();
  expect(dashboard.runs).toEqual([]);
});

test("one verification request survives a rapid double-click and releases after failure", async ({
  page,
  dashboard,
}) => {
  dashboard.verificationFailure = "Fixture verification unavailable.";
  await dashboard.open();
  const release = dashboard.holdVerification();
  await page
    .getByRole("button", { name: "Verify connection", exact: true })
    .dblclick();
  await expect(
    page.getByRole("button", { name: "Verifying…", exact: true }),
  ).toBeDisabled();
  await expect.poll(() => dashboard.verifications.length).toBe(1);
  release();
  await expect(page.getByRole("alert")).toContainText(
    dashboard.verificationFailure,
  );
  dashboard.verificationFailure = "";
  await page
    .getByRole("button", { name: "Verify connection", exact: true })
    .click();
  await expect(
    page.getByRole("combobox", { name: "Maximum objects", exact: true }),
  ).toBeEnabled();
  expect(dashboard.verifications).toHaveLength(2);
});

test("one launch request survives a rapid double-click while its response is pending", async ({
  page,
  dashboard,
}) => {
  dashboard.verified();
  await dashboard.open();
  await review(page);
  const release = dashboard.holdRun();
  await page.getByRole("button", { name: "Start run", exact: true }).dblclick();
  await expect(
    page.getByRole("button", { name: "Starting…", exact: true }),
  ).toBeDisabled();
  await expect(
    page.getByRole("button", { name: "Edit settings", exact: true }),
  ).toBeDisabled();
  await expect.poll(() => dashboard.runs.length).toBe(1);
  release();
  await expect(
    page.getByRole("heading", { name: "Run in progress", exact: true }),
  ).toBeVisible();
  expect(dashboard.runs).toHaveLength(1);
});

test("retains visible measurements during a polling outage and reloads the active run without relaunching", async ({
  page,
  dashboard,
}) => {
  await start(page, dashboard);
  const iops = page.getByRole("article").filter({ hasText: "Write IOPS" });
  await expect(iops).toContainText(/Write IOPS\s*—\s*ops\/s/);
  const first: Row = {
    timestamp: "2026-12-06T12:00:01Z",
    op_type: "CREATE",
    cumulative_ops: 10,
    count_failed: 0,
    interval_iops: 0,
    elapsed_seconds: 1,
  };
  Object.assign(dashboard.state.metrics!, {
    samples: [first],
    chart_samples: [first],
    data_status: "present",
  });
  await expect(page.getByText("1 samples", { exact: true })).toBeVisible();
  await expect(iops).toContainText(/Write IOPS\s*0\s*ops\/s/);
  dashboard.stateFailure = true;
  await expect(page.getByRole("alert")).toContainText(
    "Connection unavailable.",
  );
  await expect(page.getByText("1 samples", { exact: true })).toBeVisible();
  await expect(iops).toContainText(/Write IOPS\s*0\s*ops\/s/);
  const second: Row = {
    ...first,
    timestamp: "2026-12-06T12:00:02Z",
    interval_iops: 12.5,
    cumulative_ops: 20,
    elapsed_seconds: 2,
  };
  Object.assign(dashboard.state.metrics!, {
    samples: [second],
    chart_samples: [first, second],
  });
  dashboard.stateFailure = false;
  await expect(page.getByRole("alert")).toHaveCount(0);
  await expect(page.getByText("2 samples", { exact: true })).toBeVisible();
  await expect(iops).toContainText(/Write IOPS\s*12\.5\s*ops\/s/);
  await page.reload();
  await expect(
    page.getByRole("heading", { name: "Run in progress", exact: true }),
  ).toBeVisible();
  await expect(page.getByText("2 samples", { exact: true })).toBeVisible();
  expect(dashboard.runs).toHaveLength(1);
  dashboard.finish();
  await expect(
    page.getByRole("heading", { name: "Run completed", exact: true }),
  ).toBeVisible();
  await expect(
    page.getByRole("heading", { name: "Storage performance", exact: true }),
  ).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Stop run", exact: true }),
  ).toHaveCount(0);
  await expect(page.getByText("2 samples", { exact: true })).toBeVisible();
});

test("an active run keeps verification and a second launch disabled on the configure screen", async ({
  page,
  dashboard,
}) => {
  await start(page, dashboard);
  await page
    .getByRole("navigation", { name: "Main navigation" })
    .getByRole("button", { name: "Configure run", exact: true })
    .click();
  await expect(
    page.getByText("A run is already in progress.", { exact: false }),
  ).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Verify connection", exact: true }),
  ).toBeDisabled();
  await review(page);
  await expect(
    page.getByRole("button", { name: "Start run", exact: true }),
  ).toBeDisabled();
  expect(dashboard.runs).toHaveLength(1);
  expect(dashboard.verifications).toEqual([]);
});

test("cancels stop without a request, then confirms the specific run and displays its stopped outcome", async ({
  page,
  dashboard,
}) => {
  await start(page, dashboard);
  page.once("dialog", (dialog) => dialog.dismiss());
  await page.getByRole("button", { name: "Stop run", exact: true }).click();
  expect(dashboard.stops).toEqual([]);
  page.once("dialog", (dialog) => dialog.accept());
  await page.getByRole("button", { name: "Stop run", exact: true }).click();
  await expect(
    page.getByRole("button", { name: "Stopping…", exact: true }),
  ).toBeDisabled();
  await expect(
    page.getByRole("heading", { name: "Stopping run…", exact: true }),
  ).toBeVisible();
  expect(dashboard.stops).toEqual(["mt-browser-fixture"]);
  dashboard.finish("stopped");
  await expect(
    page.getByRole("heading", { name: "Run stopped", exact: true }),
  ).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Stopping…", exact: true }),
  ).toHaveCount(0);
  expect(dashboard.runs).toHaveLength(1);
});

test("allows the configure-review-launch workflow at a narrow viewport", async ({
  page,
  dashboard,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  dashboard.verified();
  await dashboard.open();
  const reviewButton = page.getByRole("button", {
    name: "Review run",
    exact: true,
  });
  await reviewButton.scrollIntoViewIfNeeded();
  await expect(reviewButton).toBeInViewport();
  await review(page);
  const launch = page.getByRole("button", { name: "Start run", exact: true });
  await launch.scrollIntoViewIfNeeded();
  await expect(launch).toBeInViewport();
  await launch.click();
  await expect(
    page.getByRole("heading", { name: "Run in progress", exact: true }),
  ).toBeVisible();
  expect(dashboard.runs).toHaveLength(1);
});
