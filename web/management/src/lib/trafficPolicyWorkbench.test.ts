import { describe, expect, test } from "bun:test";
import { create } from "@bufbuild/protobuf";
import {
  PublicCacheRuleSchema,
  PublicCacheSettingsSchema,
  PublicPolicyMatchBooleanOperator,
  PublicPolicyMatchBuilderSchema,
  PublicPolicyMatchConditionOperator,
  PublicPolicyMatchConditionSchema,
  PublicPolicyMatchField,
  PublicPolicyMatchGroupSchema,
  PublicPolicyMatchRuleSchema,
  PublicRateLimitRuleSchema,
  PublicRetryFailureMode,
  PublicRetryResponseBodyMode,
  PublicRetryRuleSchema,
  PublicTrafficShaperRuleSchema,
  PublicTrafficShaperProtocolScope,
  PublicWafActivationMode,
  PublicWafCaptchaProviderSchema,
  PublicWafRuleAction,
  PublicWafRuleSchema,
  type PublicCacheRule,
  type PublicPolicyMatchCondition,
  type PublicPolicyMatchGroup,
  type PublicPolicyMatchRule,
  type PublicRateLimitRule,
  type PublicRetryRule,
  type PublicTrafficShaperRule,
  type PublicWafCaptchaProvider,
  type PublicWafRule,
} from "@/gen/proto/p2pstream/v1/management_pb";
import {
  runtimeOrderedCacheRules,
  runtimeOrderedRateLimitRules,
  runtimeOrderedTrafficShaperRules,
  runtimeOrderedWafRules,
  trafficPolicyAttentionWarnings,
} from "@/lib/trafficPolicyWorkbench";

describe("trafficPolicyWorkbench", () => {
  test("sorts policy rules by runtime priority then id", () => {
    expect(runtimeOrderedWafRules([
      wafRule({ id: 3n, priority: 2n }),
      wafRule({ id: 2n, priority: 1n }),
      wafRule({ id: 1n, priority: 1n }),
    ]).map((rule) => rule.id)).toEqual([1n, 2n, 3n]);
    expect(runtimeOrderedRateLimitRules([
      rateLimitRule({ id: 3n, priority: 2n }),
      rateLimitRule({ id: 2n, priority: 1n }),
      rateLimitRule({ id: 1n, priority: 1n }),
    ]).map((rule) => rule.id)).toEqual([1n, 2n, 3n]);
    expect(runtimeOrderedTrafficShaperRules([
      trafficShaperRule({ id: 3n, priority: 2n }),
      trafficShaperRule({ id: 2n, priority: 1n }),
      trafficShaperRule({ id: 1n, priority: 1n }),
    ]).map((rule) => rule.id)).toEqual([1n, 2n, 3n]);
    expect(runtimeOrderedCacheRules([
      cacheRule({ id: 3n, priority: 2n }),
      cacheRule({ id: 2n, priority: 1n }),
      cacheRule({ id: 1n, priority: 1n }),
    ]).map((rule) => rule.id)).toEqual([1n, 2n, 3n]);
  });

  test("emits attention warnings for policy risks", () => {
    const warnings = trafficPolicyAttentionWarnings({
      wafCaptchaProviders: [
        captchaProvider({ id: 7n, enabled: false }),
        captchaProvider({ id: 8n, enabled: true, secretKeySet: false }),
      ],
      wafRules: [
        wafRule({ id: 1n, priority: 1n, action: PublicWafRuleAction.CAPTCHA, captchaProviderId: 99n }),
        wafRule({ id: 2n, priority: 1n, enabled: false, matchRule: pathRule("/waf") }),
        wafRule({ id: 3n, priority: 2n, action: PublicWafRuleAction.CAPTCHA, captchaProviderId: 7n, matchRule: pathRule("/captcha") }),
        wafRule({ id: 4n, priority: 1n, matchRule: pathRule("/waf-enabled") }),
        wafRule({ id: 5n, priority: 3n, action: PublicWafRuleAction.CAPTCHA, captchaProviderId: 8n, matchRule: pathRule("/captcha-secret") }),
      ],
      rateLimitRules: [
        rateLimitRule({ id: 10n, priority: 1n }),
        rateLimitRule({ id: 11n, priority: 1n, enabled: false, matchRule: pathRule("/rate") }),
        rateLimitRule({ id: 12n, priority: 1n, matchRule: pathRule("/rate-enabled") }),
      ],
      trafficShaperRules: [
        trafficShaperRule({ id: 20n, priority: 1n }),
        trafficShaperRule({ id: 21n, priority: 1n, matchRule: pathRule("/shape") }),
      ],
      cacheSettings: create(PublicCacheSettingsSchema, { enabled: false }),
      cacheRules: [
        cacheRule({ id: 30n, priority: 1n }),
        cacheRule({ id: 31n, priority: 1n, matchRule: pathRule("/cache") }),
        cacheRule({ id: 32n, priority: 2n, enabled: false }),
      ],
      retryRules: [
        retryRule({ id: 40n, priority: 1n, failureMode: PublicRetryFailureMode.PRE_RESPONSE_FAILURES }),
        retryRule({ id: 41n, priority: 1n, matchRule: pathRule("/retry") }),
        retryRule({ id: 42n, priority: 2n, retryStatusCodes: [503n], matchRule: pathRule("/gateway") }),
        retryRule({ id: 43n, priority: 3n, responseBodyMode: PublicRetryResponseBodyMode.BUFFERED, maxBufferedResponseBodyBytes: 1024n, matchRule: pathRule("/completed") }),
      ],
    });

    expect(warnings.filter((warning) => warning.code === "duplicate-priority").map((warning) => warning.policyKind).sort()).toEqual([
      "cache",
      "rate-limit",
      "retry",
      "traffic-shaper",
      "waf",
    ]);
    expect(warnings.map((warning) => warning.code)).toContain("disabled-rule");
    expect(warnings.map((warning) => warning.code)).toContain("any-request-rule");
    expect(warnings.map((warning) => warning.code)).toContain("captcha-provider-missing");
    expect(warnings.map((warning) => warning.code)).toContain("captcha-provider-disabled");
    expect(warnings.map((warning) => warning.code)).toContain("captcha-provider-secret-missing");
    expect(warnings.map((warning) => warning.code)).toContain("cache-settings-disabled");
    expect(warnings.map((warning) => warning.code)).toContain("retry-duplicate-risk");
    expect(warnings.some((warning) => warning.ruleId === 42n && warning.code === "retry-duplicate-risk")).toBe(true);
    expect(warnings.some((warning) => warning.ruleId === 43n && warning.code === "retry-duplicate-risk")).toBe(true);
    expect(warnings.some((warning) => warning.ruleId === 2n && warning.code === "any-request-rule")).toBe(false);
  });
});

function pathRule(prefix: string): PublicPolicyMatchRule {
  return builderRule([
    condition({ field: PublicPolicyMatchField.PATH, operator: PublicPolicyMatchConditionOperator.PREFIX, values: [prefix] }),
  ]);
}

function builderRule(
  conditions: PublicPolicyMatchCondition[] = [],
  groups: PublicPolicyMatchGroup[] = [],
  operator = PublicPolicyMatchBooleanOperator.ALL,
): PublicPolicyMatchRule {
  return create(PublicPolicyMatchRuleSchema, {
    builder: create(PublicPolicyMatchBuilderSchema, {
      root: group(conditions, groups, operator),
    }),
  });
}

function group(
  conditions: PublicPolicyMatchCondition[] = [],
  groups: PublicPolicyMatchGroup[] = [],
  operator = PublicPolicyMatchBooleanOperator.ALL,
): PublicPolicyMatchGroup {
  return create(PublicPolicyMatchGroupSchema, {
    operator,
    conditions,
    groups,
  });
}

function condition(overrides: Partial<PublicPolicyMatchCondition>): PublicPolicyMatchCondition {
  return create(PublicPolicyMatchConditionSchema, {
    field: overrides.field ?? PublicPolicyMatchField.PATH,
    name: overrides.name ?? "",
    operator: overrides.operator ?? PublicPolicyMatchConditionOperator.EQUALS,
    values: overrides.values ? [...overrides.values] : [],
    negated: overrides.negated ?? false,
  });
}

function rateLimitRule(overrides: Partial<PublicRateLimitRule>): PublicRateLimitRule {
  return create(PublicRateLimitRuleSchema, {
    id: overrides.id ?? 1n,
    name: overrides.name ?? `rate-${overrides.id?.toString() ?? "1"}`,
    priority: overrides.priority ?? 1n,
    enabled: overrides.enabled ?? true,
    matchRule: overrides.matchRule,
  });
}

function trafficShaperRule(overrides: Partial<PublicTrafficShaperRule>): PublicTrafficShaperRule {
  return create(PublicTrafficShaperRuleSchema, {
    id: overrides.id ?? 1n,
    name: overrides.name ?? `shape-${overrides.id?.toString() ?? "1"}`,
    priority: overrides.priority ?? 1n,
    enabled: overrides.enabled ?? true,
    protocolScope: overrides.protocolScope ?? PublicTrafficShaperProtocolScope.ALL,
    matchRule: overrides.matchRule,
  });
}

function wafRule(overrides: Partial<PublicWafRule>): PublicWafRule {
  return create(PublicWafRuleSchema, {
    id: overrides.id ?? 1n,
    name: overrides.name ?? `waf-${overrides.id?.toString() ?? "1"}`,
    priority: overrides.priority ?? 1n,
    enabled: overrides.enabled ?? true,
    activationMode: overrides.activationMode ?? PublicWafActivationMode.ALWAYS,
    action: overrides.action ?? PublicWafRuleAction.BLOCK,
    captchaProviderId: overrides.captchaProviderId ?? 0n,
    matchRule: overrides.matchRule,
    geoRestriction: overrides.geoRestriction,
  });
}

function cacheRule(overrides: Partial<PublicCacheRule>): PublicCacheRule {
  return create(PublicCacheRuleSchema, {
    id: overrides.id ?? 1n,
    name: overrides.name ?? `cache-${overrides.id?.toString() ?? "1"}`,
    priority: overrides.priority ?? 1n,
    enabled: overrides.enabled ?? true,
    routeIds: overrides.routeIds ?? [],
    targetIds: overrides.targetIds ?? [],
    matchRule: overrides.matchRule,
  });
}

function retryRule(overrides: Partial<PublicRetryRule>): PublicRetryRule {
  return create(PublicRetryRuleSchema, {
    id: overrides.id ?? 1n,
    name: overrides.name ?? `retry-${overrides.id?.toString() ?? "1"}`,
    priority: overrides.priority ?? 1n,
    enabled: overrides.enabled ?? true,
    methods: overrides.methods ?? ["GET", "HEAD"],
    maxRetries: overrides.maxRetries ?? 1n,
    failureMode: overrides.failureMode ?? PublicRetryFailureMode.CONNECTION_FAILURES,
    retryStatusCodes: overrides.retryStatusCodes ?? [],
    responseBodyMode: overrides.responseBodyMode ?? PublicRetryResponseBodyMode.STREAM,
    maxBufferedResponseBodyBytes: overrides.maxBufferedResponseBodyBytes ?? 0n,
    maxBufferedResponseWaitMillis: overrides.maxBufferedResponseWaitMillis ?? 0n,
    routeIds: overrides.routeIds ?? [],
    targetIds: overrides.targetIds ?? [],
    matchRule: overrides.matchRule,
  });
}

function captchaProvider(overrides: Partial<PublicWafCaptchaProvider>): PublicWafCaptchaProvider {
  return create(PublicWafCaptchaProviderSchema, {
    id: overrides.id ?? 1n,
    name: overrides.name ?? `provider-${overrides.id?.toString() ?? "1"}`,
    enabled: overrides.enabled ?? true,
    secretKeySet: overrides.secretKeySet ?? true,
  });
}
