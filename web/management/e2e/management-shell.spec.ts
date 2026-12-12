import { expect, test, type Locator, type Page, type TestInfo } from "@playwright/test";
import { authenticate } from "./helpers/auth";

const sidebarStorageKey = "p2pstream:management-sidebar-collapsed";
const themeStorageKey = "p2pstream:management-theme";

const navigationGroups = [
  { label: "Observe", destinations: ["Overview", "Monitor"] },
  {
    label: "Configure",
    destinations: ["Proxy", "Agents", "Traffic Policy", "Templates", "TLS"],
  },
  { label: "System", destinations: ["Environments", "API Tokens", "Management TLS"] },
] as const;

const allNavigationDestinations = navigationGroups.flatMap((group) => [...group.destinations]);

async function openAuthenticatedShell(
  page: Page,
  testInfo: TestInfo,
  options: { waitForEnvironmentSelect?: boolean } = {},
) {
  const baseURL = testInfo.project.use.baseURL as string;
  await authenticate(page, baseURL, options);
}

function managementSidebar(page: Page): Locator {
  return page.getByRole("complementary", { name: "Management navigation" });
}

test("groups desktop navigation and reflects nested active and breadcrumb state", async ({ page }, testInfo) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await openAuthenticatedShell(page, testInfo);

  const sidebar = managementSidebar(page);
  await expect(sidebar).toBeVisible();

  const environmentSelect = page.getByTestId("environment-select");
  await expect(environmentSelect.getByText("Local", { exact: true })).toBeVisible();
  await expect(environmentSelect.getByRole("combobox")).toHaveCount(0);

  const groups = sidebar.locator(".app-sidebar__group");
  await expect(groups).toHaveCount(navigationGroups.length);

  for (const [index, expectedGroup] of navigationGroups.entries()) {
    const group = groups.nth(index);
    await expect(group.getByRole("heading", { name: expectedGroup.label, exact: true })).toBeVisible();
    for (const destination of expectedGroup.destinations) {
      await expect(group.getByRole("link", { name: destination, exact: true })).toBeVisible();
    }
  }

  const overviewLink = sidebar.getByRole("link", { name: "Overview", exact: true });
  await expect(overviewLink).toHaveAttribute("aria-current", "page");
  await expect(overviewLink).toHaveClass(/app-sidebar__link--active/);

  await sidebar.getByRole("link", { name: "Proxy", exact: true }).click();
  await expect(page).toHaveURL(/#\/proxy\/sites$/);
  const proxySections = page.getByRole("navigation", { name: "Proxy configuration sections" });
  await expect(proxySections.getByRole("link", { name: /^Sites/ })).toHaveAttribute("aria-current", "page");
  await proxySections.getByRole("link", { name: /^Public Listeners/ }).click();
  await expect(page).toHaveURL(/#\/proxy\/listeners$/);

  const proxyLink = sidebar.getByRole("link", { name: "Proxy", exact: true });
  await expect(proxyLink).toHaveClass(/app-sidebar__link--active/);
  await expect(proxyLink).toHaveAttribute("aria-current", "location");
  await expect(proxySections.getByRole("link", { name: /^Public Listeners/ })).toHaveAttribute("aria-current", "page");

  const breadcrumb = page.getByRole("navigation", { name: "Breadcrumb" });
  await expect(breadcrumb).toBeVisible();
  await expect(breadcrumb.getByText("Configure", { exact: true })).toBeVisible();
  await expect(breadcrumb.getByRole("link", { name: "Proxy", exact: true })).toBeVisible();
  await expect(breadcrumb.getByText("Listeners", { exact: true })).toHaveAttribute("aria-current", "page");
});

test("persists the desktop sidebar collapse preference across reloads", async ({ page }, testInfo) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await openAuthenticatedShell(page, testInfo);

  const sidebar = managementSidebar(page);
  await page.getByRole("button", { name: "Collapse navigation" }).click();
  await expect(sidebar).toHaveClass(/app-sidebar--collapsed/);
  await expect(page.getByRole("button", { name: "Expand navigation" })).toBeVisible();
  await expect.poll(() => page.evaluate((key) => localStorage.getItem(key), sidebarStorageKey)).toBe("true");

  await page.reload();
  await expect(page.getByTestId("environment-select-compact")).toBeVisible();
  await expect(managementSidebar(page)).toHaveClass(/app-sidebar--collapsed/);
  await expect(page.getByRole("button", { name: "Expand navigation" })).toBeVisible();

  await page.getByRole("button", { name: "Expand navigation" }).click();
  await expect(managementSidebar(page)).not.toHaveClass(/app-sidebar--collapsed/);
  await expect.poll(() => page.evaluate((key) => localStorage.getItem(key), sidebarStorageKey)).toBe("false");

  await page.reload();
  await expect(page.getByTestId("environment-select")).toBeVisible();
  await expect(page.getByRole("button", { name: "Collapse navigation" })).toBeVisible();
  await expect(managementSidebar(page)).not.toHaveClass(/app-sidebar--collapsed/);
});

test("pins sidebar controls while only its navigation scrolls", async ({ page }, testInfo) => {
  const viewportHeight = 340;
  await page.setViewportSize({ width: 1280, height: viewportHeight });
  await openAuthenticatedShell(page, testInfo);

  const sidebar = managementSidebar(page);
  const navigation = sidebar.locator(".app-sidebar__nav");
  const collapseButton = sidebar.getByRole("button", { name: "Collapse navigation" });

  await expect(sidebar).toBeVisible();
  await expect(collapseButton).toBeVisible();
  await expect
    .poll(async () =>
      navigation.evaluate((element) => ({
        clientHeight: element.clientHeight,
        overflowY: getComputedStyle(element).overflowY,
        scrollHeight: element.scrollHeight,
      })),
    )
    .toMatchObject({ overflowY: "auto" });

  const navigationMetrics = await navigation.evaluate((element) => ({
    clientHeight: element.clientHeight,
    scrollHeight: element.scrollHeight,
  }));
  expect(navigationMetrics.scrollHeight).toBeGreaterThan(navigationMetrics.clientHeight);

  const sidebarBox = await sidebar.boundingBox();
  const collapseBox = await collapseButton.boundingBox();
  expect(sidebarBox?.y).toBe(0);
  expect(sidebarBox?.height).toBeLessThanOrEqual(viewportHeight);
  expect((collapseBox?.y ?? viewportHeight) + (collapseBox?.height ?? 1)).toBeLessThanOrEqual(viewportHeight);

  await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
  await expect(collapseButton).toBeVisible();
  await expect
    .poll(async () => Math.abs((await sidebar.boundingBox())?.y ?? Number.POSITIVE_INFINITY))
    .toBeLessThanOrEqual(1);
});

test("keeps the tablet rail named and removes unavailable collapse controls", async ({ page }, testInfo) => {
  await page.setViewportSize({ width: 900, height: 900 });
  await openAuthenticatedShell(page, testInfo);

  const sidebar = managementSidebar(page);
  await expect(sidebar).toBeVisible();
  await expect(sidebar.getByRole("link", { name: "Overview", exact: true })).toBeVisible();
  await expect(sidebar.getByRole("link", { name: "Proxy", exact: true })).toHaveAttribute("aria-label", "Proxy");
  await expect(page.getByRole("button", { name: "Collapse navigation" })).toBeHidden();
  await expect(page.getByRole("button", { name: "Expand navigation" })).toBeHidden();
  await expect(page.getByTestId("environment-select-compact")).toBeVisible();
});

test("opens complete mobile navigation, restores focus, and closes after navigation", async ({ page }, testInfo) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await openAuthenticatedShell(page, testInfo, { waitForEnvironmentSelect: false });

  const menuButton = page.getByRole("button", { name: "Open navigation" });
  const sidebar = managementSidebar(page);
  await expect(menuButton).toBeVisible();
  await expect(sidebar).toBeHidden();
  await expect(menuButton).toHaveAttribute("aria-expanded", "false");

  for (const controlName of ["Color theme: System theme", "Refresh dashboard and proxy configuration", "Search pages and actions"]) {
    const controlBox = await page.getByRole("button", { name: controlName, exact: true }).boundingBox();
    expect(controlBox?.width).toBeGreaterThanOrEqual(44);
    expect(controlBox?.height).toBeGreaterThanOrEqual(44);
  }

  await menuButton.click();
  await expect(menuButton).toHaveAttribute("aria-expanded", "true");
  await expect(sidebar).toBeVisible();
  await expect(sidebar.getByTestId("environment-select")).toBeVisible();
  await expect(sidebar.getByRole("link", { name: "p2pstream overview" })).toBeFocused();
  await expect(sidebar.getByTestId("environment-select").getByText("Local", { exact: true })).toBeVisible();

  for (const destination of allNavigationDestinations) {
    await expect(sidebar.getByRole("link", { name: destination, exact: true })).toBeVisible();
  }

  await page.keyboard.press("Shift+Tab");
  await expect(sidebar.getByRole("button", { name: "Account menu for admin" })).toBeFocused();
  await page.keyboard.press("Tab");
  await expect(sidebar.getByRole("link", { name: "p2pstream overview" })).toBeFocused();

  await sidebar.getByRole("button", { name: "Close navigation" }).click();
  await expect(sidebar).toBeHidden();
  await expect(menuButton).toHaveAttribute("aria-expanded", "false");
  await expect(menuButton).toBeFocused();

  await menuButton.click();
  await sidebar.getByRole("link", { name: "Monitor", exact: true }).click();
  await expect(page).toHaveURL(/#\/monitor\/traffic$/);
  await expect(sidebar).toBeHidden();
  await expect(menuButton).toHaveAttribute("aria-expanded", "false");
  await expect(page.locator("#management-main")).toBeFocused();
  await expect(page.locator(".app-header__mobile-title")).toHaveText("Traffic");
});

test("supports and persists system, light, and dark theme modes", async ({ page }, testInfo) => {
  await page.emulateMedia({ colorScheme: "light" });
  await openAuthenticatedShell(page, testInfo);

  const themeToggle = page.getByRole("button", { name: /^Color theme:/ });
  const documentElement = page.locator("html");
  async function chooseTheme(mode: "System" | "Light" | "Dark") {
    await themeToggle.click();
    await page.getByText(`${mode} theme`, { exact: true }).click();
    await expect(themeToggle).toHaveAccessibleName(`Color theme: ${mode} theme`);
    await expect.poll(() => page.evaluate((key) => localStorage.getItem(key), themeStorageKey)).toBe(mode.toLowerCase());
  }

  await expect(themeToggle).toHaveAccessibleName("Color theme: System theme");
  await chooseTheme("Dark");
  await expect(documentElement).toHaveClass(/dark/);

  await page.reload();
  await expect(themeToggle).toHaveAccessibleName("Color theme: Dark theme");
  await expect(documentElement).toHaveClass(/dark/);
  await chooseTheme("Light");
  await expect(documentElement).not.toHaveClass(/dark/);

  await page.reload();
  await expect(themeToggle).toHaveAccessibleName("Color theme: Light theme");
  await expect(documentElement).not.toHaveClass(/dark/);

  await page.emulateMedia({ colorScheme: "dark" });
  await chooseTheme("System");
  await expect(documentElement).toHaveClass(/dark/);

  await page.reload();
  await expect(themeToggle).toHaveAccessibleName("Color theme: System theme");
  await expect(documentElement).toHaveClass(/dark/);

  await page.emulateMedia({ colorScheme: "light" });
  await expect(documentElement).not.toHaveClass(/dark/);
});
