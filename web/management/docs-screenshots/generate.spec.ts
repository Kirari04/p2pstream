import { expect, test, type Page } from "@playwright/test";
import { existsSync, mkdirSync, readFileSync, statSync } from "fs";
import { resolve } from "path";
import { authenticate } from "../e2e/helpers/auth";
import { connectRPC } from "../e2e/helpers/connect";
import { fixtureCredential } from "../playwright.credentials";
import { repoDir } from "../playwright.shared";
import {
  seedDocsFixture,
  sendPublicProxyTraffic,
  startFixtureUpstream,
  type FixtureUpstream,
} from "./fixtures";

const username = "admin";
const password = fixtureCredential("PLAYWRIGHT_ADMIN_PASSWORD");
const managementPort = process.env.DOCS_SCREENSHOT_MANAGEMENT_PORT ?? "19091";
const frontendPort = process.env.DOCS_SCREENSHOT_FRONTEND_PORT ?? "5173";
const httpPort = process.env.DOCS_SCREENSHOT_HTTP_PORT ?? "19080";
const httpsPort = process.env.DOCS_SCREENSHOT_HTTPS_PORT ?? "19443";
const appBaseURL = `http://127.0.0.1:${frontendPort}`;
const managementBaseURL = `https://127.0.0.1:${managementPort}`;
const databasePath = resolve(repoDir, "tmp/docs-screenshots-data/p2pstream.db");
const screenshotsDir = resolve(repoDir, "docs/assets/new");

const screenshotNames = [
  "dashboard_overview.png",
  "live_traffic_diagram_tracing.png",
  "traffic_trace_request_details.png",
  "proxy_listeners.png",
  "proxy_edit_interface_listener_modal.png",
  "proxy_backends_and_routes.png",
  "proxy_edit_backend_modal.png",
  "proxy_edit_route_modal.png",
  "agents_page.png",
  "new_agent_modal_setup.png",
  "traffic_policies_waf_and_ratelimits.png",
  "edit_waf_modal.png",
  "edit_ratelimit_modal.png",
  "traffic_policies_cache_and_trafficshaper.png",
  "edit_cache_modal.png",
  "edit_traffic_shaper.png",
  "response_template_page.png",
  "edit_template_modal.png",
  "edit_template_modal_with_dynamic_values_waf.png",
  "tls_page.png",
  "tls_httpchallenge_letsencrypt_modal.png",
  "settings_api_tokens.png",
  "environment_settings_page.png",
  "environment_trust_certificate.png",
  "first_login_setup_admin.png",
  "login_page.png",
  "proxy_direct_route_modal.png",
  "proxy_agent_route_target_modal.png",
  "proxy_redirect_route_modal.png",
  "proxy_static_response_target_modal.png",
  "agent_edit_labels_modal.png",
  "tls_dns_credential_modal.png",
  "tls_dnschallenge_cloudflare_modal.png",
  "cache_settings_section.png",
  "waf_captcha_provider_modal.png",
  "settings_environment_editor_modal.png",
];

test.describe("docs screenshots", () => {
  test("generates the committed docs PNG assets", async ({ page }) => {
    test.setTimeout(180_000);
    mkdirSync(screenshotsDir, { recursive: true });

    let upstream: FixtureUpstream | null = null;
    try {
      upstream = await startFixtureUpstream();

      await page.goto("/");
      await expect(page.getByRole("heading", { name: "Setup Admin", exact: true })).toBeVisible();
      await capture(page, "first_login_setup_admin.png");

      await authenticate(page, appBaseURL, {
        setupToken: readFileSync(resolve(repoDir, "tmp/docs-screenshots-data/setup-token"), "utf8").trim(),
        managementPort,
        managementBaseURL,
        username,
        password,
      });

      await logOut(page);
      await expect(page.getByRole("heading", { name: "Log in", exact: false })).toBeVisible();
      await capture(page, "login_page.png");

      await authenticate(page, appBaseURL, {
        managementPort,
        managementBaseURL,
        username,
        password,
      });

      const state = await seedDocsFixture(page.request, appBaseURL, {
        httpPort,
        httpsPort,
        upstreamURL: upstream.url,
        databasePath,
        managementBaseURL,
      });
      await connectRPC(page.request, appBaseURL, "StartPublicListener", { id: state.listeners.http.id });
      await connectRPC(page.request, appBaseURL, "SetTrafficTraceSettings", {
        enabled: true,
        level: "TRAFFIC_TRACE_LEVEL_DETAILED",
      });

      await sendPublicProxyTraffic(page.request, httpPort);
      await page.waitForTimeout(6_000);
      await gotoApp(page, "/#/overview", "Overview");
      await capture(page, "dashboard_overview.png");

      await gotoApp(page, "/#/monitor/traffic", "Traffic flow");
      await sendPublicProxyTraffic(page.request, httpPort);
      await expect(agentTrace(page)).toBeVisible({ timeout: 20_000 });
      await capture(page, "live_traffic_diagram_tracing.png");
      await openTraceDetails(page);
      await capture(page, "traffic_trace_request_details.png");
      await closeModal(page);

      await gotoApp(page, "/#/proxy/listeners", "Proxy");
      await expect(page.getByRole("button", { name: /^Edit / }).first()).toBeVisible();
      await capture(page, "proxy_listeners.png");
      await openFirstButton(page, /^Edit /, "Edit listener");
      await capture(page, "proxy_edit_interface_listener_modal.png");
      await closeModal(page);

      await gotoApp(page, "/#/proxy/sites", "Proxy");
      await page.getByRole("heading", { name: "Sites", exact: true }).scrollIntoViewIfNeeded();
      await capture(page, "proxy_backends_and_routes.png");

      await openRoute(page, "app.example.test", true);
      await capture(page, "proxy_direct_route_modal.png");
      const advanced = page.getByText("Advanced target settings", { exact: true }).first();
      await advanced.click();
      await advanced.evaluate((summary) => summary.scrollIntoView({ block: "start" }));
      await capture(page, "proxy_edit_backend_modal.png");
      await closeModal(page);

      await openRoute(page, "api.example.test");
      await page.locator('[data-testid="route-target-row"]').first().scrollIntoViewIfNeeded();
      await capture(page, "proxy_agent_route_target_modal.png");
      await closeModal(page);

      await openRoute(page, "old.example.test");
      await capture(page, "proxy_redirect_route_modal.png");
      await closeModal(page);

      await openRoute(page, "maintenance.example.test");
      await page.locator('[data-testid="route-target-row"]').first().scrollIntoViewIfNeeded();
      await capture(page, "proxy_static_response_target_modal.png");
      await closeModal(page);

      await gotoApp(page, "/#/agent", "Agents");
      await capture(page, "agents_page.png");
      await openFirstButton(page, "Edit agent", "Edit agent");
      await capture(page, "agent_edit_labels_modal.png");
      await closeModal(page);
      await createAgentSetupScreenshot(page);

      await gotoApp(page, "/#/policies/rate-limits", "Traffic Policy");
      await openFirstButton(page, "Edit rate-limit rule", "Edit rate limit");
      await capture(page, "edit_ratelimit_modal.png");
      await closeModal(page);

      await gotoApp(page, "/#/policies/waf", "Traffic Policy");
      await capture(page, "traffic_policies_waf_and_ratelimits.png");
      await openFirstButton(page, "Edit WAF rule", "Edit WAF rule");
      await capture(page, "edit_waf_modal.png");
      await closeModal(page);

      await gotoApp(page, "/#/policies/waf/captcha-providers", "Traffic Policy");
      await openFirstButton(page, "Edit captcha provider", "Edit captcha provider");
      await capture(page, "waf_captcha_provider_modal.png");
      await closeModal(page);

      await gotoApp(page, "/#/policies/cache", "Traffic Policy");
      await capture(page, "cache_settings_section.png");
      await openFirstButton(page, "Edit cache rule", "Edit cache rule");
      await capture(page, "edit_cache_modal.png");
      await closeModal(page);

      await gotoApp(page, "/#/policies/traffic-shaper", "Traffic Policy");
      await capture(page, "traffic_policies_cache_and_trafficshaper.png");
      await openFirstButton(page, "Edit traffic-shaper rule", "Edit traffic shaper");
      await capture(page, "edit_traffic_shaper.png");
      await closeModal(page);

      await gotoApp(page, "/#/templates", "Response Templates");
      await capture(page, "response_template_page.png");
      await openTemplate(page, "docs-maintenance-page");
      await capture(page, "edit_template_modal.png");
      await closeModal(page);
      await openTemplate(page, "docs-captcha-page");
      await capture(page, "edit_template_modal_with_dynamic_values_waf.png");
      await closeModal(page);

      await gotoApp(page, "/#/tls", "TLS");
      await capture(page, "tls_page.png");
      await openFirstButton(page, "Edit DNS credential", "Edit DNS credential");
      await capture(page, "tls_dns_credential_modal.png");
      await closeModal(page);
      await openTlsMapping(page, "app.example.test");
      await capture(page, "tls_httpchallenge_letsencrypt_modal.png");
      await closeModal(page);
      await openTlsMapping(page, "*.example.test");
      await capture(page, "tls_dnschallenge_cloudflare_modal.png");
      await closeModal(page);

      await gotoApp(page, "/#/settings/api-tokens", "API Tokens");
      await capture(page, "settings_api_tokens.png");

      await gotoApp(page, "/#/settings/environments", "Environments");
      await capture(page, "environment_settings_page.png");
      await openFirstEnvironmentEditor(page);
      await capture(page, "settings_environment_editor_modal.png");
      await closeModal(page);
      await openTrustCertificate(page);
      await capture(page, "environment_trust_certificate.png");
      await closeModal(page);

      for (const name of screenshotNames) {
        const path = resolve(screenshotsDir, name);
        expect(existsSync(path), `${name} was not generated`).toBeTruthy();
        expect(statSync(path).size, `${name} is empty`).toBeGreaterThan(0);
      }
    } finally {
      await upstream?.close();
    }
  });
});

async function gotoApp(page: Page, path: string, heading: string) {
  await page.goto(path);
  await expect(page.getByRole("heading", { name: heading, exact: true }).first()).toBeVisible({ timeout: 20_000 });
  await waitForSettled(page);
}

async function capture(page: Page, filename: string) {
  await disableAnimations(page);
  await waitForSettled(page);
  await page.screenshot({
    path: resolve(screenshotsDir, filename),
    animations: "disabled",
    // Hide the entire credential-bearing command, including overflow beyond the dialog.
    style: `
      .agent-setup-command code { display: none !important; }
      .agent-setup-command::before { content: "[Installation command hidden]"; }
    `,
  });
}

async function disableAnimations(page: Page) {
  await page.addStyleTag({
    content: `
      *, *::before, *::after {
        animation-duration: 0s !important;
        animation-delay: 0s !important;
        transition-duration: 0s !important;
        transition-delay: 0s !important;
        scroll-behavior: auto !important;
        caret-color: transparent !important;
      }
    `,
  }).catch(() => {});
}

async function waitForSettled(page: Page) {
  await page.waitForLoadState("domcontentloaded").catch(() => {});
  await page.waitForLoadState("networkidle", { timeout: 2_000 }).catch(() => {});
  await page.waitForTimeout(250);
}

async function closeModal(page: Page) {
  await page.keyboard.press("Escape");
  await page.waitForTimeout(250);
}

async function logOut(page: Page) {
  await page.getByRole("button", { name: "Account menu for admin" }).click();
  await page.getByText("Log out", { exact: true }).click();
  await expect(page.getByText("Log out of p2pstream?")).toBeVisible();
  await page.getByRole("button", { name: "Log out" }).last().click();
}

async function openFirstButton(page: Page, buttonName: string | RegExp, modalTitle: string) {
  await page.getByRole("button", { name: buttonName }).first().click();
  await expect(page.getByText(modalTitle)).toBeVisible({ timeout: 10_000 });
  await waitForSettled(page);
}

async function openFirstEnvironmentEditor(page: Page) {
  await page.getByRole("button", { name: /^More actions for / }).first().click();
  await page.getByText("Edit environment", { exact: true }).click();
  await expect(page.getByRole("heading", { name: "Edit Environment", exact: true })).toBeVisible({ timeout: 10_000 });
  await waitForSettled(page);
}

async function openRoute(page: Page, routeText: string, captureWorkspace = false) {
  const workspace = page.getByRole("dialog", { name: "Site workspace", exact: true });
  if (await workspace.isVisible()) {
    await workspace.getByRole("button", { name: "Close", exact: true }).click();
    await expect(workspace).toBeHidden();
  }
  const siteRow = page.locator('[data-testid^="site-row-"]').filter({
    hasText: routeText,
  }).first();
  await siteRow.getByRole("button", { name: /^Edit site / }).click();
  await expect(workspace).toBeVisible();
  if (captureWorkspace) await capture(page, "proxy_edit_route_modal.png");
  await workspace.getByRole("list", { name: "Site routes" }).getByRole("button", { name: "Edit route", exact: true }).first().click();
  await expect(page.getByRole("dialog", { name: "Edit route", exact: true })).toBeVisible({ timeout: 10_000 });
  await waitForSettled(page);
}

async function openTemplate(page: Page, templateName: string) {
  await page.getByText(templateName).first().scrollIntoViewIfNeeded();
  const templateRow = page.locator('[data-testid^="template-row-"]').filter({
    hasText: templateName,
    has: page.getByRole("button", { name: "Edit template" }),
  }).first();
  await templateRow.getByRole("button", { name: "Edit template" }).click();
  await expect(page.getByRole("heading", { name: "Edit response template", exact: true })).toBeVisible({ timeout: 10_000 });
  await waitForSettled(page);
}

async function openTlsMapping(page: Page, hostname: string) {
  await page.getByText(hostname).first().scrollIntoViewIfNeeded();
  const tlsRow = page.locator('[data-testid^="tls-row-"]').filter({
    hasText: hostname,
    has: page.getByRole("button", { name: "Edit TLS mapping" }),
  }).first();
  await tlsRow.getByRole("button", { name: "Edit TLS mapping" }).click();
  await expect(page.getByText("Edit TLS mapping")).toBeVisible({ timeout: 10_000 });
  await waitForSettled(page);
}

function agentTrace(page: Page) {
  return page.getByRole("button", { name: /^Open trace details/ }).filter({ hasText: "Docs Agent Zurich" }).first();
}

async function openTraceDetails(page: Page) {
  await agentTrace(page).click();
  await expect(page.getByText("Trace details")).toBeVisible({ timeout: 10_000 });
  await waitForSettled(page);
}

async function createAgentSetupScreenshot(page: Page) {
  await page.getByRole("button", { name: "Add agent" }).click();
  await expect(page.getByRole("heading", { name: "Add agent", exact: true })).toBeVisible({ timeout: 10_000 });
  await page.getByLabel("Name").fill("Docs Install Agent");
  await page.getByRole("button", { name: "Create agent" }).click();
  await expect(page.getByRole("heading", { name: "Install Agent", exact: true })).toBeVisible({ timeout: 10_000 });
  // The local docs build has no release tag to pin for managed updates.
  const managed = page.getByRole("checkbox", { name: "Enable managed updates with this installation" });
  if (await managed.isVisible() && await managed.isChecked()) await managed.click();
  await page.getByRole("textbox", { name: "Management URL" }).fill("https://proxy.example.com:8081");
  await expect(page.getByRole("button", { name: "Copy install command" })).toBeEnabled();
  await capture(page, "new_agent_modal_setup.png");
  await page.getByRole("button", { name: "Done", exact: true }).click();
  await expect(page.getByText("Close without copying?", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Discard credentials", exact: true }).click();
}

async function openTrustCertificate(page: Page) {
  let trustButton = page.getByRole("button", { name: /^Review trust for / }).first();
  if (!await trustButton.isVisible().catch(() => false)) {
    await page.getByRole("button", { name: /^Discover certificate for / }).first().click();
    trustButton = page.getByRole("button", { name: /^Review trust for / }).first();
    await expect(trustButton).toBeEnabled({ timeout: 15_000 });
  }
  await trustButton.click();
  await expect(page.getByRole("heading", { name: "Trust Certificate", exact: true })).toBeVisible({ timeout: 10_000 });
  await waitForSettled(page);
}
