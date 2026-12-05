import { test, expect, type Page } from "@playwright/test";

async function quickCheck(page: Page, name = "Guided smoke check") {
  await page.getByRole("button", { name: "New run", exact: true }).click();
  await page.getByRole("button", { name: /^Quick check/ }).click();
  await expect(
    page.getByRole("button", { name: "Continue", exact: true }),
  ).toBeDisabled();
  await page
    .getByRole("button", { name: "Verify connection", exact: true })
    .click();
  await page.clock.runFor(1200);
  await expect(
    page.getByText("Connection verified", { exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Continue", exact: true }).click();
  await page.getByRole("textbox", { name: "Run name", exact: true }).fill(name);
  await expect(
    page.getByRole("textbox", {
      name: "Concurrent requests per client",
      exact: true,
    }),
  ).toHaveCount(0);
  await page.getByRole("button", { name: "Review run", exact: true }).click();
  await page.getByRole("button", { name: "Start run", exact: true }).click();
}

test("guided setup, phase following, completion, export, and saved history", async ({
  page,
}) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  const external: string[] = [];
  page.on("request", (r) => {
    if (
      !r.url().startsWith("http://127.0.0.1:4173") &&
      !r.url().startsWith("data:")
    )
      external.push(r.url());
  });
  await page.clock.install();
  await page.goto("/");
  await quickCheck(page);
  await expect(
    page.getByRole("heading", { name: "Guided smoke check", exact: true }),
  ).toBeVisible();
  await page.clock.runFor(10000);
  await expect(page.locator(".run-status.running")).toBeVisible();
  await expect(page.locator("canvas")).toHaveCount(3);
  await expect(
    page.getByRole("button", { name: "Follow current phase", exact: true }),
  ).toHaveAttribute("aria-pressed", "true");
  await page
    .getByRole("button", { name: "Prepare Complete", exact: true })
    .click();
  await expect(
    page.getByRole("complementary", { name: "Selected phase summary" }),
  ).toContainText("This phase has no operation-rate measurements.");
  await expect(page.locator(".counter-row")).toHaveCount(0);
  await expect(
    page.getByRole("button", { name: "Follow current phase", exact: true }),
  ).toHaveAttribute("aria-pressed", "false");
  await page
    .getByRole("button", { name: "Follow current phase", exact: true })
    .click();
  await expect(
    page.getByRole("heading", { name: "Write performance", exact: true }),
  ).toBeVisible();
  await page.clock.runFor(40000);
  await expect(page.locator(".run-status.completed")).toBeVisible();
  await page
    .getByRole("button", { name: "Verify Complete", exact: true })
    .click();
  await expect(
    page.getByRole("complementary", { name: "Selected phase summary" }),
  ).toContainText("100");
  const downloaded = page.waitForEvent("download");
  await page.getByRole("button", { name: "Export CSV", exact: true }).click();
  const download = await downloaded;
  expect(download.suggestedFilename()).toBe("Guided-smoke-check-simulated.csv");
  const fs = await import("node:fs/promises");
  const csv = await fs.readFile((await download.path())!, "utf8");
  expect(csv).toContain("simulated,phase");
  expect(csv).toContain("true,Verify");
  await page.reload();
  await expect(
    page.getByRole("button", { name: "Guided smoke check", exact: true }),
  ).toBeVisible();
  expect(external).toEqual([]);
  expect(errors).toEqual([]);
});

test("failed simulated verification can be corrected; advanced settings validate before review", async ({
  page,
}) => {
  await page.clock.install();
  await page.goto("/");
  await page.getByRole("button", { name: "New run", exact: true }).click();
  await page.getByRole("button", { name: /^Quick check/ }).click();
  await page
    .getByRole("button", { name: "Edit connection", exact: false })
    .click();
  await page
    .getByRole("textbox", { name: "Client machines", exact: true })
    .fill("offline-client");
  await page
    .getByRole("button", { name: "Verify connection", exact: true })
    .click();
  await page.clock.runFor(1200);
  await expect(page.getByRole("alert")).toContainText("unreachable");
  await expect(
    page.getByRole("button", { name: "Continue", exact: true }),
  ).toBeDisabled();
  await page
    .getByRole("textbox", { name: "Client machines", exact: true })
    .fill("client-01, client-02");
  await page
    .getByRole("button", { name: "Verify connection", exact: true })
    .click();
  await page.clock.runFor(1200);
  await page.getByRole("button", { name: "Continue", exact: true }).click();
  await page.getByRole("button", { name: /Advanced settings/ }).click();
  await page
    .getByRole("textbox", { name: "Number of objects", exact: true })
    .fill("100000");
  await page
    .getByRole("combobox", { name: "Unit", exact: true })
    .selectOption("MiB");
  await page
    .getByRole("textbox", { name: "Object size", exact: true })
    .fill("16");
  await page.getByRole("button", { name: "Review run", exact: true }).click();
  await expect(
    page.getByText("Keep total test data at or below 100 GiB."),
  ).toBeVisible();
  await page
    .getByRole("textbox", { name: "Number of objects", exact: true })
    .fill("250");
  await page.getByRole("button", { name: "Review run", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Review your benchmark", exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Back", exact: true }).click();
  await page.getByRole("button", { name: "Change test", exact: true }).click();
  await page.getByRole("button", { name: /^Read performance/ }).click();
  await expect(
    page.getByRole("button", { name: "Continue", exact: true }),
  ).toBeDisabled();
});

test("stop retains partial results; rerun requires new verification", async ({
  page,
}) => {
  await page.clock.install();
  await page.goto("/");
  await quickCheck(page, "Stopped simulation");
  await page.clock.runFor(8000);
  await page.getByRole("button", { name: "Stop run", exact: true }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("button", { name: "Stop run", exact: true }).click();
  await expect(page.locator(".run-status.stopped")).toBeVisible();
  await expect(
    page.getByText("Run stopped early", { exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Edit & rerun", exact: true }).click();
  await expect(
    page.getByRole("button", { name: "Start run", exact: true }),
  ).toBeDisabled();
  await expect(
    page.getByText("Verify this connection first", { exact: true }),
  ).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await page.reload();
  await page
    .getByRole("button", { name: "Open Stopped simulation", exact: true })
    .click();
  await expect(page.locator(".run-status.stopped")).toBeVisible();
});

test("reloading an active simulation marks it stopped and preserves samples", async ({
  page,
}) => {
  await page.clock.install();
  await page.goto("/");
  await quickCheck(page, "Reloaded simulation");
  await page.clock.runFor(9000);
  await page.reload();
  await page
    .getByRole("button", { name: "Open Reloaded simulation", exact: true })
    .click();
  await expect(
    page.getByText("Run stopped on page reload", { exact: true }),
  ).toBeVisible();
  await expect(page.locator("canvas")).toHaveCount(3);
  const saved = await page.evaluate(() =>
    JSON.parse(localStorage.getItem("spt-guided-preview-runs-v1")!),
  );
  expect(saved[0].status).toBe("stopped");
  expect(saved[0].elapsed).toBeGreaterThan(0);
});

test("compare matching runs flags regression; mismatched runs remain not comparable", async ({
  page,
}) => {
  await page.goto("/");
  await page
    .getByRole("checkbox", {
      name: "Compare Write & verify baseline",
      exact: true,
    })
    .check();
  await page
    .getByRole("checkbox", {
      name: "Compare Write & verify follow-up",
      exact: true,
    })
    .check();
  await page
    .getByRole("region", { name: "Selected runs" })
    .getByRole("button", { name: "Compare runs", exact: true })
    .click();
  await expect(
    page.getByRole("heading", { name: "Compare runs", exact: true }),
  ).toBeVisible();
  const comparison = page.getByRole("table", { name: "Comparison results" });
  await expect(comparison).toContainText("Regressed");
  await expect(comparison).toContainText("-18.2%");
  await page
    .getByRole("combobox", { name: "Baseline run", exact: true })
    .selectOption("example-followup");
  await expect(comparison).toContainText("Improved");
  const exported = page.waitForEvent("download");
  await page
    .getByRole("button", { name: "Export comparison", exact: true })
    .click();
  expect((await exported).suggestedFilename()).toBe(
    "run-comparison-simulated.csv",
  );
  await page.getByRole("button", { name: "All runs", exact: true }).click();
  await page
    .getByRole("checkbox", { name: "Compare Read throughput", exact: true })
    .check();
  await page
    .getByRole("region", { name: "Selected runs" })
    .getByRole("button", { name: "Compare runs", exact: true })
    .click();
  await expect(
    page.getByText("Some settings differ:", { exact: false }),
  ).toBeVisible();
  await expect(
    page.getByRole("table", { name: "Comparison results" }),
  ).toContainText("Not comparable");
});

test("failure and missing-client examples preserve unavailable values and actionable context", async ({
  page,
}) => {
  await page.goto("/");
  await page
    .getByRole("button", { name: "Open Integrity failure", exact: true })
    .click();
  await expect(
    page.getByText("1 corrupt object found", { exact: true }),
  ).toBeVisible();
  await page
    .getByRole("button", { name: "Verify Integrity failed", exact: true })
    .click();
  await expect(
    page.getByRole("complementary", { name: "Selected phase summary" }),
  ).toContainText("9,999");
  await page.getByRole("tab", { name: "Logs", exact: true }).click();
  await page
    .getByRole("combobox", { name: "Filter log level", exact: true })
    .selectOption("ERROR");
  await expect(page.locator(".log-list")).toContainText(
    "1 object failed the integrity check",
  );
  await page.getByRole("button", { name: "All runs", exact: true }).click();
  await page
    .getByRole("button", { name: "Open Client stopped reporting", exact: true })
    .click();
  await page.getByRole("tab", { name: /^Clients/ }).click();
  const row = page.getByRole("row").filter({ hasText: "client-02" });
  await expect(row).toContainText("Unavailable");
  await expect(row).toContainText("—");
  await row
    .getByRole("button", { name: "Inspect client-02", exact: true })
    .click();
  await expect(page.getByRole("dialog")).toContainText("unavailable, not zero");
});

test("light theme, readable desktop charts, mobile layout, and keyboard dialogs", async ({
  page,
}) => {
  await page.goto("/");
  await expect(page.locator("html")).toHaveAttribute(
    "data-mantine-color-scheme",
    "light",
  );
  await expect(page.getByText("UI preview", { exact: true })).toHaveCount(0);
  await expect(
    page.getByRole("button", { name: "Sample environment", exact: true }),
  ).toHaveCount(0);
  await expect(
    page.getByRole("button", { name: "Help with benchmarks", exact: true }),
  ).toHaveCount(0);
  await page.screenshot({
    path: "/tmp/spt-gui-preview-home.png",
    fullPage: true,
  });
  await page
    .getByRole("button", { name: "Open Write & verify baseline", exact: true })
    .click();
  await expect(page.locator("canvas")).toHaveCount(3);
  await expect(
    page.getByText("Nothing is connected to storage.", { exact: false }),
  ).toHaveCount(0);
  const third = await page.locator("canvas").nth(2).boundingBox();
  expect(third!.y + third!.height).toBeLessThanOrEqual(1000);
  await page.screenshot({ path: "/tmp/spt-gui-preview-run.png" });
  await page.getByRole("tab", { name: "Overview", exact: true }).focus();
  await page.keyboard.press("ArrowRight");
  await expect(page.getByRole("tab", { name: /^Clients/ })).toHaveAttribute(
    "aria-selected",
    "true",
  );
  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByRole("tab", { name: "Overview", exact: true }).click();
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= window.innerWidth,
    ),
  ).toBe(true);
  await page.screenshot({
    path: "/tmp/spt-gui-preview-mobile.png",
    fullPage: true,
  });
  await page.getByRole("button", { name: "All runs", exact: true }).click();
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= window.innerWidth,
    ),
  ).toBe(true);
  await page.getByRole("button", { name: "New run", exact: true }).click();
  await page.getByRole("button", { name: /^Quick check/ }).waitFor();
  await page.screenshot({ path: "/tmp/spt-gui-preview-setup-mobile.png" });
  await expect(
    page.getByRole("button", { name: "Cancel", exact: true }),
  ).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(
    page.getByRole("button", { name: "New run", exact: true }),
  ).toBeFocused();
});

test("safety timeout ends the simulation with a partial outcome", async ({
  page,
}) => {
  await page.clock.install();
  await page.goto("/");
  await page.getByRole("button", { name: "New run", exact: true }).click();
  await page.getByRole("button", { name: /^Quick check/ }).click();
  await page
    .getByRole("button", { name: "Verify connection", exact: true })
    .click();
  await page.clock.runFor(1200);
  await page.getByRole("button", { name: "Continue", exact: true }).click();
  await page.getByRole("button", { name: /Advanced settings/ }).click();
  await page
    .getByRole("textbox", {
      name: "Safety time limit (seconds)",
      exact: true,
    })
    .fill("10");
  await page.getByRole("button", { name: "Review run", exact: true }).click();
  await page.getByRole("button", { name: "Start run", exact: true }).click();
  await page.clock.runFor(10000);
  await expect(
    page.getByText("Safety time limit reached", { exact: true }),
  ).toBeVisible();
  await expect(page.locator(".run-status.stopped")).toBeVisible();
});
