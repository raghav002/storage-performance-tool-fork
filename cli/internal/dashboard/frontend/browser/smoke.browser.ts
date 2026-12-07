import { test, expect } from "./fixtures";

test("loads the real dashboard with an isolated API", async ({
  page,
  dashboard,
}) => {
  await dashboard.open();
  await expect(
    page.getByText("SPT browser fixture", { exact: true }),
  ).toBeVisible();
  await expect(
    page.getByLabel("Client machine 1", { exact: true }),
  ).toHaveValue("client-one");
  expect(dashboard.verifications).toEqual([]);
  expect(dashboard.runs).toEqual([]);
});
