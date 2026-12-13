import { expect, test, type Page } from "@playwright/test";

// The real Agents views mounted with a read-only fake client covering mixed
// fleet, activity, and rollout states. Nothing reaches a management server.
test.beforeEach(async ({ page }, testInfo) => {
  test.skip(testInfo.project.name !== "vite-direct", "The isolated view fixture uses Vite source modules.");
  await page.route("**/p2pstream.v1.AgentManagementService/**", (route) => route.abort());
});

async function expectNoPageOverflow(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1)).toBe(true);
}

for (const theme of ["light", "dark"] as const) {
  test(`agents pages share one header and surface the next action (${theme})`, async ({ page }, testInfo) => {
    const errors: string[] = [];
    page.on("pageerror", (error) => errors.push(error.message));
    await page.goto(`/e2e/fixtures/agents-pages.html?theme=${theme}#/agent`);
    await expect(page.getByRole("heading", { level: 1, name: "Agents", exact: true })).toBeVisible();
    await expect(page.getByText("1 enabled agent offline", { exact: true })).toBeVisible();
    await expect(page.getByText("1 enabled agent is offline")).toBeVisible();
    await page.getByRole("button", { name: "Show offline agents", exact: true }).click();
    await expect(page.getByTestId("agent-row-edge-ams-02")).toBeVisible();
    await expect(page.getByTestId("agent-row-edge-fra-01")).toHaveCount(0);
    await page.screenshot({ path: testInfo.outputPath(`fleet-${theme}.png`), fullPage: true });

    await page.getByRole("navigation", { name: "Agents sections" }).getByRole("link", { name: "Activity", exact: true }).click();
    await expect(page).toHaveURL(/#\/agent\/activity$/);
    await expect(page.getByText("Latest disconnect:")).toBeVisible();
    await page.getByRole("button", { name: "Inspect availability", exact: true }).click();
    await expect(page).toHaveURL(/#\/agent\/activity\?agent=edge-ams-02$/);
    await expect(page.getByText("Investigating")).toBeVisible();
    await expect(page.getByRole("heading", { name: "Availability history", exact: true })).toBeVisible();
    await page.screenshot({ path: testInfo.outputPath(`activity-${theme}.png`), fullPage: true });

    await page.getByRole("navigation", { name: "Agents sections" }).getByRole("link", { name: "Updates", exact: true }).click();
    await expect(page).toHaveURL(/#\/agent\/updates$/);
    await expect(page.getByText("Amsterdam canary needs recovery")).toBeVisible();
    await page.getByRole("button", { name: "Review recovery", exact: true }).click();
    await expect(page.getByRole("heading", { name: "Amsterdam canary", exact: true })).toBeFocused();
    await expect(page.getByRole("button", { name: "Recover agents", exact: true })).toBeVisible();
    await expect(page.getByRole("button", { name: "Enable managed updates", exact: true })).toBeVisible();
    await page.screenshot({ path: testInfo.outputPath(`updates-${theme}.png`), fullPage: true });
    expect(errors).toEqual([]);
  });
}

test("agents pages fit a phone viewport without horizontal page scroll", async ({ page }, testInfo) => {
  await page.setViewportSize({ width: 390, height: 844 });
  for (const path of ["#/agent", "#/agent/activity?agent=edge-ams-02", "#/agent/updates"]) {
    await page.goto(`/e2e/fixtures/agents-pages.html${path}`);
    await expect(page.getByRole("heading", { level: 1, name: "Agents", exact: true })).toBeVisible();
    await expect(page.getByRole("navigation", { name: "Agents sections" }).locator('[aria-current="page"]')).toHaveCount(1);
    await page.waitForTimeout(150);
    await expectNoPageOverflow(page);
    await page.screenshot({ path: testInfo.outputPath(`mobile-${path.replace(/\W+/g, "-")}.png`), fullPage: true });
  }
});

test("updates explains an empty campaign history with the next safe step", async ({ page }) => {
  await page.goto("/e2e/fixtures/agents-pages.html?updates=empty#/agent/updates");
  await expect(page.getByText("No managed update campaigns yet")).toBeVisible();
  await expect(page.getByRole("button", { name: "Plan rollout" })).toBeEnabled();
  await expect(page.getByText(/managed agents? (is|are) not on v0\.1\.53/)).toBeVisible();
});
