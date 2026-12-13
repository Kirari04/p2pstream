import { create } from "@bufbuild/protobuf";
import { describe, expect, test } from "bun:test";
import {
  PublicGeoIpDatabaseStatusSchema,
  PublicGeoIpSettingsSchema,
  PublicWafGeoRestrictionMode,
  PublicWafGeoRestrictionSchema,
  PublicWafRuleSchema,
} from "@/gen/proto/p2pstream/v1/management_pb";
import {
  WAF_SECTION_KEYS,
  WAF_SECTION_LABELS,
  WAF_SECTION_PATHS,
  geoIpAvailability,
  geoIpAvailabilityLabel,
  normalizeWafSection,
  wafRuleSetupLinks,
  wafRuleUsesGeography,
} from "@/lib/wafPolicySections";

function geoIp(enabled: boolean, ready: boolean) {
  return create(PublicGeoIpSettingsSchema, {
    enabled,
    databaseStatus: create(PublicGeoIpDatabaseStatusSchema, { ready }),
  });
}

function rule(mode?: PublicWafGeoRestrictionMode) {
  return create(PublicWafRuleSchema, {
    id: 1n,
    geoRestriction: mode === undefined ? undefined : create(PublicWafGeoRestrictionSchema, { mode, countryCodes: ["DE"] }),
  });
}

describe("wafPolicySections", () => {
  test("keeps rules on the WAF path and nests the other pages below it", () => {
    expect(WAF_SECTION_KEYS).toEqual(["rules", "captcha-providers", "geoip", "trusted-proxies"]);
    expect(WAF_SECTION_PATHS.rules).toBe("/policies/waf");
    for (const key of WAF_SECTION_KEYS.filter((item) => item !== "rules")) {
      expect(WAF_SECTION_PATHS[key]).toBe(`/policies/waf/${key}`);
      expect(WAF_SECTION_LABELS[key]).not.toBe("");
    }
  });

  test("resolves the nested route param and falls back to rules", () => {
    expect(normalizeWafSection("geoip")).toBe("geoip");
    expect(normalizeWafSection(["trusted-proxies"])).toBe("trusted-proxies");
    expect(normalizeWafSection("captcha-providers")).toBe("captcha-providers");
    expect(normalizeWafSection(undefined)).toBe("rules");
    expect(normalizeWafSection("")).toBe("rules");
    expect(normalizeWafSection("providers")).toBe("rules");
  });

  test("summarizes GeoIP availability for the tab and rule rows", () => {
    expect(geoIpAvailability(undefined)).toBe("off");
    expect(geoIpAvailability(geoIp(false, true))).toBe("off");
    expect(geoIpAvailability(geoIp(true, false))).toBe("not-ready");
    expect(geoIpAvailability(geoIp(true, true))).toBe("ready");
    expect(geoIpAvailabilityLabel("off")).toBe("Off");
    expect(geoIpAvailabilityLabel("not-ready")).toBe("Not ready");
    expect(geoIpAvailabilityLabel("ready")).toBe("Ready");
  });

  test("detects geography-targeted rules", () => {
    expect(wafRuleUsesGeography(rule())).toBe(false);
    expect(wafRuleUsesGeography(rule(PublicWafGeoRestrictionMode.UNSPECIFIED))).toBe(false);
    expect(wafRuleUsesGeography(rule(PublicWafGeoRestrictionMode.DISABLED))).toBe(false);
    expect(wafRuleUsesGeography(rule(PublicWafGeoRestrictionMode.SELECTED_COUNTRIES))).toBe(true);
    expect(wafRuleUsesGeography(rule(PublicWafGeoRestrictionMode.OUTSIDE_SELECTED_COUNTRIES))).toBe(true);
  });

  test("links a rule only to the page that can fix its unmet dependency", () => {
    const plain = rule();
    const geo = rule(PublicWafGeoRestrictionMode.SELECTED_COUNTRIES);

    expect(wafRuleSetupLinks(plain, [], geoIp(false, false))).toEqual([]);
    expect(wafRuleSetupLinks(geo, [], geoIp(true, true))).toEqual([]);
    expect(wafRuleSetupLinks(plain, [{ code: "duplicate-priority" }, { code: "any-request-rule" }], geoIp(true, true))).toEqual([]);

    for (const code of ["captcha-provider-missing", "captcha-provider-disabled", "captcha-provider-secret-missing"] as const) {
      expect(wafRuleSetupLinks(plain, [{ code }], geoIp(true, true))).toEqual([
        { key: "captcha-provider", issue: "", label: "Open Captcha Providers", path: "/policies/waf/captcha-providers" },
      ]);
    }

    expect(wafRuleSetupLinks(geo, [], geoIp(false, false))).toEqual([
      { key: "geoip", issue: "GeoIP off", label: "Open GeoIP", path: "/policies/waf/geoip" },
    ]);
    expect(wafRuleSetupLinks(geo, [], geoIp(true, false))).toEqual([
      { key: "geoip", issue: "GeoIP not ready", label: "Open GeoIP", path: "/policies/waf/geoip" },
    ]);
    expect(wafRuleSetupLinks(geo, [{ code: "captcha-provider-disabled" }], undefined).map((link) => link.key)).toEqual([
      "captcha-provider",
      "geoip",
    ]);
  });
});
