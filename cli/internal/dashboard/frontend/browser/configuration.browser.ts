import { test, expect } from "./fixtures";

for (const host of [
  "node;echo unsafe",
  "user name@client-one",
  "https://client-one",
]) {
  test(`rejects invalid client machine ${host}`, async ({
    page,
    dashboard,
  }) => {
    await dashboard.open();
    await page.getByLabel("Client machine 1", { exact: true }).fill(host);
    await expect(
      page.getByRole("button", { name: "Verify connection", exact: true }),
    ).toBeDisabled();
    await expect(
      page.getByRole("combobox", { name: "Maximum objects", exact: true }),
    ).toBeDisabled();
    expect(dashboard.verifications).toEqual([]);
    expect(dashboard.runs).toEqual([]);
  });
}

for (const endpoint of [
  "ftp://s3.example.test",
  "https://user:password@s3.example.test",
  "https://s3.example.test?key=value",
  "https://s3.example.test#fragment",
  "http://s3.example.test/a b",
]) {
  test(`rejects invalid endpoint ${endpoint}`, async ({ page, dashboard }) => {
    await dashboard.open();
    await page
      .getByLabel("S3 endpoint (optional)", { exact: true })
      .fill(endpoint);
    await expect(
      page.getByRole("button", { name: "Verify connection", exact: true }),
    ).toBeDisabled();
    expect(dashboard.verifications).toEqual([]);
  });
}

for (const scheme of ["http", "https"]) {
  test(`accepts ${scheme.toUpperCase()} and submits trimmed storage settings`, async ({
    page,
    dashboard,
  }) => {
    await dashboard.open();
    await page
      .getByLabel("Client machine 1", { exact: true })
      .fill(" user@client-one ");
    await page
      .getByLabel("S3 endpoint (optional)", { exact: true })
      .fill(` ${scheme}://s3.example.test:8333 `);
    await page
      .getByRole("button", { name: "Verify connection", exact: true })
      .click();
    await expect(
      page.getByRole("combobox", { name: "Maximum objects", exact: true }),
    ).toBeEnabled();
    expect(dashboard.verifications).toEqual([
      {
        hosts: ["user@client-one"],
        endpoint: `${scheme}://s3.example.test:8333`,
      },
    ]);
    expect(dashboard.runs).toEqual([]);
  });
}

test("requires a client machine and respects duplicate and server host limits", async ({
  page,
  dashboard,
}) => {
  dashboard.state.storage!.max_hosts = 2;
  await dashboard.open();
  const first = page.getByLabel("Client machine 1", { exact: true });
  const verify = page.getByRole("button", {
    name: "Verify connection",
    exact: true,
  });
  await expect(
    page.getByRole("button", { name: "Remove client machine 1", exact: true }),
  ).toBeDisabled();
  await first.fill("");
  await verify.click();
  await expect(page.getByRole("alert")).toContainText(
    "Add at least one client machine.",
  );
  await first.fill("client-one");
  await page.getByRole("button", { name: "Add machine", exact: true }).click();
  await expect(
    page.getByRole("button", { name: "Add machine", exact: true }),
  ).toBeDisabled();
  await page
    .getByLabel("Client machine 2", { exact: true })
    .fill("root@CLIENT-ONE");
  await expect(
    page.getByText("This machine is already listed.", { exact: true }),
  ).toBeVisible();
  await expect(verify).toBeDisabled();
  await page
    .getByRole("button", { name: "Remove client machine 2", exact: true })
    .click();
  await expect(verify).toBeEnabled();
  expect(dashboard.verifications).toEqual([]);
});

test("locks during verification and requires reverification after edits without losing them to polling", async ({
  page,
  dashboard,
}) => {
  await dashboard.open();
  const count = page.getByRole("combobox", {
    name: "Maximum objects",
    exact: true,
  });
  await expect(count).toBeDisabled();
  const release = dashboard.holdVerification();
  await page
    .getByRole("button", { name: "Verify connection", exact: true })
    .click();
  await expect(
    page.getByRole("button", { name: "Verifying…", exact: true }),
  ).toBeDisabled();
  await expect(
    page.getByLabel("Client machine 1", { exact: true }),
  ).toBeDisabled();
  expect(dashboard.verifications).toHaveLength(1);
  release();
  await expect(count).toBeEnabled();
  await page.getByLabel("Client machine 1", { exact: true }).fill("client-two");
  await page
    .getByLabel("S3 endpoint (optional)", { exact: true })
    .fill("http://new-s3.example.test:8333");
  await expect(count).toBeDisabled();
  await expect(
    page.getByText("Settings changed. Verify to apply them.", { exact: true }),
  ).toBeVisible();
  const reads = dashboard.stateReads;
  await expect.poll(() => dashboard.stateReads).toBeGreaterThan(reads);
  await expect(
    page.getByLabel("Client machine 1", { exact: true }),
  ).toHaveValue("client-two");
  await expect(
    page.getByLabel("S3 endpoint (optional)", { exact: true }),
  ).toHaveValue("http://new-s3.example.test:8333");
  await page
    .getByRole("button", { name: "Verify connection", exact: true })
    .click();
  await expect(count).toBeEnabled();
  expect(dashboard.verifications).toHaveLength(2);
  expect(dashboard.verifications[1]).toEqual({
    hosts: ["client-two"],
    endpoint: "http://new-s3.example.test:8333",
  });
});

test("keeps configuration locked after an accepted verification until polling reports completion", async ({
  page,
  dashboard,
}) => {
  dashboard.verificationOutcome = "running";
  await dashboard.open();
  await page
    .getByRole("button", { name: "Verify connection", exact: true })
    .click();
  await expect(page.getByRole("status")).toContainText(
    "Checking each machine. This can take a few minutes.",
  );
  await expect(
    page.getByRole("button", { name: "Verifying…", exact: true }),
  ).toBeDisabled();
  await expect(
    page.getByLabel("Client machine 1", { exact: true }),
  ).toBeDisabled();
  const count = page.getByRole("combobox", {
    name: "Maximum objects",
    exact: true,
  });
  await expect(count).toBeDisabled();
  dashboard.verified();
  await expect(count).toBeEnabled();
  await expect(
    page.getByRole("button", { name: "Verify connection", exact: true }),
  ).toBeEnabled();
  expect(dashboard.verifications).toHaveLength(1);
  expect(dashboard.runs).toEqual([]);
});

test("shows a verification request error and retries the same settings", async ({
  page,
  dashboard,
}) => {
  dashboard.verificationFailure = "Fixture verification unavailable.";
  await dashboard.open();
  await page
    .getByRole("button", { name: "Verify connection", exact: true })
    .click();
  await expect(page.getByRole("alert")).toContainText(
    dashboard.verificationFailure,
  );
  await expect(
    page.getByRole("combobox", { name: "Maximum objects", exact: true }),
  ).toBeDisabled();
  dashboard.verificationFailure = "";
  await page
    .getByRole("button", { name: "Verify connection", exact: true })
    .click();
  await expect(
    page.getByRole("combobox", { name: "Maximum objects", exact: true }),
  ).toBeEnabled();
  expect(dashboard.verifications).toHaveLength(2);
  expect(dashboard.verifications[1]).toEqual(dashboard.verifications[0]);
});

test("keeps failed client verification locked until a successful retry", async ({
  page,
  dashboard,
}) => {
  dashboard.verificationOutcome = "failed";
  await dashboard.open();
  await page
    .getByRole("button", { name: "Verify connection", exact: true })
    .click();
  await expect(
    page.getByText("Client verification failed.", { exact: true }),
  ).toBeVisible();
  await expect(
    page.getByRole("combobox", { name: "Maximum objects", exact: true }),
  ).toBeDisabled();
  await page.getByRole("radio", { name: "Mock driver", exact: true }).check();
  await expect(
    page.getByRole("combobox", { name: "Maximum objects", exact: true }),
  ).toBeDisabled();
  dashboard.verificationOutcome = "passed";
  await page
    .getByRole("button", { name: "Verify connection", exact: true })
    .click();
  await expect(
    page.getByRole("combobox", { name: "Maximum objects", exact: true }),
  ).toBeEnabled();
});

test("uses the server's guided choices and expert limits", async ({
  page,
  dashboard,
}) => {
  dashboard.verified();
  const limits = dashboard.state.limits!;
  limits.guided.object_counts = [25, 100];
  limits.guided.threads = [1, 3];
  limits.expert.object_count.max = 12;
  await dashboard.open();
  await expect(
    page
      .getByRole("combobox", { name: "Maximum objects", exact: true })
      .getByRole("option"),
  ).toHaveText(["25", "100"]);
  await expect(
    page
      .getByRole("combobox", { name: "Parallel threads", exact: true })
      .getByRole("option"),
  ).toHaveText(["1", "3"]);
  await page
    .getByRole("radiogroup", { name: "Display mode" })
    .getByText("Expert", { exact: true })
    .click();
  const count = page.getByRole("spinbutton", { name: /^Maximum objects/ });
  await expect(count).toHaveAttribute("max", "12");
  await count.fill("13");
  await expect(
    page.getByRole("button", { name: "Review run", exact: true }),
  ).toBeDisabled();
  await count.fill("12");
  await expect(
    page.getByRole("button", { name: "Review run", exact: true }),
  ).toBeEnabled();
});

for (const field of [
  { label: /^Maximum objects/, value: "0" },
  { label: /^Maximum objects/, value: "1.5" },
  { label: /^Maximum objects/, value: "1e3" },
  { label: /^Maximum objects/, value: "" },
  { label: /^Parallel threads/, value: "65" },
  { label: /^Safety time limit/, value: "9" },
  { label: /^Object size amount$/, value: "0" },
]) {
  test(`blocks invalid expert ${field.label.source} = ${field.value || "blank"}`, async ({
    page,
    dashboard,
  }) => {
    dashboard.verified();
    await dashboard.open();
    await page
      .getByRole("radiogroup", { name: "Display mode" })
      .getByText("Expert", { exact: true })
      .click();
    await page.getByRole("spinbutton", { name: field.label }).fill(field.value);
    await expect(
      page.getByRole("button", { name: "Review run", exact: true }),
    ).toBeDisabled();
    expect(dashboard.runs).toEqual([]);
  });
}

test("accepts exactly the total-data limit and blocks one object above it", async ({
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
    .getByRole("spinbutton", { name: "Object size amount", exact: true })
    .fill("1");
  await page
    .getByRole("combobox", { name: "Object size unit", exact: true })
    .selectOption("GiB");
  await expect(
    page.getByRole("button", { name: "Review run", exact: true }),
  ).toBeEnabled();
  await page.getByRole("spinbutton", { name: /^Maximum objects/ }).fill("101");
  await expect(
    page.getByText(/Objects × size must not exceed 100GiB/),
  ).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Review run", exact: true }),
  ).toBeDisabled();
  expect(dashboard.runs).toEqual([]);
});
