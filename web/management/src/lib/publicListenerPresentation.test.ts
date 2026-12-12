import { describe, expect, test } from "bun:test";
import { create } from "@bufbuild/protobuf";
import {
  ProxyState,
  PublicListenerProtocol,
  PublicListenerSchema,
  PublicListenerStatusSchema,
  PublicRouteSchema,
  PublicSiteListenerBehavior,
  PublicSiteSchema,
} from "@/gen/proto/p2pstream/v1/management_pb";
import {
  buildListenerRows,
  filterListenerRows,
  listenerAvailability,
  listenerProtocolCounts,
  listenerStateCounts,
} from "@/lib/publicListenerPresentation";

const listener = (id: bigint, name: string, overrides: Record<string, unknown> = {}) =>
  create(PublicListenerSchema, {
    id,
    name,
    bindAddress: "",
    port: 80n,
    protocol: PublicListenerProtocol.HTTP,
    enabled: true,
    ...overrides,
  });

const status = (listenerId: bigint, overrides: Record<string, unknown> = {}) =>
  create(PublicListenerStatusSchema, { listenerId, ...overrides });

const site = (id: bigint, listenerId: bigint, published = true) =>
  create(PublicSiteSchema, {
    id,
    name: `site-${id.toString()}`,
    enabled: true,
    published,
    listenerBindings: [{ listenerId, behavior: PublicSiteListenerBehavior.SERVE }],
  });

describe("public listener presentation", () => {
  const listeners = [
    listener(1n, "healthy", { port: 443n, protocol: PublicListenerProtocol.HTTPS }),
    listener(2n, "stopped"),
    listener(3n, "broken", { bindAddress: "10.0.0.1", port: 8080n }),
    listener(4n, "off", { enabled: false }),
  ];
  const statuses = [
    status(1n, { running: true, state: ProxyState.RUNNING, boundAddress: "0.0.0.0:443" }),
    status(2n, { state: ProxyState.STOPPED }),
    status(3n, { state: ProxyState.ERROR, lastError: "bind: address already in use" }),
  ];
  const sites = [site(10n, 1n), site(11n, 2n), site(12n, 2n, false)];
  const routes = [
    create(PublicRouteSchema, { id: 1n, siteId: 10n }),
    create(PublicRouteSchema, { id: 2n, siteId: 10n }),
    create(PublicRouteSchema, { id: 3n, siteId: 11n }),
  ];
  const rows = buildListenerRows({ listeners, statuses, sites, routes });
  const byName = (name: string) => rows.find((row) => row.listener.name === name)!;

  test("orders rows by operator attention, then name", () => {
    expect(rows.map((row) => row.listener.name)).toEqual(["broken", "stopped", "healthy", "off"]);
  });

  test("separates configuration intent from runtime truth", () => {
    expect(byName("healthy")).toMatchObject({
      configLabel: "Enabled",
      runtimeLabel: "Running",
      tone: "success",
      nextAction: "stop",
      bind: "*:443",
      isHttps: true,
      boundAddress: "0.0.0.0:443",
    });
    expect(byName("stopped")).toMatchObject({
      configLabel: "Enabled",
      runtimeLabel: "Stopped",
      tone: "warn",
      nextAction: "start",
      guidance: "Enabled but not accepting connections.",
    });
    expect(byName("broken")).toMatchObject({
      runtimeLabel: "Failed",
      tone: "danger",
      nextAction: "start",
      host: "10.0.0.1",
      port: "8080",
    });
    expect(byName("off")).toMatchObject({
      configLabel: "Disabled",
      runtimeLabel: "Stopped",
      tone: "neutral",
      nextAction: "enable",
      guidance: "Enable this listener before starting it.",
    });
  });

  test("flags a disabled listener that is still running", () => {
    const [row] = buildListenerRows({
      listeners: [listener(9n, "ghost", { enabled: false })],
      statuses: [status(9n, { running: true, state: ProxyState.RUNNING })],
      sites: [],
      routes: [],
    });
    expect(row).toMatchObject({ bucket: "attention", nextAction: "stop", tone: "warn" });
  });

  test("describes Site impact and counts only Site-owned routes", () => {
    expect(byName("healthy")).toMatchObject({ routeCount: 2, liveSiteCount: 1 });
    expect(byName("healthy").impact.note).toBe("");
    expect(byName("stopped").sites).toHaveLength(2);
    expect(byName("stopped").impact).toEqual({
      tone: "warn",
      note: "1 published Site not served here",
    });
    expect(byName("off").impact.note).toBe("");
  });

  test("filters by state bucket, protocol, and search text including Site names", () => {
    const filter = (state: "all" | "attention" | "running" | "disabled", protocol: "all" | "http" | "https", query = "") =>
      filterListenerRows(rows, { state, protocol, query }).map((row) => row.listener.name);
    expect(filter("attention", "all")).toEqual(["broken", "stopped"]);
    expect(filter("all", "https")).toEqual(["healthy"]);
    expect(filter("all", "all", "site-11")).toEqual(["stopped"]);
    expect(filter("all", "all", "10.0.0.1")).toEqual(["broken"]);
    expect(filter("all", "all", "disabled")).toEqual(["off"]);
    expect(listenerStateCounts(rows)).toEqual({ all: 4, attention: 2, running: 1, disabled: 1 });
    expect(listenerStateCounts(rows, "http")).toEqual({ all: 3, attention: 2, running: 0, disabled: 1 });
    expect(listenerProtocolCounts(rows)).toEqual({ all: 4, http: 3, https: 1 });
  });
});

describe("listener availability", () => {
  test("distinguishes known outages from missing or transitional status", () => {
    const statuses = new Map([
      [1n, create(PublicListenerStatusSchema, { running: true, state: ProxyState.RUNNING })],
      [2n, create(PublicListenerStatusSchema, { state: ProxyState.ERROR })],
      [3n, create(PublicListenerStatusSchema, { state: ProxyState.STARTING })],
      [4n, create(PublicListenerStatusSchema)],
      [5n, create(PublicListenerStatusSchema, { state: ProxyState.STOPPED })],
    ]);
    expect(listenerAvailability([1n], statuses)).toMatchObject({ running: 1, impaired: false });
    expect(listenerAvailability([1n, 2n], statuses)).toMatchObject({ label: "1 of 2 listeners running", impaired: true });
    expect(listenerAvailability([3n, 4n, 9n], statuses)).toMatchObject({ unknown: 3, impaired: false });
    expect(listenerAvailability([5n, 9n], statuses)).toMatchObject({ label: "0 of 2 listeners running · 1 unknown", unknown: 1, impaired: true });
  });
});
