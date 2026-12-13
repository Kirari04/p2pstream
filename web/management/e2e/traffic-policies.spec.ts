import { expect, test } from "@playwright/test";
import { authenticate } from "./helpers/auth";
import { connectRPC } from "./helpers/connect";

test("keeps policy actions close to their section navigation", async ({ page }, testInfo) => {
  const baseURL = testInfo.project.use.baseURL as string;
  await authenticate(page, baseURL);
  await page.goto("/#/policies/rate-limits");

  await expect(page.getByRole("heading", { name: "Traffic Policy", exact: true })).toBeVisible();
  const sections = page.getByRole("navigation", { name: "Traffic policy sections" });
  await expect(sections.getByRole("link", { name: /^Rate Limits/ })).toHaveAttribute("aria-current", "page");
  await expect(page.getByRole("button", { name: "Add Rate-Limit Rule", exact: true })).toHaveCount(1);

  await sections.getByRole("link", { name: /^WAF/ }).click();
  await expect(page).toHaveURL(/#\/policies\/waf$/);
  await expect(page.getByRole("button", { name: "Add WAF Rule", exact: true })).toHaveCount(1);
  await expect(page.getByRole("button", { name: "Add Captcha Provider", exact: true })).toHaveCount(0);
});

test("splits WAF into pages that keep the WAF tab active", async ({ page }, testInfo) => {
  const baseURL = testInfo.project.use.baseURL as string;
  await authenticate(page, baseURL);
  await page.goto("/#/policies/waf");

  const sections = page.getByRole("navigation", { name: "Traffic policy sections" });
  const wafSections = page.getByRole("navigation", { name: "WAF sections" });
  await expect(wafSections.getByRole("link", { name: /^Rules/ })).toHaveAttribute("aria-current", "page");
  await expect(page.getByRole("heading", { name: "WAF rules", exact: true })).toBeVisible();

  await wafSections.getByRole("link", { name: /^Captcha Providers/ }).click();
  await expect(page).toHaveURL(/#\/policies\/waf\/captcha-providers$/);
  await expect(sections.getByRole("link", { name: /^WAF/ })).toHaveAttribute("aria-current", "page");
  await expect(page.getByRole("button", { name: "Add Captcha Provider", exact: true })).toHaveCount(1);
  await expect(page.getByRole("button", { name: "Add WAF Rule", exact: true })).toHaveCount(0);

  await wafSections.getByRole("link", { name: /^GeoIP/ }).click();
  await expect(page).toHaveURL(/#\/policies\/waf\/geoip$/);
  await expect(page.getByRole("heading", { name: "GeoLite2 Country database" })).toBeVisible();

  await wafSections.getByRole("link", { name: /^Trusted Proxies/ }).click();
  await expect(page).toHaveURL(/#\/policies\/waf\/trusted-proxies$/);
  await expect(sections.getByRole("link", { name: /^WAF/ })).toHaveAttribute("aria-current", "page");
  await expect(page.getByRole("heading", { name: "Trusted proxies & CDNs" })).toBeVisible();
  await expect(page.getByRole("navigation", { name: "Breadcrumb" })).toContainText("Trusted Proxies");

  await page.goto("/#/policies/waf/rules");
  await expect(page).toHaveURL(/#\/policies\/waf$/);
  await page.goto("/#/policies/cache/geoip");
  await expect(page).toHaveURL(/#\/policies\/cache$/);
});

test("protects a cache settings draft from refresh and navigation", async ({ page }, testInfo) => {
  const baseURL = testInfo.project.use.baseURL as string;
  await authenticate(page, baseURL);
  await page.goto("/#/policies/cache");

  const diskBudget = page.getByLabel("Disk MiB");
  await diskBudget.fill("2048");
  await diskBudget.press("Tab");
  await expect(page.getByText("Unsaved changes", { exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Discard changes" })).toBeVisible();

  // Management configuration polls every five seconds. A local cache draft
  // must remain authoritative in the form until the operator resolves it.
  await page.waitForTimeout(5_500);
  await expect(diskBudget).toHaveValue("2048");

  const wafTab = page.getByRole("navigation", { name: "Traffic policy sections" }).getByRole("link", { name: /^WAF/ });
  await wafTab.click();
  const discardDialog = page.getByRole("dialog");
  await expect(discardDialog.getByText("Discard unsaved cache settings?", { exact: true })).toBeVisible();
  await discardDialog.getByRole("button", { name: "Cancel" }).click();
  await expect(page).toHaveURL(/#\/policies\/cache$/);
  await expect(diskBudget).toHaveValue("2048");

  await wafTab.click();
  await page.getByRole("dialog").getByRole("button", { name: "Discard changes" }).click();
  await expect(page).toHaveURL(/#\/policies\/waf$/);
});

test("describes the consequence before purging every cached object", async ({ page }, testInfo) => {
  const baseURL = testInfo.project.use.baseURL as string;
  await authenticate(page, baseURL);
  await page.goto("/#/policies/cache");

  await page.getByRole("button", { name: "Purge all cached objects" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByText("Purge all cached objects?", { exact: true })).toBeVisible();
  await expect(dialog.getByText(/Requests will miss the cache until eligible responses are stored again/)).toBeVisible();
  await expect(dialog.getByRole("button", { name: "Purge all cached objects" })).toBeVisible();
  await dialog.getByRole("button", { name: "Cancel" }).click();
});
