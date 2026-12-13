import { expect, test } from "@playwright/test";
import { authenticate } from "./helpers/auth";
import {
  DIAGNOSTIC_EXCERPT_LIMIT,
  diagnosticExcerpt,
  diagnosticInspectionText,
} from "../src/lib/diagnosticText";

test("exposes window state and safely discloses exact public-request samples", async ({ page }, testInfo) => {
  const host = `evil.example\\literal\u202E<img src=x onerror=alert(1)>${"h".repeat(96)}`;
  const pathPrefix = ` /api/\u2066${"segment/".repeat(20)} `;
  const errorKind = "direct_proxy_failed\u202Emasked";

  await page.route("**/p2pstream.v1.AgentManagementService/GetDashboardDiagnostics", async (route) => {
    const request = route.request().postDataJSON() as { windowLabel?: string };
    const label = request.windowLabel ?? "1h";
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        label,
        sinceUnixMillis: "0",
        generatedAtUnixMillis: "1700000000000",
        outcome: {
          label,
          sinceUnixMillis: "0",
          requests: "1",
          success: "0",
          clientError: "0",
          serverError: "1",
          nonSuccess: "1",
          proxyFailure: "1",
          avgDurationMs: "17",
          maxDurationMs: "17",
        },
        statusCodes: [],
        errorKinds: [{
          dimension: "DASHBOARD_PROXY_DIMENSION_ERROR_KIND",
          id: "0",
          label: errorKind,
          requests: "1",
          success: "0",
          clientError: "0",
          serverError: "1",
          internalError: "1",
          avgDurationMs: "17",
          requestBytes: "3",
          responseBytes: "5",
        }],
        problemListeners: [],
        problemRoutes: [],
        problemRouteTargets: [],
        problemAgents: [],
        recentSamples: [{
          occurredAtUnixMillis: "1700000000000",
          method: "GET",
          host,
          pathPrefix,
          statusCode: "502",
          errorKind,
          listenerLabel: "",
          routeLabel: "",
          routeTargetLabel: "",
          agentLabel: "",
          durationMs: "17",
          requestBytes: "3",
          responseBytes: "5",
        }],
      }),
    });
  });

  await authenticate(page, testInfo.project.use.baseURL as string);
  await page.goto("/#/monitor/diagnostics");
  await expect(page).toHaveURL(/#\/monitor\/diagnostics\/overview$/);

  const group = page.getByRole("group", { name: "Diagnostics window" });
  await expect(group.getByRole("button")).toHaveCount(4);
  for (const label of ["5m", "1h", "24h", "30d"]) {
    await expect(group.getByRole("button", { name: label, exact: true })).toHaveAttribute(
      "aria-pressed",
      label === "1h" ? "true" : "false",
    );
  }
  await expect(page.getByRole("heading", { name: "Where failures concentrate", exact: true })).toBeVisible();
  await expect(page.getByRole("combobox", { name: "Loaded diagnostic sample limit" })).toHaveCount(0);

  const request24h = page.waitForRequest((request) => (
    request.url().endsWith("/GetDashboardDiagnostics")
    && (request.postDataJSON() as { windowLabel?: string }).windowLabel === "24h"
  ));
  await group.getByRole("button", { name: "24h", exact: true }).click();
  await request24h;
  await expect(group.getByRole("button", { name: "24h", exact: true })).toHaveAttribute("aria-pressed", "true");
  await expect(group.getByRole("button", { name: "1h", exact: true })).toHaveAttribute("aria-pressed", "false");

  await page.getByRole("navigation", { name: "Diagnostics sections" }).getByRole("link", { name: /^Failure map/ }).click();
  await expect(page).toHaveURL(/#\/monitor\/diagnostics\/failures$/);

  const dimension = page.getByRole("button", { name: new RegExp("direct_proxy_failed") });
  const dimensionValue = dimension.locator("bdi.dimension-name");
  await expect(dimensionValue).toHaveText(diagnosticExcerpt(errorKind, 56).text);
  await expect(dimensionValue).toHaveCSS("unicode-bidi", "isolate");
  await dimension.click();
  await expect(page).toHaveURL(/#\/monitor\/diagnostics\/samples$/);
  await expect(page.getByText("Exact filter · Error kinds", { exact: true })).toBeVisible();
  await expect(page.getByText("1 of 1 loaded samples", { exact: true })).toBeVisible();
  await expect(page.getByRole("combobox", { name: "Loaded diagnostic sample limit" })).toBeVisible();

  const view = page.getByRole("button", { name: /^View diagnostic sample from / });
  await expect(view).toHaveCount(1);
  const row = view.locator("xpath=ancestor::tr");
  const excerpts = row.locator(".diagnostic-request-stack bdi.diagnostic-attacker-excerpt");
  await expect(excerpts).toHaveCount(2);
  await expect(excerpts.nth(0)).toHaveText(diagnosticExcerpt(host).text);
  await expect(excerpts.nth(1)).toHaveText(diagnosticExcerpt(pathPrefix).text);
  for (const excerpt of [excerpts.nth(0), excerpts.nth(1)]) {
    await expect(excerpt).toHaveAttribute("dir", "ltr");
    await expect(excerpt).toHaveCSS("unicode-bidi", "isolate");
    expect(Array.from((await excerpt.textContent()) ?? "").length).toBeLessThanOrEqual(DIAGNOSTIC_EXCERPT_LIMIT);
  }
  await expect(row.locator("img, script")).toHaveCount(0);

  await view.click();
  const drawer = page.getByRole("dialog", { name: "Diagnostic sample details" });
  const hostFull = drawer.locator("dt", { hasText: /^Host$/ }).locator("xpath=following-sibling::dd/bdi");
  const pathFull = drawer.locator("dt", { hasText: /^Path prefix$/ }).locator("xpath=following-sibling::dd/bdi");
  const errorFull = drawer.locator("dt", { hasText: /^Error kind$/ }).locator("xpath=following-sibling::dd/bdi");
  await expect(hostFull).toHaveText(diagnosticInspectionText(host));
  await expect(pathFull).toHaveText(diagnosticInspectionText(pathPrefix));
  await expect(errorFull).toHaveText(diagnosticInspectionText(errorKind));
  for (const fullValue of [hostFull, pathFull]) {
    await expect(fullValue).toHaveAttribute("dir", "ltr");
    await expect(fullValue).toHaveCSS("unicode-bidi", "isolate");
  }
  await expect(hostFull).toContainText("\\u{202E}");
  await expect(pathFull).toContainText("\\u{2066}");
});

test("leads the overview with the dominant failure and moves straight to its evidence", async ({ page }, testInfo) => {
  const generatedAt = Date.now();
  const sample = (overrides: Record<string, string>) => ({
    occurredAtUnixMillis: String(generatedAt - 30_000),
    method: "GET",
    host: "api.example.net",
    pathPrefix: "/v1/orders",
    statusCode: "502",
    errorKind: "agent_server_capacity",
    listenerLabel: "public-https",
    routeLabel: "api",
    routeTargetLabel: "orders",
    agentLabel: "edge-fra-02",
    durationMs: "12",
    requestBytes: "10",
    responseBytes: "20",
    ...overrides,
  });
  const dimension = (label: string, internalError: string) => ({
    dimension: "DASHBOARD_PROXY_DIMENSION_ERROR_KIND",
    id: "0",
    label,
    requests: internalError,
    success: "0",
    clientError: "0",
    serverError: internalError,
    internalError,
    avgDurationMs: "12",
    requestBytes: "0",
    responseBytes: "0",
  });

  await page.route("**/p2pstream.v1.AgentManagementService/GetDashboardDiagnostics", async (route) => {
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        label: "1h",
        sinceUnixMillis: String(generatedAt - 3_600_000),
        generatedAtUnixMillis: String(generatedAt),
        outcome: {
          label: "1h",
          requests: "100",
          success: "88",
          clientError: "2",
          serverError: "10",
          nonSuccess: "12",
          proxyFailure: "10",
          avgDurationMs: "20",
          maxDurationMs: "900",
        },
        statusCodes: [
          { statusCode: "200", requests: "88", avgDurationMs: "20", responseBytes: "100" },
          { statusCode: "502", requests: "10", serverError: "10", proxyFailure: "10", avgDurationMs: "12", responseBytes: "10" },
        ],
        errorKinds: [dimension("agent_server_capacity", "8"), dimension("upstream_dial_timeout", "2")],
        problemListeners: [],
        problemRoutes: [],
        problemRouteTargets: [],
        problemAgents: [],
        recentSamples: [
          sample({}),
          sample({ errorKind: "upstream_dial_timeout", agentLabel: "edge-ams-01" }),
          sample({ agentLabel: "edge-ams-01" }),
        ],
      }),
    });
  });

  await authenticate(page, testInfo.project.use.baseURL as string);
  await page.goto("/#/monitor/diagnostics/overview");

  const scope = page.getByLabel("Snapshot scope");
  await expect(scope.locator(".dx-scope__range")).not.toBeEmpty();
  await expect(page.getByRole("button", { name: "1h", exact: true })).toHaveAttribute("aria-pressed", "true");
  await expect(scope.getByRole("status")).toContainText(/Generated (just now|\d+s ago)/);

  await expect(page.getByRole("heading", { name: "10 proxy failures", exact: true })).toBeVisible();
  await expect(page.getByRole("navigation", { name: "Diagnostics sections" }).getByRole("link", { name: /^Failure map/ })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Where failures concentrate", exact: true })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Status Codes", exact: true })).toBeVisible();

  await page.getByRole("button", { name: "Inspect 2 matching samples", exact: true }).click();
  await expect(page).toHaveURL(/#\/monitor\/diagnostics\/samples$/);
  await expect(page.getByText("Exact filter · Error kinds", { exact: true })).toBeVisible();
  await expect(page.getByText("2 of 3 loaded samples", { exact: true })).toBeVisible();

  await page.getByRole("button", { name: "Show all loaded samples", exact: true }).click();
  await expect(page.getByText("3 loaded samples", { exact: true })).toBeVisible();
  await expect(page.getByText("Error kinds in loaded samples", { exact: true })).toBeVisible();

  await page.getByRole("button", { name: /^View diagnostic sample from / }).first().click();
  const drawer = page.getByRole("dialog", { name: "Diagnostic sample details" });
  await drawer.getByRole("button", { name: "Filter samples by this agent", exact: true }).click();
  await expect(drawer).toBeHidden();
  await expect(page.getByText("Exact filter · Agents", { exact: true })).toBeVisible();
  await expect(page.getByText("1 of 3 loaded samples", { exact: true })).toBeVisible();
});
