import {
  PublicWafGeoRestrictionMode,
  type PublicGeoIpSettings,
  type PublicWafRule,
} from "@/gen/proto/p2pstream/v1/management_pb";
import type { TrafficPolicyAttentionWarning } from "@/lib/trafficPolicyWorkbench";

/**
 * WAF is one Traffic Policy section split into operator jobs. Rules stay on
 * the section's own path so existing `/policies/waf` links keep working; the
 * other jobs are nested routes below it.
 */
export const WAF_SECTION_KEYS = ["rules", "captcha-providers", "geoip", "trusted-proxies"] as const;
export type WafSectionKey = typeof WAF_SECTION_KEYS[number];

export const WAF_SECTION_PATHS: Readonly<Record<WafSectionKey, string>> = {
  rules: "/policies/waf",
  "captcha-providers": "/policies/waf/captcha-providers",
  geoip: "/policies/waf/geoip",
  "trusted-proxies": "/policies/waf/trusted-proxies",
};

export const WAF_SECTION_LABELS: Readonly<Record<WafSectionKey, string>> = {
  rules: "Rules",
  "captcha-providers": "Captcha Providers",
  geoip: "GeoIP",
  "trusted-proxies": "Trusted Proxies",
};

/** Resolve the `:wafSection` route param; anything unknown is the rules page. */
export function normalizeWafSection(value: unknown): WafSectionKey {
  const section = Array.isArray(value) ? value[0] : value;
  return WAF_SECTION_KEYS.includes(section as WafSectionKey) ? section as WafSectionKey : "rules";
}

export type GeoIpAvailability = "off" | "not-ready" | "ready";

export function geoIpAvailability(settings?: Pick<PublicGeoIpSettings, "enabled" | "databaseStatus"> | null): GeoIpAvailability {
  if (!settings?.enabled) return "off";
  return settings.databaseStatus?.ready ? "ready" : "not-ready";
}

export function geoIpAvailabilityLabel(availability: GeoIpAvailability): string {
  switch (availability) {
    case "ready": return "Ready";
    case "not-ready": return "Not ready";
    default: return "Off";
  }
}

export function wafRuleUsesGeography(rule: Pick<PublicWafRule, "geoRestriction">): boolean {
  const mode = rule.geoRestriction?.mode;
  // An unset mode (UNSPECIFIED) means no restriction, the same as DISABLED.
  return Boolean(mode) && mode !== PublicWafGeoRestrictionMode.DISABLED;
}

export type WafRuleSetupLink = Readonly<{
  key: "captcha-provider" | "geoip";
  /** Short state shown next to the rule, e.g. "GeoIP off". */
  issue: string;
  /** Link text naming the page that can fix it. */
  label: string;
  path: string;
}>;

const CAPTCHA_PROVIDER_WARNING_CODES = new Set<TrafficPolicyAttentionWarning["code"]>([
  "captcha-provider-missing",
  "captcha-provider-disabled",
  "captcha-provider-secret-missing",
]);

/**
 * A rule's unmet dependencies on the other WAF pages. Healthy rules return
 * nothing: the adjacent tabs already reach providers and GeoIP, so a row only
 * carries a link when that page is where its problem gets fixed.
 */
export function wafRuleSetupLinks(
  rule: Pick<PublicWafRule, "geoRestriction">,
  warnings: readonly Pick<TrafficPolicyAttentionWarning, "code">[],
  geoIpSettings?: Pick<PublicGeoIpSettings, "enabled" | "databaseStatus"> | null,
): WafRuleSetupLink[] {
  const links: WafRuleSetupLink[] = [];
  if (warnings.some((warning) => CAPTCHA_PROVIDER_WARNING_CODES.has(warning.code))) {
    links.push({
      key: "captcha-provider",
      issue: "",
      label: "Open Captcha Providers",
      path: WAF_SECTION_PATHS["captcha-providers"],
    });
  }
  if (wafRuleUsesGeography(rule)) {
    const availability = geoIpAvailability(geoIpSettings);
    if (availability !== "ready") {
      links.push({
        key: "geoip",
        issue: availability === "off" ? "GeoIP off" : "GeoIP not ready",
        label: "Open GeoIP",
        path: WAF_SECTION_PATHS.geoip,
      });
    }
  }
  return links;
}
