import { expect, test } from "@playwright/test";
import type { Page } from "@playwright/test";
import { authenticate } from "./helpers/auth";

const enabledTraceSettings = {
  enabled: true,
  level: "TRAFFIC_TRACE_LEVEL_DETAILED",
  updatedAtUnixMillis: "1700000000000",
  emittedEvents: "48",
  droppedEvents: "0",
  subscriberCount: "1",
};

type TraceEventFixture = Record<string, unknown> & { requestId: string; stage: string };

function traceEvent(sequence: number, fixture: TraceEventFixture): Record<string, unknown> {
  return {
    sequence: sequence.toString(),
    occurredAtUnixMillis: (1700000000000 + sequence).toString(),
    method: "GET",
    host: "app.example.test",
    listenerId: "901",
    listenerName: "fixture-https",
    routeId: "902",
    routeLabel: "app.example.test/",
    routeTargetId: "903",
    routeTargetName: "fixture-origin",
    routeTargetTransport: "PUBLIC_ROUTE_TARGET_TRANSPORT_DIRECT",
    targetOrigin: "http://10.0.0.5:8080",
    ...fixture,
  };
}

function connectStreamBody(messages: Record<string, unknown>[]): Buffer {
  const frames = messages.map((message) => connectFrame(0, message));
  frames.push(connectFrame(2, {}));
  return Buffer.concat(frames);
}

function connectFrame(flags: number, payload: Record<string, unknown>): Buffer {
  const body = Buffer.from(JSON.stringify(payload));
  const header = Buffer.alloc(5);
  header.writeUInt8(flags, 0);
  header.writeUInt32BE(body.length, 1);
  return Buffer.concat([header, body]);
}

async function mockLiveTraces(page: Page, events: Record<string, unknown>[]) {
  await page.route("**/p2pstream.v1.AgentManagementService/GetTrafficTraceSettings", (route) => route.fulfill({
    status: 200,
    contentType: "application/json",
    body: JSON.stringify({ settings: enabledTraceSettings }),
  }));
  let served = false;
  await page.route("**/p2pstream.v1.AgentManagementService/StreamTrafficTraceEvents", async (route) => {
    if (served) {
      // Hold reconnects open so the page stays live with a stable fixture.
      await new Promise<void>(() => {});
      return;
    }
    served = true;
    const messages = [{ settings: enabledTraceSettings }, ...events.map((event) => ({ event }))];
    await route.fulfill({
      status: 200,
      contentType: "application/connect+json",
      body: connectStreamBody(messages),
    });
  });
}

test("renders the traffic flow diagram through the management page", async ({ page }, testInfo) => {
  const baseURL = testInfo.project.use.baseURL as string;
  await authenticate(page, baseURL);

  await page.goto("/#/monitor/traffic");
  await expect(page.getByRole("heading", { name: "Traffic flow", exact: true })).toBeVisible();

  const diagram = page.locator(".traffic-flow-shell");
  await expect(diagram).toBeVisible();
  await expect(diagram.locator(".traffic-flow-node-ingress")).toBeVisible();
  await expect(diagram.locator(".traffic-flow-node-response")).toBeVisible();
  expect(await diagram.locator(".traffic-flow-node").count()).toBeGreaterThanOrEqual(2);
  await expect(page.getByRole("button", { name: "Fit traffic flow to view" })).toBeVisible();
});

test("switches the diagram between sites and routes and remembers the choice", async ({ page }, testInfo) => {
  const baseURL = testInfo.project.use.baseURL as string;
  await authenticate(page, baseURL);

  await page.goto("/#/monitor/traffic");
  const detail = page.getByRole("group", { name: "Diagram detail" });
  const sites = detail.getByRole("button", { name: "Sites", exact: true });
  const routes = detail.getByRole("button", { name: "Routes", exact: true });
  await expect(sites).toHaveAttribute("aria-pressed", "true");
  await expect(routes).toHaveAttribute("aria-pressed", "false");

  const diagram = page.locator(".traffic-flow-shell");
  await routes.click();
  await expect(routes).toHaveAttribute("aria-pressed", "true");
  await expect(diagram.locator(".traffic-flow-node-site")).toHaveCount(0);
  await expect(diagram.locator(".traffic-flow-node-ingress")).toBeVisible();

  await page.reload();
  await expect(page.getByRole("group", { name: "Diagram detail" }).getByRole("button", { name: "Routes", exact: true })).toHaveAttribute("aria-pressed", "true");

  await page.getByRole("group", { name: "Diagram detail" }).getByRole("button", { name: "Sites", exact: true }).click();
  await expect(diagram.locator(".traffic-flow-node-target")).toHaveCount(0);
  await expect(diagram.locator(".traffic-flow-node-response")).toBeVisible();
});

test("waits for authoritative trace settings before enabling controls", async ({ page }, testInfo) => {
  let releaseSettings = () => {};
  const settingsGate = new Promise<void>((resolve) => {
    releaseSettings = resolve;
  });

  await page.route("**/p2pstream.v1.AgentManagementService/GetTrafficTraceSettings", async (route) => {
    await settingsGate;
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        settings: {
          enabled: false,
          level: "TRAFFIC_TRACE_LEVEL_BASIC",
          updatedAtUnixMillis: "1700000000000",
          emittedEvents: "12",
          droppedEvents: "0",
          subscriberCount: "0",
        },
      }),
    });
  });

  const baseURL = testInfo.project.use.baseURL as string;
  await authenticate(page, baseURL);
  await page.goto("/#/monitor/traffic");

  const tracing = page.getByRole("checkbox", { name: "Tracing" });
  await expect(page.getByText("Loading settings", { exact: true }).first()).toBeVisible();
  await expect(tracing).toBeDisabled();
  await expect(page.getByRole("combobox", { name: "Trace level" })).toBeDisabled();
  await expect(page.getByRole("button", { name: "Pause live updates" })).toBeHidden();

  releaseSettings();
  await expect(page.getByText("Capture off", { exact: true })).toBeVisible();
  await expect(tracing).toBeEnabled();
  await expect(tracing).not.toBeChecked();
  await page.getByRole("button", { name: "Stats", exact: true }).click();
  await expect(page.getByText("12", { exact: true })).toBeVisible();
});

test("routes monitor traffic and diagnostics subpages", async ({ page }, testInfo) => {
  const baseURL = testInfo.project.use.baseURL as string;
  await authenticate(page, baseURL);

  await page.goto("/#/monitor");
  await expect(page).toHaveURL(/#\/monitor\/traffic$/);
  const monitorNav = page.getByLabel("Management navigation").getByRole("link", { name: "Monitor" });
  await expect(monitorNav).toHaveClass(/app-sidebar__link--active/);
  await expect(page.getByRole("heading", { name: "Traffic flow", exact: true })).toBeVisible();
  await expect(page.locator(".traffic-flow-shell")).toBeVisible();

  await page.getByRole("navigation", { name: "Monitor sections" }).getByRole("link", { name: "Diagnostics", exact: true }).click();
  await expect(page).toHaveURL(/#\/monitor\/diagnostics\/overview$/);
  await expect(monitorNav).toHaveClass(/app-sidebar__link--active/);
  await expect(page.getByRole("heading", { name: "Diagnostics", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "1h", exact: true })).toHaveAttribute("aria-pressed", "true");
});

test("removed legacy traffic and diagnostics URLs show not found", async ({ page }, testInfo) => {
  const baseURL = testInfo.project.use.baseURL as string;
  await authenticate(page, baseURL);
  const legacyHashPath = (pageName: "traffic" | "diagnostics") => `/#/${pageName}`;

  await page.goto(legacyHashPath("traffic"));
  await expect(page.getByText("Page not found", { exact: true })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Traffic flow", exact: true })).toBeHidden();

  await page.goto(legacyHashPath("diagnostics"));
  await expect(page.getByText("Page not found", { exact: true })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Diagnostics", exact: true })).toBeHidden();
});

test("keeps traffic and diagnostics workflows contained on mobile", async ({ page }, testInfo) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const baseURL = testInfo.project.use.baseURL as string;
  await authenticate(page, baseURL, { waitForEnvironmentSelect: false });

  await page.goto("/#/monitor/traffic");
  await expect(page.getByRole("textbox", { name: "Search recent traces" })).toBeVisible();
  await expect(page.getByRole("combobox", { name: "Filter recent traces" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Fit traffic flow to view" })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);

  await page.goto("/#/monitor/diagnostics/samples");
  await expect(page.getByRole("group", { name: "Diagnostics window" })).toBeVisible();
  await expect(page.getByRole("combobox", { name: "Loaded diagnostic sample limit" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Request samples", exact: true })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
});

test("leads from a failing step in the flow to its traces and details", async ({ page }, testInfo) => {
  await mockLiveTraces(page, [
    traceEvent(1, { requestId: "fixture-ok-1", path: "/healthy", stage: "TRAFFIC_TRACE_STAGE_RESPONSE_SENT", statusCode: "200", durationMs: "12" }),
    traceEvent(2, { requestId: "fixture-ok-2", path: "/healthy", stage: "TRAFFIC_TRACE_STAGE_RESPONSE_SENT", statusCode: "200", durationMs: "9" }),
    traceEvent(3, { requestId: "fixture-fail-1", path: "/slow-a", stage: "TRAFFIC_TRACE_STAGE_FAILED", statusCode: "502", durationMs: "3001", errorKind: "upstream_timeout" }),
    traceEvent(4, { requestId: "fixture-fail-2", path: "/slow-b", stage: "TRAFFIC_TRACE_STAGE_FAILED", statusCode: "504", durationMs: "3002", errorKind: "upstream_timeout" }),
  ]);
  const baseURL = testInfo.project.use.baseURL as string;
  await authenticate(page, baseURL);
  await page.goto("/#/monitor/traffic");

  await expect(page.getByText("Live", { exact: true }).first()).toBeVisible();
  const problems = page.getByRole("complementary", { name: /Where problems stopped/ });
  await problems.locator("summary").click();
  const upstreamStop = problems.getByRole("button", { name: "Show 2 problem traces that stopped at Upstream" });
  await expect(upstreamStop).toBeVisible();
  await expect(page.locator(".traffic-flow-shell .traffic-flow-node-problem")).toHaveCount(1);

  const traces = page.getByRole("region", { name: "Recent traces" });
  await expect(traces.getByRole("button", { name: /Open trace details/ })).toHaveCount(4);
  await upstreamStop.click();
  await expect(page.getByText("Problem traces that stopped at", { exact: false })).toBeVisible();
  await expect(traces.getByRole("button", { name: /Open trace details/ })).toHaveCount(2);
  await expect(traces).toBeFocused();

  await traces.getByRole("button", { name: "Show all traces" }).click();
  await expect(traces.getByRole("button", { name: /Open trace details/ })).toHaveCount(4);

  await problems.getByRole("button", { name: "Open latest problem trace at Upstream" }).click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await expect(page.getByRole("dialog").getByText("/slow-b").first()).toBeVisible();
});
