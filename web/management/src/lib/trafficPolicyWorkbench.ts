import {
  PublicPolicyMatchBooleanOperator,
  PublicRetryFailureMode,
  PublicRetryResponseBodyMode,
  PublicWafRuleAction,
  type GetPublicProxyConfigResponse,
  type PublicCacheRule,
  type PublicPolicyMatchGroup,
  type PublicPolicyMatchRule,
  type PublicRateLimitRule,
  type PublicRetryRule,
  type PublicTrafficShaperRule,
  type PublicWafCaptchaProvider,
  type PublicWafRule,
} from "@/gen/proto/p2pstream/v1/management_pb";

export type TrafficPolicyKind = "waf" | "rate-limit" | "traffic-shaper" | "cache" | "retry";

export type TrafficPolicyWorkbenchConfig = Partial<Pick<
  GetPublicProxyConfigResponse,
  "rateLimitRules" | "trafficShaperRules" | "wafRules" | "wafCaptchaProviders" | "cacheSettings" | "cacheRules" | "retryRules"
>>;

export type TrafficPolicyAttentionWarningCode =
  | "duplicate-priority"
  | "disabled-rule"
  | "any-request-rule"
  | "captcha-provider-missing"
  | "captcha-provider-disabled"
  | "captcha-provider-secret-missing"
  | "cache-settings-disabled"
  | "retry-duplicate-risk";

export type TrafficPolicyAttentionWarning = {
  code: TrafficPolicyAttentionWarningCode;
  message: string;
  policyKind?: TrafficPolicyKind;
  ruleId?: bigint;
  ruleIds?: bigint[];
  providerId?: bigint;
  priority?: bigint;
};

type ConstantMatchState = "always-match" | "always-miss" | "variable";

export function runtimeOrderedWafRules(rules: readonly PublicWafRule[]): PublicWafRule[] {
  return runtimeOrderedRules(rules);
}

export function runtimeOrderedRateLimitRules(rules: readonly PublicRateLimitRule[]): PublicRateLimitRule[] {
  return runtimeOrderedRules(rules);
}

export function runtimeOrderedTrafficShaperRules(rules: readonly PublicTrafficShaperRule[]): PublicTrafficShaperRule[] {
  return runtimeOrderedRules(rules);
}

export function runtimeOrderedCacheRules(rules: readonly PublicCacheRule[]): PublicCacheRule[] {
  return runtimeOrderedRules(rules);
}

export function trafficPolicyRuleMatchesAnyRequest(matchRule: PublicPolicyMatchRule | undefined): boolean {
  if (!matchRule) return true;
  if (matchRule.builder?.root) return constantGroupState(matchRule.builder.root) === "always-match";
  const expression = matchRule.celExpression.trim();
  return expression === "" || expression === "true";
}

export function trafficPolicyAttentionWarnings(config: TrafficPolicyWorkbenchConfig): TrafficPolicyAttentionWarning[] {
  const warnings: TrafficPolicyAttentionWarning[] = [];
  const rateLimitRules = config.rateLimitRules ?? [];
  const trafficShaperRules = config.trafficShaperRules ?? [];
  const wafRules = config.wafRules ?? [];
  const cacheRules = config.cacheRules ?? [];
  const retryRules = config.retryRules ?? [];

  warnings.push(...duplicatePriorityWarnings("waf", wafRules));
  warnings.push(...duplicatePriorityWarnings("rate-limit", rateLimitRules));
  warnings.push(...duplicatePriorityWarnings("traffic-shaper", trafficShaperRules));
  warnings.push(...duplicatePriorityWarnings("cache", cacheRules));
  warnings.push(...duplicatePriorityWarnings("retry", retryRules));

  warnings.push(...ruleShapeWarnings("waf", wafRules));
  warnings.push(...ruleShapeWarnings("rate-limit", rateLimitRules));
  warnings.push(...ruleShapeWarnings("traffic-shaper", trafficShaperRules));
  warnings.push(...ruleShapeWarnings("cache", cacheRules));
  warnings.push(...ruleShapeWarnings("retry", retryRules));

  warnings.push(...captchaProviderWarnings(wafRules, config.wafCaptchaProviders ?? []));

  if ((config.cacheSettings?.enabled === false) && cacheRules.some((rule) => rule.enabled)) {
    warnings.push({
      code: "cache-settings-disabled",
      policyKind: "cache",
      message: "Cache settings are disabled while one or more cache rules are enabled.",
    });
  }

  for (const rule of retryRules) {
    if (!rule.enabled || !retryRuleHasDuplicateRisk(rule)) continue;
    warnings.push({
      code: "retry-duplicate-risk",
      policyKind: "retry",
      ruleId: rule.id,
      message: `Retry rule ${ruleDisplayName(rule)} may repeat a request after the upstream has observed it.`,
    });
  }

  return warnings;
}

function runtimeOrderedRules<T extends { priority: bigint; id: bigint }>(rules: readonly T[]): T[] {
  return [...rules].sort((a, b) => {
    if (a.priority !== b.priority) return a.priority < b.priority ? -1 : 1;
    if (a.id === b.id) return 0;
    return a.id < b.id ? -1 : 1;
  });
}

function retryRuleHasDuplicateRisk(rule: PublicRetryRule): boolean {
  return rule.failureMode === PublicRetryFailureMode.PRE_RESPONSE_FAILURES ||
    rule.retryStatusCodes.length > 0 ||
    rule.responseBodyMode === PublicRetryResponseBodyMode.BUFFERED ||
    rule.methods.some((method) => !["GET", "HEAD", "OPTIONS"].includes(method));
}

function duplicatePriorityWarnings<T extends { id: bigint; priority: bigint; enabled?: boolean }>(
  kind: TrafficPolicyKind,
  rules: readonly T[],
): TrafficPolicyAttentionWarning[] {
  const byPriority = new Map<string, T[]>();
  for (const rule of rules.filter((rule) => rule.enabled !== false)) {
    const key = rule.priority.toString();
    const bucket = byPriority.get(key) ?? [];
    bucket.push(rule);
    byPriority.set(key, bucket);
  }
  const warnings: TrafficPolicyAttentionWarning[] = [];
  for (const bucket of byPriority.values()) {
    if (bucket.length < 2) continue;
    warnings.push({
      code: "duplicate-priority",
      policyKind: kind,
      priority: bucket[0].priority,
      ruleIds: bucket.map((rule) => rule.id),
      message: `${policyKindLabel(kind)} priority ${bucket[0].priority.toString()} is used by ${bucket.length.toString()} enabled rules.`,
    });
  }
  return warnings;
}

function ruleShapeWarnings<T extends { id: bigint; name: string; enabled: boolean; matchRule?: PublicPolicyMatchRule | undefined }>(
  kind: TrafficPolicyKind,
  rules: readonly T[],
): TrafficPolicyAttentionWarning[] {
  const warnings: TrafficPolicyAttentionWarning[] = [];
  for (const rule of rules) {
    if (!rule.enabled) {
      warnings.push({
        code: "disabled-rule",
        policyKind: kind,
        ruleId: rule.id,
        message: `${policyKindLabel(kind)} rule ${ruleDisplayName(rule)} is disabled.`,
      });
    }
    if (rule.enabled && trafficPolicyRuleMatchesAnyRequest(rule.matchRule)) {
      warnings.push({
        code: "any-request-rule",
        policyKind: kind,
        ruleId: rule.id,
        message: `${policyKindLabel(kind)} rule ${ruleDisplayName(rule)} applies to any request.`,
      });
    }
  }
  return warnings;
}

function captchaProviderWarnings(
  rules: readonly PublicWafRule[],
  providers: readonly PublicWafCaptchaProvider[],
): TrafficPolicyAttentionWarning[] {
  const providerById = new Map(providers.map((provider) => [provider.id.toString(), provider]));
  const warnings: TrafficPolicyAttentionWarning[] = [];
  for (const rule of rules) {
    if (!rule.enabled) continue;
    if (rule.action !== PublicWafRuleAction.CAPTCHA) continue;
    const provider = providerById.get(rule.captchaProviderId.toString());
    if (!provider) {
      warnings.push({
        code: "captcha-provider-missing",
        policyKind: "waf",
        ruleId: rule.id,
        providerId: rule.captchaProviderId,
        message: `WAF captcha rule ${ruleDisplayName(rule)} references a missing captcha provider.`,
      });
    } else if (!provider.enabled) {
      warnings.push({
        code: "captcha-provider-disabled",
        policyKind: "waf",
        ruleId: rule.id,
        providerId: provider.id,
        message: `WAF captcha rule ${ruleDisplayName(rule)} uses disabled captcha provider ${provider.name || provider.id.toString()}.`,
      });
    } else if (!provider.secretKeySet) {
      warnings.push({
        code: "captcha-provider-secret-missing",
        policyKind: "waf",
        ruleId: rule.id,
        providerId: provider.id,
        message: `WAF captcha rule ${ruleDisplayName(rule)} uses captcha provider ${provider.name || provider.id.toString()} without a saved secret.`,
      });
    }
  }
  return warnings;
}

function constantGroupState(group: PublicPolicyMatchGroup): ConstantMatchState {
  const parts: ConstantMatchState[] = [
    ...group.conditions.map((): ConstantMatchState => "variable"),
    ...group.groups.map(constantGroupState),
  ];
  const joined = group.operator === PublicPolicyMatchBooleanOperator.ANY
    ? constantOrState(parts)
    : constantAndState(parts);
  return group.negated ? negateConstantState(joined) : joined;
}

function constantAndState(parts: readonly ConstantMatchState[]): ConstantMatchState {
  if (!parts.length) return "always-match";
  if (parts.some((part) => part === "always-miss")) return "always-miss";
  return parts.every((part) => part === "always-match") ? "always-match" : "variable";
}

function constantOrState(parts: readonly ConstantMatchState[]): ConstantMatchState {
  if (!parts.length) return "always-match";
  if (parts.some((part) => part === "always-match")) return "always-match";
  return parts.every((part) => part === "always-miss") ? "always-miss" : "variable";
}

function negateConstantState(state: ConstantMatchState): ConstantMatchState {
  if (state === "always-match") return "always-miss";
  if (state === "always-miss") return "always-match";
  return "variable";
}

function ruleDisplayName(rule: { id: bigint; name: string }): string {
  return rule.name.trim() || `#${rule.id.toString()}`;
}

function policyKindLabel(kind: TrafficPolicyKind): string {
  switch (kind) {
    case "rate-limit":
      return "Rate limit";
    case "traffic-shaper":
      return "Traffic shaper";
    case "cache":
      return "Cache";
    default:
      return "WAF";
  }
}
