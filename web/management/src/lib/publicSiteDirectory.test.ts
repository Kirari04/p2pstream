import { describe, expect, test } from "bun:test";
import { create, type MessageInitShape } from "@bufbuild/protobuf";
import {
  PublicListenerProtocol,
  PublicListenerSchema,
  PublicRouteSchema,
  PublicSiteHostBehavior,
  PublicSiteListenerBehavior,
  PublicSiteReadinessSeverity,
  PublicSiteSchema,
  type PublicSite,
} from "@/gen/proto/p2pstream/v1/management_pb";
import {
  compareSitesForDirectory,
  normalizeSiteDirectoryFilter,
  siteActionableIssues,
  siteAliases,
  siteDisplayHost,
  siteListenerSummaries,
  siteMatchesFilter,
  siteMatchesQuery,
  siteNextStep,
  siteRoutes,
  siteUncheckedCount,
  siteVerdict,
  siteVerdictLabel,
} from "@/lib/publicSiteDirectory";

const notChecked = [
  {
    code: "site.network.not_checked",
    severity: PublicSiteReadinessSeverity.UNKNOWN,
    message: "DNS and external network reachability are not checked",
  },
  {
    code: "site.tls.not_applicable",
    severity: PublicSiteReadinessSeverity.INFO,
    message: "TLS does not apply",
  },
];

function site(
  overrides: MessageInitShape<typeof PublicSiteSchema> = {},
): PublicSite {
  return create(PublicSiteSchema, {
    id: 1n,
    name: "app",
    published: true,
    enabled: true,
    canonicalHostname: "app.example.com",
    hosts: [
      { id: 1n, hostnamePattern: "app.example.com", primary: true },
      {
        id: 2n,
        hostnamePattern: "www.app.example.com",
        behavior: PublicSiteHostBehavior.REDIRECT,
      },
    ],
    listenerBindings: [
      { listenerId: 10n, behavior: PublicSiteListenerBehavior.SERVE },
    ],
    readiness: notChecked,
    ...overrides,
  });
}

const listeners = [
  create(PublicListenerSchema, {
    id: 10n,
    name: "edge-https",
    port: 443n,
    protocol: PublicListenerProtocol.HTTPS,
  }),
  create(PublicListenerSchema, {
    id: 11n,
    name: "edge-http",
    port: 80n,
    protocol: PublicListenerProtocol.HTTP,
  }),
];

describe("public site directory", () => {
  test("ignores unchecked and informational readiness when judging a Site", () => {
    const ready = site();
    expect(siteVerdict(ready)).toBe("ready");
    expect(siteVerdictLabel(ready)).toBe("Configuration ready");
    expect(siteUncheckedCount(ready)).toBe(1);
    expect(siteNextStep(ready).kind).toBe("none");
    expect(siteVerdictLabel(site({ published: false }))).toBe(
      "Ready to publish",
    );
  });

  test("orders blockers before warnings and names the next step", () => {
    const blocked = site({
      published: false,
      readiness: [
        ...notChecked,
        {
          code: "site.routes.empty",
          severity: PublicSiteReadinessSeverity.WARNING,
          message: "This Site has no enabled routes",
        },
        {
          code: "site.hostnames.required",
          severity: PublicSiteReadinessSeverity.BLOCKER,
          message: "Add at least one hostname before publishing",
        },
      ],
    });
    expect(siteVerdict(blocked)).toBe("blocked");
    expect(siteVerdictLabel(blocked)).toBe("1 blocker");
    expect(siteActionableIssues(blocked).map((item) => item.code)).toEqual([
      "site.hostnames.required",
      "site.routes.empty",
    ]);
    expect(siteNextStep(blocked)).toEqual({ kind: "resolve", label: "Resolve" });

    const draft = site({ published: false });
    expect(siteNextStep(draft)).toEqual({
      kind: "publish",
      label: "Review and publish",
    });
    expect(siteNextStep(site({ enabled: false })).kind).toBe("review");
  });

  test("sorts attention first, then live Sites by hostname, default last", () => {
    const live = site({ id: 2n, canonicalHostname: "b.example.com", hosts: [] });
    const liveA = site({ id: 3n, canonicalHostname: "a.example.com", hosts: [] });
    const fallback = site({ id: 4n, defaultSite: true, canonicalHostname: "", hosts: [] });
    const draft = site({ id: 5n, published: false });
    const blocked = site({
      id: 6n,
      readiness: [
        {
          code: "site.route.targets.required",
          severity: PublicSiteReadinessSeverity.BLOCKER,
          message: "Enabled forward route has no enabled target",
        },
      ],
    });
    const ordered = [live, fallback, draft, liveA, blocked]
      .sort(compareSitesForDirectory)
      .map((item) => item.id);
    expect(ordered).toEqual([6n, 5n, 3n, 2n, 4n]);
  });

  test("separates aliases from the canonical hostname across IDN forms", () => {
    const idn = site({
      canonicalHostname: "xn--zribadi-n2a.example",
      hosts: [
        { id: 1n, hostnamePattern: "xn--zribadi-n2a.example", primary: true },
        { id: 2n, hostnamePattern: "*.xn--zribadi-n2a.example" },
      ],
    });
    expect(siteDisplayHost(idn)).toBe("züribadi.example");
    expect(siteAliases(idn).map((host) => host.hostnamePattern)).toEqual([
      "*.xn--zribadi-n2a.example",
    ]);
    expect(siteAliases(site({ defaultSite: true }))).toEqual([]);
  });

  test("summarizes listener assignments, including redirects and missing listeners", () => {
    const summaries = siteListenerSummaries(
      site({
        listenerBindings: [
          { listenerId: 10n, behavior: PublicSiteListenerBehavior.SERVE },
          {
            listenerId: 11n,
            behavior: PublicSiteListenerBehavior.REDIRECT_HTTPS,
          },
          { listenerId: 99n, behavior: PublicSiteListenerBehavior.SERVE },
        ],
      }),
      listeners,
    );
    expect(summaries.map((item) => [item.name, item.detail, item.redirect])).toEqual([
      ["edge-https", "HTTPS :443", false],
      ["edge-http", "HTTP :80", true],
      ["Listener #99", "Missing", false],
    ]);
    expect(
      siteListenerSummaries(
        site({ listenerBindings: [], listenerId: 11n }),
        listeners,
      ).map((item) => item.name),
    ).toEqual(["edge-http"]);
  });

  test("filters by lifecycle and attention and searches every identifier", () => {
    const draft = site({ published: false });
    const disabled = site({ enabled: false });
    expect(siteMatchesFilter(draft, "draft")).toBe(true);
    expect(siteMatchesFilter(draft, "published")).toBe(false);
    expect(siteMatchesFilter(site(), "attention")).toBe(false);
    expect(siteMatchesFilter(site(), "attention", true)).toBe(true);
    expect(siteMatchesFilter(site({ published: false }), "attention", true)).toBe(false);
    expect(siteMatchesFilter(disabled, "attention")).toBe(true);

    const idn = site({
      id: 42n,
      canonicalHostname: "xn--zribadi-n2a.example",
      hosts: [{ id: 1n, hostnamePattern: "xn--zribadi-n2a.example" }],
    });
    for (const query of ["züri", "xn--zri", "#42", "edge-https", "APP"])
      expect(siteMatchesQuery(idn, query, listeners)).toBe(true);
    expect(siteMatchesQuery(idn, "nothing-here", listeners)).toBe(false);
    expect(
      siteMatchesQuery(site({ defaultSite: true }), "unmatched", listeners),
    ).toBe(true);
  });

  test("normalizes filter deep links and counts only owned routes", () => {
    expect(normalizeSiteDirectoryFilter("draft")).toBe("draft");
    expect(normalizeSiteDirectoryFilter(["attention"])).toBe("attention");
    expect(normalizeSiteDirectoryFilter("<script>")).toBe("all");
    const routes = [
      create(PublicRouteSchema, { id: 1n, siteId: 1n }),
      create(PublicRouteSchema, { id: 2n, siteId: 0n }),
    ];
    expect(siteRoutes(site(), routes).map((route) => route.id)).toEqual([1n]);
  });
});
