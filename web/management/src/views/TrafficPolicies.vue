<script setup lang="ts">
import { toJsonString } from "@bufbuild/protobuf";
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from "vue";
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRoute } from "vue-router";
import { Pencil as PencilIcon } from "@lucide/vue";
import { Plus as PlusIcon } from "@lucide/vue";
import { Search as SearchIcon } from "@lucide/vue";
import { Trash2 as TrashIcon } from "@lucide/vue";
import { X as XIcon } from "@lucide/vue";
import { NButton, NCheckbox, NInput, NInputNumber, NTag } from "naive-ui";
import PageHeader from "@/components/kit/PageHeader.vue";
import PageTabs, { type PageTabSection } from "@/components/kit/PageTabs.vue";
import { useManagementClient } from "@/composables/useManagementClient";
import EmptyState from "@/components/kit/EmptyState.vue";
import PublicProxyEditorHost from "@/components/editors/PublicProxyEditorHost.vue";
import PublicAccessControlSettings from "@/components/traffic-policy/PublicAccessControlSettings.vue";
import PublicGeoIpSettings from "@/components/traffic-policy/PublicGeoIpSettings.vue";
import PublicTrustedProxySettings from "@/components/traffic-policy/PublicTrustedProxySettings.vue";
import CacheStorageUsage from "@/components/traffic-policy/CacheStorageUsage.vue";
import AccessibleSelect from "@/components/ui/AccessibleSelect.vue";
import { useConfirmDialog } from "@/composables/useConfirmDialog";
import { useManagementContext } from "@/composables/useManagementContext";
import { BUSY_REASON } from "@/lib/disabledReasons";
import {
  bytesToKiB,
  bytesToMiB,
  cacheQueryModeLabel,
  cacheRuleMatchSummary,
  cacheRuleSummary,
  cacheScopeLabel,
  cacheTtlModeLabel,
  kiBToBytes,
  miBToBytes,
  publicPolicyMatchSummary,
  rateLimitAlgorithmLabel,
  rateLimitKeySummary,
  rateLimitRuleSummary,
  trafficShaperBudgetSummary,
  trafficShaperKeySummary,
  trafficShaperProtocolScopeLabel,
  trafficShaperRuleSummary,
  trafficShaperScopeLabel,
  wafActionLabel,
  wafActivationLabel,
  wafProviderLabel,
  wafRuleSummary,
} from "@/lib/publicProxyLabels";
import { naiveTagType } from "@/lib/naiveUi";
import {
  runtimeOrderedCacheRules,
  runtimeOrderedRateLimitRules,
  runtimeOrderedTrafficShaperRules,
  runtimeOrderedWafRules,
  trafficPolicyAttentionWarnings,
  type TrafficPolicyAttentionWarning,
  type TrafficPolicyKind,
} from "@/lib/trafficPolicyWorkbench";
import {
  WAF_SECTION_KEYS,
  WAF_SECTION_LABELS,
  WAF_SECTION_PATHS,
  geoIpAvailability,
  geoIpAvailabilityLabel,
  normalizeWafSection,
  wafRuleSetupLinks,
  type WafRuleSetupLink,
  type WafSectionKey,
} from "@/lib/wafPolicySections";
import type {
  PublicCacheRule,
  PublicCacheSettings,
  PublicPolicyMatchRule,
  PublicRateLimitRule,
  PublicRetryRule,
  PublicTrafficShaperRule,
  PublicWafCaptchaProvider,
  PublicWafRule,
} from "@/gen/proto/p2pstream/v1/management_pb";
import {
  PublicPolicyMatchRuleSchema,
  PublicRetryBodyMode,
  PublicRetryFailureMode,
  PublicRetryResponseBodyMode,
  PublicWafRuleAction,
} from "@/gen/proto/p2pstream/v1/management_pb";

const policySectionKeys = ["rate-limits", "waf", "access", "cache", "retries", "traffic-shaper"] as const;
type PolicySectionKey = typeof policySectionKeys[number];
type PolicySectionMeta = {
  key: PolicySectionKey;
  label: string;
};
type PolicyFilterStatus = "all" | "enabled" | "disabled";
type PolicyFilter = {
  text: string;
  status: PolicyFilterStatus;
};
type CacheSettingsDraft = {
  enabled: boolean;
  maxDiskMiB: number;
  maxMemoryMiB: number;
  hotObjectKiB: number;
  maxEntries: number;
  cleanupIntervalSeconds: number;
};
type CacheSettingsField = Exclude<keyof CacheSettingsDraft, "enabled">;

const managementClient = useManagementClient();
const route = useRoute();

const {
  dashboard,
  publicProxyConfig,
  isBusy,
  runManagementAction,
} = useManagementContext();

const config = computed(() => publicProxyConfig.value ?? null);
const rateLimitRules = computed(() => runtimeOrderedRateLimitRules(config.value?.rateLimitRules ?? []));
const cacheRules = computed(() => runtimeOrderedCacheRules(config.value?.cacheRules ?? []));
const retryRules = computed(() => [...(config.value?.retryRules ?? [])].sort((left, right) => {
  if (left.priority === right.priority) return left.id < right.id ? -1 : left.id > right.id ? 1 : 0;
  return left.priority < right.priority ? -1 : 1;
}));
const cacheSettings = computed(() => config.value?.cacheSettings ?? null);
const wafRules = computed(() => runtimeOrderedWafRules(config.value?.wafRules ?? []));
const wafCaptchaProviders = computed(() => config.value?.wafCaptchaProviders ?? []);
const trafficShaperRules = computed(() => runtimeOrderedTrafficShaperRules(config.value?.trafficShaperRules ?? []));
const enabledRateLimitRules = computed(() => rateLimitRules.value.filter((rule) => rule.enabled).length);
const enabledWafRules = computed(() => wafRules.value.filter((rule) => rule.enabled).length);
const accessPolicies = computed(() => config.value?.accessPolicies ?? []);
const enabledAccessPolicies = computed(() => accessPolicies.value.filter((policy) => policy.enabled).length);
const enabledCacheRules = computed(() => cacheRules.value.filter((rule) => rule.enabled).length);
const enabledRetryRules = computed(() => retryRules.value.filter((rule) => rule.enabled).length);
const enabledTrafficShapers = computed(() => trafficShaperRules.value.filter((rule) => rule.enabled).length);
const policyFilters = reactive<Record<PolicySectionKey, PolicyFilter>>({
  "rate-limits": { text: "", status: "all" },
  waf: { text: "", status: "all" },
  access: { text: "", status: "all" },
  cache: { text: "", status: "all" },
  retries: { text: "", status: "all" },
  "traffic-shaper": { text: "", status: "all" },
});
const policyFilterStatusOptions = [
  { label: "All states", value: "all" },
  { label: "Enabled", value: "enabled" },
  { label: "Disabled", value: "disabled" },
];
const policyAttention = computed(() => trafficPolicyAttentionWarnings({
  rateLimitRules: rateLimitRules.value,
  trafficShaperRules: trafficShaperRules.value,
  wafRules: wafRules.value,
  wafCaptchaProviders: wafCaptchaProviders.value,
  cacheSettings: cacheSettings.value ?? undefined,
  cacheRules: cacheRules.value,
  retryRules: retryRules.value,
}));
const filteredRateLimitRules = computed(() => filterPolicyRules(rateLimitRules.value, "rate-limit", "rate-limits", rateLimitSearchText));
const filteredWafRules = computed(() => filterPolicyRules(wafRules.value, "waf", "waf", wafSearchText));
const filteredCacheRules = computed(() => filterPolicyRules(cacheRules.value, "cache", "cache", cacheSearchText));
const filteredRetryRules = computed(() => {
  const filter = policyFilters.retries;
  const needle = filter.text.trim().toLowerCase();
  return retryRules.value.filter((rule) => {
    if (filter.status === "enabled" && !rule.enabled) return false;
    if (filter.status === "disabled" && rule.enabled) return false;
    return !needle || retrySearchText(rule).toLowerCase().includes(needle);
  });
});
const filteredTrafficShaperRules = computed(() => filterPolicyRules(trafficShaperRules.value, "traffic-shaper", "traffic-shaper", trafficShaperSearchText));

const editorHost = ref<InstanceType<typeof PublicProxyEditorHost> | null>(null);
const { confirm } = useConfirmDialog();

const cacheSettingsForm = reactive<CacheSettingsDraft>({
  enabled: true,
  maxDiskMiB: 1024,
  maxMemoryMiB: 128,
  hotObjectKiB: 256,
  maxEntries: 100000,
  cleanupIntervalSeconds: 60,
});
const cacheSettingsDirty = ref(false);
let cacheSettingsSyncing = false;

const policySections: readonly PolicySectionMeta[] = [
  {
    key: "rate-limits",
    label: "Rate Limits",
  },
  {
    key: "waf",
    label: "WAF",
  },
  {
    key: "access",
    label: "Access",
  },
  {
    key: "cache",
    label: "Cache",
  },
  {
    key: "retries",
    label: "Retries",
  },
  {
    key: "traffic-shaper",
    label: "Traffic Shaper",
  },
];
const activePolicySection = computed<PolicySectionKey>(() => normalizePolicySection(route.params.section));
const policySectionCounts = computed<Record<PolicySectionKey, string>>(() => ({
  "rate-limits": `${enabledRateLimitRules.value}/${rateLimitRules.value.length}`,
  waf: `${enabledWafRules.value}/${wafRules.value.length}`,
  access: `${enabledAccessPolicies.value}/${accessPolicies.value.length}`,
  cache: `${enabledCacheRules.value}/${cacheRules.value.length}`,
  retries: `${enabledRetryRules.value}/${retryRules.value.length}`,
  "traffic-shaper": `${enabledTrafficShapers.value}/${trafficShaperRules.value.length}`,
}));
const policyTabSections = computed<PageTabSection[]>(() => policySections.map((section) => ({
  key: section.key,
  label: section.label,
  path: `/policies/${section.key}`,
  badge: policySectionCounts.value[section.key] === "0/0" ? undefined : policySectionCounts.value[section.key],
})));
// WAF splits into one page per operator job. The rule count already sits on
// the WAF tab above, so the nested tabs carry only what the rules depend on.
const activeWafSection = computed<WafSectionKey>(() => (
  activePolicySection.value === "waf" ? normalizeWafSection(route.params.wafSection) : "rules"
));
const trustedProxySourceCount = computed(() => (
  (config.value?.trustedProxySources ?? []).filter((source) => source.enabled).length
));
const wafTabBadges = computed<Record<WafSectionKey, string | undefined>>(() => ({
  rules: undefined,
  "captcha-providers": wafCaptchaProviders.value.length ? wafCaptchaProviders.value.length.toString() : undefined,
  geoip: config.value ? geoIpAvailabilityLabel(geoIpAvailability(config.value.geoIpSettings)) : undefined,
  "trusted-proxies": trustedProxySourceCount.value ? trustedProxySourceCount.value.toString() : undefined,
}));
const wafTabSections = computed<PageTabSection[]>(() => WAF_SECTION_KEYS.map((key) => ({
  key,
  label: WAF_SECTION_LABELS[key],
  path: WAF_SECTION_PATHS[key],
  badge: wafTabBadges.value[key],
})));
const captchaRuleCountByProvider = computed(() => {
  const counts = new Map<string, number>();
  for (const rule of wafRules.value) {
    if (rule.action !== PublicWafRuleAction.CAPTCHA) continue;
    const id = rule.captchaProviderId.toString();
    counts.set(id, (counts.get(id) ?? 0) + 1);
  }
  return counts;
});
const policyDocLink = computed(() => {
  if (activePolicySection.value === "retries") {
    return { label: "Retry rules docs", href: "https://kirari04.github.io/p2pstream/concepts/request-retries" };
  }
  if (activePolicySection.value === "waf" && activeWafSection.value === "geoip") {
    return { label: "GeoIP setup docs", href: "https://kirari04.github.io/p2pstream/reference/waf#set-up-geolite2-country" };
  }
  if (activePolicySection.value === "waf" && activeWafSection.value === "trusted-proxies") {
    return { label: "Trusted proxy docs", href: "https://kirari04.github.io/p2pstream/reference/waf#trusted-proxies-and-cdns" };
  }
  return { label: "Policy execution docs", href: "https://kirari04.github.io/p2pstream/concepts/architecture#runtime-behavior" };
});
const cacheSettingsErrors = computed<Record<CacheSettingsField, string>>(() => ({
  maxDiskMiB: positiveWholeNumberError(cacheSettingsForm.maxDiskMiB, "Disk budget", "MiB"),
  maxMemoryMiB: positiveWholeNumberError(cacheSettingsForm.maxMemoryMiB, "Memory budget", "MiB"),
  hotObjectKiB: hotObjectLimitError(),
  maxEntries: maxEntriesError(),
  cleanupIntervalSeconds: cleanupIntervalError(),
}));
const cacheSettingsDisabledReason = computed(() => {
  if (isBusy.value) return BUSY_REASON;
  return Object.values(cacheSettingsErrors.value).find(Boolean) ?? "";
});
const cacheSettingsSaveDisabledReason = computed(() => (
  cacheSettingsDisabledReason.value || (!cacheSettingsDirty.value ? "No unsaved cache settings." : "")
));

watch(cacheSettings, (settings) => {
  if (!cacheSettingsDirty.value) syncCacheSettingsForm(cacheSettingsDraftFromProto(settings));
}, { immediate: true });
watch(cacheSettingsForm, () => {
  if (!cacheSettingsSyncing) cacheSettingsDirty.value = true;
}, { deep: true, flush: "sync" });

onBeforeRouteUpdate(async (to, from) => {
  if (from.params.section !== "cache" || to.params.section === "cache") return true;
  return confirmDiscardCacheSettings();
});
onBeforeRouteLeave(() => confirmDiscardCacheSettings());
onMounted(() => window.addEventListener("beforeunload", protectCacheSettingsBeforeUnload));
onBeforeUnmount(() => window.removeEventListener("beforeunload", protectCacheSettingsBeforeUnload));

async function run(action: () => Promise<void>, successMessage?: string): Promise<boolean> {
  if (!runManagementAction) return false;
  return runManagementAction(action, successMessage);
}

function normalizePolicySection(value: unknown): PolicySectionKey {
  const section = Array.isArray(value) ? value[0] : value;
  return policySectionKeys.includes(section as PolicySectionKey) ? section as PolicySectionKey : "rate-limits";
}

function countLabel(count: number, singular: string, plural = `${singular}s`): string {
  return `${count.toString()} ${count === 1 ? singular : plural}`;
}

function isPolicyFilterActive(section: PolicySectionKey): boolean {
  const filter = policyFilters[section];
  return Boolean(filter.text.trim()) || filter.status !== "all";
}

function policyFilterResultLabel(section: PolicySectionKey, visible: number, total: number): string {
  if (!isPolicyFilterActive(section)) return countLabel(total, "rule");
  return `${visible.toString()} of ${countLabel(total, "rule")} shown`;
}

function clearPolicyFilter(section: PolicySectionKey) {
  policyFilters[section].text = "";
  policyFilters[section].status = "all";
}

function filterPolicyRules<T extends { enabled: boolean; id: bigint }>(
  rules: readonly T[],
  kind: TrafficPolicyKind,
  section: PolicySectionKey,
  searchText: (rule: T) => string,
): T[] {
  const filter = policyFilters[section];
  const needle = filter.text.trim().toLowerCase();
  return rules.filter((rule) => {
    if (filter.status === "enabled" && !rule.enabled) return false;
    if (filter.status === "disabled" && rule.enabled) return false;
    if (!needle) return true;
    return searchText(rule).toLowerCase().includes(needle) ||
      policyWarningsForRule(kind, rule.id).some((warning) => warningLabel(warning).toLowerCase().includes(needle));
  });
}

function exactPolicyMatch(rule?: PublicPolicyMatchRule): string {
  if (!rule) return "Any request";
  return toJsonString(PublicPolicyMatchRuleSchema, rule, {
    alwaysEmitImplicit: true,
    prettySpaces: 0,
  });
}

function cacheSettingsDraftFromProto(settings?: PublicCacheSettings | null): CacheSettingsDraft {
  return {
    enabled: settings?.enabled ?? true,
    maxDiskMiB: bytesToMiB(settings?.maxDiskBytes ?? 1073741824n),
    maxMemoryMiB: bytesToMiB(settings?.maxMemoryBytes ?? 134217728n),
    hotObjectKiB: bytesToKiB(settings?.memoryHotObjectMaxBytes ?? 262144n),
    maxEntries: Number(settings?.maxEntries ?? 100000n),
    cleanupIntervalSeconds: Math.max(1, Math.round(Number(settings?.cleanupIntervalMillis ?? 60000n) / 1000)),
  };
}

function syncCacheSettingsForm(draft: CacheSettingsDraft) {
  cacheSettingsSyncing = true;
  Object.assign(cacheSettingsForm, draft);
  cacheSettingsDirty.value = false;
  cacheSettingsSyncing = false;
}

function resetCacheSettings() {
  syncCacheSettingsForm(cacheSettingsDraftFromProto(cacheSettings.value));
}

function positiveWholeNumberError(value: number, label: string, unit = ""): string {
  const suffix = unit ? ` ${unit}` : "";
  if (!Number.isFinite(value) || value < 1) return `${label} must be at least 1${suffix}.`;
  if (!Number.isSafeInteger(value)) return unit
    ? `${label} must be a whole number of ${unit}.`
    : `${label} must be a whole number.`;
  return "";
}

function hotObjectLimitError(): string {
  const basicError = positiveWholeNumberError(cacheSettingsForm.hotObjectKiB, "Hot-object limit", "KiB");
  if (basicError) return basicError;
  if (cacheSettingsForm.hotObjectKiB > cacheSettingsForm.maxMemoryMiB * 1024) {
    return "Hot-object limit cannot exceed the memory budget.";
  }
  return "";
}

function cleanupIntervalError(): string {
  const basicError = positiveWholeNumberError(cacheSettingsForm.cleanupIntervalSeconds, "Cleanup interval", "seconds");
  if (basicError) return basicError;
  if (cacheSettingsForm.cleanupIntervalSeconds > 3600) {
    return "Cleanup interval must be 3,600 seconds or less.";
  }
  return "";
}

function maxEntriesError(): string {
  const basicError = positiveWholeNumberError(cacheSettingsForm.maxEntries, "Max entries");
  if (basicError) return basicError;
  if (cacheSettingsForm.maxEntries > 10_000_000) return "Max entries must be 10,000,000 or less.";
  return "";
}

async function confirmDiscardCacheSettings(): Promise<boolean> {
  if (!cacheSettingsDirty.value) return true;
  const shouldDiscard = await confirm(
    "Discard unsaved cache settings?",
    "The cache storage values in this form have not been saved and will be lost.",
    "Discard changes",
  );
  if (shouldDiscard) resetCacheSettings();
  return shouldDiscard;
}

function protectCacheSettingsBeforeUnload(event: BeforeUnloadEvent) {
  if (!cacheSettingsDirty.value) return;
  event.preventDefault();
  event.returnValue = "";
}

function policyWarningsForRule(kind: TrafficPolicyKind, id: bigint): TrafficPolicyAttentionWarning[] {
  return policyAttention.value.filter((warning) => warning.policyKind === kind && (
    warning.ruleId === id || warning.ruleIds?.some((ruleId) => ruleId === id)
  ));
}

function visiblePolicyWarningsForRule(kind: TrafficPolicyKind, id: bigint): TrafficPolicyAttentionWarning[] {
  return policyWarningsForRule(kind, id).filter((warning) => (
    warning.code !== "disabled-rule"
  ));
}

function warningLabel(warning: TrafficPolicyAttentionWarning): string {
  switch (warning.code) {
    case "duplicate-priority": return "Priority tie";
    case "disabled-rule": return "Disabled";
    case "any-request-rule": return "Any request";
    case "captcha-provider-missing": return "Provider missing";
    case "captcha-provider-disabled": return "Provider disabled";
    case "captcha-provider-secret-missing": return "Provider secret missing";
    case "cache-settings-disabled": return "Cache disabled";
    case "retry-duplicate-risk": return "Duplicate risk";
    default: return warning.message;
  }
}

function wafRuleLinks(rule: PublicWafRule): WafRuleSetupLink[] {
  return wafRuleSetupLinks(rule, policyWarningsForRule("waf", rule.id), config.value?.geoIpSettings);
}

function captchaProviderUsageLabel(provider: PublicWafCaptchaProvider): string {
  const count = captchaRuleCountByProvider.value.get(provider.id.toString()) ?? 0;
  return count ? `Used by ${countLabel(count, "rule")}` : "Not used by a rule";
}

function warningSeverity(warning: TrafficPolicyAttentionWarning): string {
  switch (warning.code) {
    case "captcha-provider-missing":
    case "captcha-provider-disabled":
    case "captcha-provider-secret-missing":
      return "danger";
    case "duplicate-priority":
    case "any-request-rule":
    case "cache-settings-disabled":
    case "retry-duplicate-risk":
      return "warning";
    default:
      return "info";
  }
}

function rateLimitSearchText(rule: PublicRateLimitRule): string {
  return [
    rule.name,
    rule.priority.toString(),
    rule.enabled ? "enabled" : "disabled",
    rateLimitAlgorithmLabel(rule.algorithm),
    rateLimitRuleSummary(rule),
    rateLimitKeySummary(rule),
    publicPolicyMatchSummary(rule),
    rule.responseStatusCode.toString(),
  ].join(" ");
}

function wafSearchText(rule: PublicWafRule): string {
  return [
    rule.name,
    rule.priority.toString(),
    rule.enabled ? "enabled" : "disabled",
    wafActionLabel(rule.action),
    wafActivationLabel(rule.activationMode),
    wafRuleSummary(rule, wafCaptchaProviders.value),
    rateLimitKeySummary(rule),
    publicPolicyMatchSummary(rule),
    ...wafRuleLinks(rule).map((link) => link.issue),
  ].join(" ");
}

function cacheSearchText(rule: PublicCacheRule): string {
  return [
    rule.name,
    rule.priority.toString(),
    rule.enabled ? "enabled" : "disabled",
    cacheTtlModeLabel(rule.ttlMode),
    cacheScopeLabel(rule.scope),
    cacheRuleSummary(rule),
    cacheQueryModeLabel(rule.queryMode),
    cacheRuleMatchSummary(rule),
  ].join(" ");
}

function retryFailureModeLabel(mode: PublicRetryFailureMode): string {
  return mode === PublicRetryFailureMode.PRE_RESPONSE_FAILURES
    ? "Before response headers"
    : "Connection establishment";
}

function retryBodyModeLabel(rule: PublicRetryRule): string {
  if (rule.bodyMode !== PublicRetryBodyMode.BUFFERED) return "No body buffer";
  return `Replay ≤ ${bytesToKiB(rule.maxReplayBodyBytes).toLocaleString()} KiB`;
}

function retryResponseBodyModeLabel(rule: PublicRetryRule): string {
  if (rule.responseBodyMode !== PublicRetryResponseBodyMode.BUFFERED) return "Response streaming";
  const waitSeconds = Math.max(1, Math.round(Number(rule.maxBufferedResponseWaitMillis || 30000n) / 1000));
  return `Protect response ≤ ${bytesToKiB(rule.maxBufferedResponseBodyBytes).toLocaleString()} KiB / ${waitSeconds.toLocaleString()} s`;
}

function retryStatusSummary(rule: PublicRetryRule): string {
  return rule.retryStatusCodes.length
    ? `HTTP ${rule.retryStatusCodes.map(String).join(", ")}`
    : "No status retries";
}

function retryMethodSummary(rule: PublicRetryRule): string {
  return rule.methods.length === 1 && rule.methods[0] === "*"
    ? "All supported methods"
    : rule.methods.join(", ");
}

function retryScopeSummary(rule: PublicRetryRule): string {
  const routeScope = rule.routeIds.length ? `${rule.routeIds.length.toString()} routes` : "all routes";
  const targetScope = rule.targetIds.length ? `${rule.targetIds.length.toString()} agent targets` : "all agent targets";
  return `${routeScope} / ${targetScope}`;
}

function retryHasDuplicateRisk(rule: PublicRetryRule): boolean {
  return rule.failureMode === PublicRetryFailureMode.PRE_RESPONSE_FAILURES ||
    rule.retryStatusCodes.length > 0 ||
    rule.responseBodyMode === PublicRetryResponseBodyMode.BUFFERED ||
    rule.methods.some((method) => !["GET", "HEAD", "OPTIONS"].includes(method));
}

function retrySearchText(rule: PublicRetryRule): string {
  return [
    rule.name,
    rule.priority.toString(),
    rule.enabled ? "enabled" : "disabled",
    retryMethodSummary(rule),
    retryFailureModeLabel(rule.failureMode),
    retryStatusSummary(rule),
    retryBodyModeLabel(rule),
    retryResponseBodyModeLabel(rule),
    retryScopeSummary(rule),
    publicPolicyMatchSummary(rule),
    retryHasDuplicateRisk(rule) ? "duplicate risk" : "safe methods",
  ].join(" ");
}

function trafficShaperSearchText(rule: PublicTrafficShaperRule): string {
  return [
    rule.name,
    rule.priority.toString(),
    rule.enabled ? "enabled" : "disabled",
    trafficShaperScopeLabel(rule.budgetScope),
    trafficShaperProtocolScopeLabel(rule.protocolScope),
    trafficShaperRuleSummary(rule),
    trafficShaperBudgetSummary(rule),
    trafficShaperKeySummary(rule),
    publicPolicyMatchSummary(rule),
  ].join(" ");
}

function openAddRateLimitRuleModal() {
  editorHost.value?.openCreateRateLimitRule();
}

function editRateLimitRule(id: bigint) {
  editorHost.value?.openRateLimitRule(id);
}

function openAddWafRuleModal() {
  editorHost.value?.openCreateWafRule();
}

function editWafRule(id: bigint) {
  editorHost.value?.openWafRule(id);
}

function openAddWafCaptchaProviderModal() {
  editorHost.value?.openCreateWafCaptchaProvider();
}

function editWafCaptchaProvider(provider: PublicWafCaptchaProvider) {
  editorHost.value?.openWafCaptchaProvider(provider.id);
}

function openAddCacheRuleModal() {
  editorHost.value?.openCreateCacheRule();
}

function editCacheRule(id: bigint) {
  editorHost.value?.openCacheRule(id);
}

function openAddRetryRuleModal() {
  editorHost.value?.openCreateRetryRule();
}

function editRetryRule(id: bigint) {
  editorHost.value?.openRetryRule(id);
}

function openAddTrafficShaperRuleModal() {
  editorHost.value?.openCreateTrafficShaperRule();
}

function editTrafficShaperRule(id: bigint) {
  editorHost.value?.openTrafficShaperRule(id);
}

async function deleteRateLimitRule(id: bigint) {
  if (!await confirm("Delete Rate Limit Rule", "This rate-limit rule will be permanently removed.")) return;
  await run(async () => {
    await managementClient.deletePublicRateLimitRule({ id });
  });
}

async function deleteWafRule(id: bigint) {
  if (!await confirm("Delete WAF Rule", "This WAF rule will be permanently removed.")) return;
  await run(async () => {
    await managementClient.deletePublicWafRule({ id });
  });
}

async function deleteWafCaptchaProvider(id: bigint) {
  if (!await confirm("Delete Captcha Provider", "This captcha provider will be permanently removed. Captcha rules using it must be updated first.")) return;
  await run(async () => {
    await managementClient.deletePublicWafCaptchaProvider({ id });
  });
}

async function deleteCacheRule(id: bigint) {
  if (!await confirm("Delete Cache Rule", "This cache rule will be permanently removed. Existing cached objects for the rule may be purged separately.")) return;
  await run(async () => {
    await managementClient.deletePublicCacheRule({ id });
  });
}

async function deleteRetryRule(id: bigint) {
  if (!await confirm("Delete Request Retry Rule", "This request retry rule will be permanently removed.")) return;
  await run(async () => {
    await managementClient.deletePublicRetryRule({ id });
  });
}

async function purgeAllCache() {
  if (!await confirm(
    "Purge all cached objects?",
    "Every cached public-proxy object will be deleted. Requests will miss the cache until eligible responses are stored again. This cannot be undone.",
    "Purge all cached objects",
  )) return;
  await run(async () => {
    await managementClient.purgePublicCache({ all: true });
  }, "Cache purged");
}

async function saveCacheSettings() {
  if (cacheSettingsSaveDisabledReason.value) return;
  const ok = await run(async () => {
    await managementClient.updatePublicCacheSettings({
      enabled: cacheSettingsForm.enabled,
      maxDiskBytes: miBToBytes(cacheSettingsForm.maxDiskMiB),
      maxMemoryBytes: miBToBytes(cacheSettingsForm.maxMemoryMiB),
      memoryHotObjectMaxBytes: kiBToBytes(cacheSettingsForm.hotObjectKiB),
      maxEntries: BigInt(cacheSettingsForm.maxEntries),
      cleanupIntervalMillis: BigInt(cacheSettingsForm.cleanupIntervalSeconds * 1000),
    });
  }, "Cache settings saved");
  if (ok) resetCacheSettings();
}

async function deleteTrafficShaperRule(id: bigint) {
  if (!await confirm("Delete Traffic Shaper Rule", "This traffic-shaper rule will be permanently removed.")) return;
  await run(async () => {
    await managementClient.deletePublicTrafficShaperRule({ id });
  });
}
</script>

<template>
  <div v-if="dashboard" class="stack-lg">
    <PageHeader title="Traffic Policy">
      <template #actions>
        <a
          class="policy-doc-link"
          :href="policyDocLink.href"
          target="_blank"
          rel="noopener noreferrer"
        >{{ policyDocLink.label }}</a>
      </template>
      <template #tabs>
        <PageTabs :sections="policyTabSections" :selected-key="activePolicySection" label="Traffic policy sections" />
        <PageTabs
          v-if="activePolicySection === 'waf'"
          class="policy-subtabs"
          :sections="wafTabSections"
          :selected-key="activeWafSection"
          label="WAF sections"
        />
      </template>
    </PageHeader>

      <template v-if="activePolicySection === 'rate-limits'">
    <section class="surface-card hide-overflow">
      <div class="workbench-section-header divider-bottom frame-standard pad-x-xl pad-y-lg layout-row align-center spread-items space-lg">
        <div>
          <h2 class="copy-base weight-semibold">Rate Limits</h2>
        </div>
        <NButton type="primary" size="small" @click="openAddRateLimitRuleModal">
          <template #icon><PlusIcon class="icon-sm" /></template>
          Add Rate-Limit Rule
        </NButton>
      </div>
      <div v-if="rateLimitRules.length" class="policy-local-filter" aria-label="Filter rate-limit rules">
        <NInput
          v-model:value="policyFilters['rate-limits'].text"
          size="small"
          clearable
          placeholder="Filter rate-limit rules"
          :input-props="{ 'aria-label': 'Filter rate-limit rules by name, match, key, priority, or warning' }"
        >
          <template #prefix><SearchIcon class="icon-sm" /></template>
        </NInput>
        <AccessibleSelect
          v-model:value="policyFilters['rate-limits'].status"
          accessible-label="Filter rate-limit rules by state"
          size="small"
          :options="policyFilterStatusOptions"
        />
        <NButton
          v-if="isPolicyFilterActive('rate-limits')"
          quaternary
          size="small"
          @click="clearPolicyFilter('rate-limits')"
        >
          <template #icon><XIcon class="icon-sm" /></template>
          Clear filters
        </NButton>
        <p class="policy-filter-result" aria-live="polite">
          {{ policyFilterResultLabel('rate-limits', filteredRateLimitRules.length, rateLimitRules.length) }}
        </p>
      </div>
      <div v-if="filteredRateLimitRules.length" class="policy-data-table" role="table" aria-label="Rate-limit rules">
        <div role="rowgroup">
          <div class="policy-data-header policy-rule-grid" role="row">
            <span class="policy-grid-identity" role="columnheader">Rule</span>
            <span class="policy-grid-match" role="columnheader">Match &amp; key</span>
            <span class="policy-grid-action" role="columnheader">Budget &amp; algorithm</span>
            <span class="policy-grid-state" role="columnheader">Order &amp; state</span>
            <span class="policy-grid-actions" role="columnheader">Actions</span>
          </div>
        </div>
        <div class="policy-data-rows" role="rowgroup">
          <div
            v-for="rule in filteredRateLimitRules"
            :key="rule.id.toString()"
            class="policy-data-row policy-rule-grid"
            role="row"
          >
            <div class="policy-data-cell policy-grid-identity" data-label="Rule" role="cell">
              <span class="policy-data-label">Rule</span>
              <p class="policy-data-primary" dir="auto" :title="rule.name">{{ rule.name }}</p>
              <p class="policy-data-secondary mono-text">Rule #{{ rule.id.toString() }}</p>
              <details class="policy-exact-disclosure">
                <summary>Exact values</summary>
                <dl>
                  <div><dt>Name</dt><dd dir="auto">{{ rule.name }}</dd></div>
                  <div><dt>Match rule</dt><dd><code dir="ltr">{{ exactPolicyMatch(rule.matchRule) }}</code></dd></div>
                  <div><dt>Key</dt><dd dir="auto">{{ rateLimitKeySummary(rule) }}</dd></div>
                  <div><dt>Budget</dt><dd dir="auto">{{ rateLimitRuleSummary(rule) }}</dd></div>
                </dl>
              </details>
            </div>
            <div class="policy-data-cell policy-grid-match" data-label="Match & key" role="cell">
              <span class="policy-data-label">Match &amp; key</span>
              <p class="policy-data-value" dir="auto" :title="publicPolicyMatchSummary(rule)">{{ publicPolicyMatchSummary(rule) }}</p>
              <p class="policy-data-secondary mono-text" dir="auto" :title="rateLimitKeySummary(rule)">Key {{ rateLimitKeySummary(rule) }}</p>
            </div>
            <div class="policy-data-cell policy-grid-action" data-label="Budget & algorithm" role="cell">
              <span class="policy-data-label">Budget &amp; algorithm</span>
              <span class="policy-kind">{{ rateLimitAlgorithmLabel(rule.algorithm) }}</span>
              <p class="policy-data-secondary mono-text" :title="rateLimitRuleSummary(rule)">{{ rateLimitRuleSummary(rule) }}</p>
              <p class="policy-data-secondary">Response {{ rule.responseStatusCode.toString() }}</p>
            </div>
            <div class="policy-data-cell policy-grid-state" data-label="Order & state" role="cell">
              <span class="policy-data-label">Order &amp; state</span>
              <div class="policy-data-tags">
                <span class="policy-order mono-text">P{{ rule.priority.toString() }}</span>
                <span class="policy-state" :class="rule.enabled ? 'policy-state--on' : 'policy-state--off'"><span class="policy-state__dot" aria-hidden="true" />{{ rule.enabled ? 'Enabled' : 'Disabled' }}</span>
              </div>
              <div v-if="visiblePolicyWarningsForRule('rate-limit', rule.id).length" class="policy-data-tags">
                <NTag
                  v-for="warning in visiblePolicyWarningsForRule('rate-limit', rule.id)"
                  :key="warning.code"
                  size="small"
                  :bordered="false"
                  :type="naiveTagType(warningSeverity(warning))"
                >
                  {{ warningLabel(warning) }}
                </NTag>
              </div>
            </div>
            <div class="policy-data-cell policy-data-actions policy-grid-actions" data-label="Actions" role="cell">
              <span class="policy-data-label">Actions</span>
              <NButton secondary size="small" aria-label="Edit rate-limit rule" title="Edit rate-limit rule" @click="editRateLimitRule(rule.id)">
                <template #icon><PencilIcon class="icon-sm" /></template>
              </NButton>
              <NButton secondary size="small" aria-label="Delete rate-limit rule" title="Delete rate-limit rule" @click="deleteRateLimitRule(rule.id)">
                <template #icon><TrashIcon class="icon-sm" /></template>
              </NButton>
            </div>
          </div>
        </div>
      </div>
      <div class="divided-list">
        <EmptyState
          compact
          v-if="rateLimitRules.length && !filteredRateLimitRules.length && isPolicyFilterActive('rate-limits')"
          title="No matching rate-limit rules"
          description="Clear or adjust the filters to show more rules."
        />
        <EmptyState
          compact
          v-if="!rateLimitRules.length"
          title="No rate-limit rules configured"
          description="Limit request rates per client or route."
        />
      </div>
    </section>
      </template>

      <template v-if="activePolicySection === 'waf'">
    <section v-if="activeWafSection === 'rules'" class="surface-card hide-overflow" aria-labelledby="waf-rules-heading">
      <div class="workbench-section-header divider-bottom frame-standard pad-x-xl pad-y-lg layout-row align-center spread-items space-lg">
        <div class="policy-section-title">
          <h2 id="waf-rules-heading" class="copy-base weight-semibold">WAF rules</h2>
          <p class="policy-section-context">Evaluated in priority order before rate limits and routing.</p>
        </div>
        <NButton type="primary" size="small" @click="openAddWafRuleModal">
          <template #icon><PlusIcon class="icon-sm" /></template>
          Add WAF Rule
        </NButton>
      </div>
      <div v-if="wafRules.length" class="policy-local-filter" aria-label="Filter WAF rules">
        <NInput
          v-model:value="policyFilters.waf.text"
          size="small"
          clearable
          placeholder="Filter WAF rules"
          :input-props="{ 'aria-label': 'Filter WAF rules by name, match, key, priority, action, or warning' }"
        >
          <template #prefix><SearchIcon class="icon-sm" /></template>
        </NInput>
        <AccessibleSelect
          v-model:value="policyFilters.waf.status"
          accessible-label="Filter WAF rules by state"
          size="small"
          :options="policyFilterStatusOptions"
        />
        <NButton v-if="isPolicyFilterActive('waf')" quaternary size="small" @click="clearPolicyFilter('waf')">
          <template #icon><XIcon class="icon-sm" /></template>
          Clear filters
        </NButton>
        <p class="policy-filter-result" aria-live="polite">
          {{ policyFilterResultLabel('waf', filteredWafRules.length, wafRules.length) }}
        </p>
      </div>
      <div class="divided-list">
        <div v-if="filteredWafRules.length" class="policy-data-table" role="table" aria-label="WAF rules">
          <div role="rowgroup">
            <div class="policy-data-header policy-rule-grid" role="row">
              <span class="policy-grid-identity" role="columnheader">Rule</span>
              <span class="policy-grid-match" role="columnheader">Match</span>
              <span class="policy-grid-action" role="columnheader">Action</span>
              <span class="policy-grid-state" role="columnheader">Order &amp; state</span>
              <span class="policy-grid-actions" role="columnheader">Actions</span>
            </div>
          </div>
          <div class="policy-data-rows" role="rowgroup">
            <div
              v-for="rule in filteredWafRules"
              :key="`rule-${rule.id.toString()}`"
              class="policy-data-row policy-rule-grid"
              role="row"
            >
              <div class="policy-data-cell policy-grid-identity" data-label="Rule" role="cell">
                <span class="policy-data-label">Rule</span>
                <p class="policy-data-primary" dir="auto" :title="rule.name">{{ rule.name }}</p>
                <p class="policy-data-secondary mono-text">Rule #{{ rule.id.toString() }}</p>
                <details class="policy-exact-disclosure">
                  <summary>Exact values</summary>
                  <dl>
                    <div><dt>Name</dt><dd dir="auto">{{ rule.name }}</dd></div>
                    <div><dt>Match rule</dt><dd><code dir="ltr">{{ exactPolicyMatch(rule.matchRule) }}</code></dd></div>
                    <div><dt>Key</dt><dd dir="auto">{{ rateLimitKeySummary(rule) }}</dd></div>
                    <div><dt>Action</dt><dd dir="auto">{{ wafRuleSummary(rule, wafCaptchaProviders) }}</dd></div>
                  </dl>
                </details>
              </div>
              <div class="policy-data-cell policy-grid-match" data-label="Match" role="cell">
                <span class="policy-data-label">Match</span>
                <p class="policy-data-value" dir="auto" :title="publicPolicyMatchSummary(rule)">{{ publicPolicyMatchSummary(rule) }}</p>
                <p class="policy-data-secondary mono-text" dir="auto" :title="rateLimitKeySummary(rule)">Key {{ rateLimitKeySummary(rule) }}</p>
              </div>
              <div class="policy-data-cell policy-grid-action" data-label="Action" role="cell">
                <span class="policy-data-label">Action</span>
                <div class="policy-data-tags">
                  <span class="policy-kind">{{ wafActionLabel(rule.action) }}</span>
                  <span class="policy-kind policy-kind--muted">{{ wafActivationLabel(rule.activationMode) }}</span>
                </div>
                <p class="policy-data-secondary mono-text" dir="auto" :title="wafRuleSummary(rule, wafCaptchaProviders)">{{ wafRuleSummary(rule, wafCaptchaProviders) }}</p>
              </div>
              <div class="policy-data-cell policy-grid-state" data-label="Order &amp; state" role="cell">
                <span class="policy-data-label">Order &amp; state</span>
                <div class="policy-data-tags">
                  <span class="policy-order mono-text">P{{ rule.priority.toString() }}</span>
                  <span class="policy-state" :class="rule.enabled ? 'policy-state--on' : 'policy-state--off'"><span class="policy-state__dot" aria-hidden="true" />{{ rule.enabled ? 'Enabled' : 'Disabled' }}</span>
                </div>
                <div v-if="visiblePolicyWarningsForRule('waf', rule.id).length" class="policy-data-tags">
                  <NTag
                    v-for="warning in visiblePolicyWarningsForRule('waf', rule.id)"
                    :key="warning.code"
                    size="small"
                    :bordered="false"
                    :type="naiveTagType(warningSeverity(warning))"
                  >
                    {{ warningLabel(warning) }}
                  </NTag>
                </div>
                <div v-for="link in wafRuleLinks(rule)" :key="link.key" class="policy-data-tags">
                  <NTag v-if="link.issue" size="small" :bordered="false" :type="naiveTagType('warning')">
                    {{ link.issue }}
                  </NTag>
                  <router-link class="policy-inline-link" :to="link.path">{{ link.label }}</router-link>
                </div>
              </div>
              <div class="policy-data-cell policy-data-actions policy-grid-actions" data-label="Actions" role="cell">
                <span class="policy-data-label">Actions</span>
                <NButton secondary size="small" aria-label="Edit WAF rule" title="Edit WAF rule" @click="editWafRule(rule.id)">
                  <template #icon><PencilIcon class="icon-sm" /></template>
                </NButton>
                <NButton secondary size="small" aria-label="Delete WAF rule" title="Delete WAF rule" @click="deleteWafRule(rule.id)">
                  <template #icon><TrashIcon class="icon-sm" /></template>
                </NButton>
              </div>
            </div>
          </div>
        </div>
        <EmptyState
          compact
          v-if="wafRules.length && !filteredWafRules.length && isPolicyFilterActive('waf')"
          title="No matching WAF rules"
          description="Clear or adjust the filters to show more rules."
        />
        <EmptyState
          compact
          v-if="!wafRules.length"
          title="No WAF rules configured"
          description="Block, challenge, or queue matching requests."
        />
      </div>
    </section>

    <section v-else-if="activeWafSection === 'captcha-providers'" class="surface-card hide-overflow" aria-labelledby="waf-captcha-providers-heading">
      <div class="workbench-section-header divider-bottom frame-standard pad-x-xl pad-y-lg layout-row align-center spread-items space-lg">
        <div class="policy-section-title">
          <h2 id="waf-captcha-providers-heading" class="copy-base weight-semibold">Captcha providers</h2>
          <p class="policy-section-context">Credentials used by WAF captcha rules.</p>
        </div>
        <NButton type="primary" size="small" @click="openAddWafCaptchaProviderModal">
          <template #icon><PlusIcon class="icon-sm" /></template>
          Add Captcha Provider
        </NButton>
      </div>
      <div class="divided-list">
        <div v-if="wafCaptchaProviders.length" class="policy-data-table" role="table" aria-label="Captcha providers">
          <div role="rowgroup">
            <div class="policy-data-header policy-provider-grid" role="row">
              <span class="policy-grid-identity" role="columnheader">Provider</span>
              <span class="policy-grid-type" role="columnheader">Type</span>
              <span class="policy-grid-secret" role="columnheader">Credential</span>
              <span class="policy-grid-state" role="columnheader">State</span>
              <span class="policy-grid-actions" role="columnheader">Actions</span>
            </div>
          </div>
          <div class="policy-data-rows" role="rowgroup">
            <div
              v-for="provider in wafCaptchaProviders"
              :key="`provider-${provider.id.toString()}`"
              class="policy-data-row policy-provider-grid"
              role="row"
            >
              <div class="policy-data-cell policy-grid-identity" data-label="Provider" role="cell">
                <span class="policy-data-label">Provider</span>
                <p class="policy-data-primary" dir="auto" :title="provider.name">{{ provider.name }}</p>
                <p class="policy-data-secondary mono-text" dir="auto" :title="provider.siteKey">{{ provider.siteKey }}</p>
                <details class="policy-exact-disclosure">
                  <summary>Exact values</summary>
                  <dl>
                    <div><dt>Name</dt><dd dir="auto">{{ provider.name }}</dd></div>
                    <div><dt>Site key</dt><dd dir="auto">{{ provider.siteKey }}</dd></div>
                  </dl>
                </details>
              </div>
              <div class="policy-data-cell policy-grid-type" data-label="Type" role="cell">
                <span class="policy-data-label">Type</span>
                <span class="policy-kind">{{ wafProviderLabel(provider.providerType) }}</span>
                <router-link
                  v-if="captchaRuleCountByProvider.get(provider.id.toString())"
                  class="policy-inline-link"
                  :to="WAF_SECTION_PATHS.rules"
                >{{ captchaProviderUsageLabel(provider) }}</router-link>
                <p v-else class="policy-data-secondary">{{ captchaProviderUsageLabel(provider) }}</p>
              </div>
              <div class="policy-data-cell policy-grid-secret" data-label="Credential" role="cell">
                <span class="policy-data-label">Credential</span>
                <NTag size="small" :bordered="false" :type="naiveTagType(provider.secretKeySet ? 'success' : 'danger')">
                  {{ provider.secretKeySet ? 'Secret saved' : 'Secret missing' }}
                </NTag>
              </div>
              <div class="policy-data-cell policy-grid-state" data-label="State" role="cell">
                <span class="policy-data-label">State</span>
                <span class="policy-state" :class="provider.enabled ? 'policy-state--on' : 'policy-state--off'"><span class="policy-state__dot" aria-hidden="true" />{{ provider.enabled ? 'Enabled' : 'Disabled' }}</span>
              </div>
              <div class="policy-data-cell policy-data-actions policy-grid-actions" data-label="Actions" role="cell">
                <span class="policy-data-label">Actions</span>
                <NButton secondary size="small" aria-label="Edit captcha provider" title="Edit captcha provider" @click="editWafCaptchaProvider(provider)">
                  <template #icon><PencilIcon class="icon-sm" /></template>
                </NButton>
                <NButton secondary size="small" aria-label="Delete captcha provider" title="Delete captcha provider" @click="deleteWafCaptchaProvider(provider.id)">
                  <template #icon><TrashIcon class="icon-sm" /></template>
                </NButton>
              </div>
            </div>
          </div>
        </div>
        <EmptyState
          compact
          v-if="!wafCaptchaProviders.length"
          title="No captcha providers configured"
          description="Add Turnstile, hCaptcha, or reCAPTCHA v2 credentials before creating a captcha rule."
        />
      </div>
    </section>

    <PublicGeoIpSettings v-else-if="activeWafSection === 'geoip'" :config="config" />
    <PublicTrustedProxySettings v-else :config="config" />
      </template>

      <template v-if="activePolicySection === 'access'">
        <div class="stack-lg">
          <PublicAccessControlSettings :config="config" />
        </div>
      </template>

      <template v-if="activePolicySection === 'cache'">
    <div class="stack-lg">
    <section class="surface-card hide-overflow">
      <div class="workbench-section-header divider-bottom frame-standard pad-x-xl pad-y-lg layout-row align-center spread-items space-lg">
        <div>
          <h2 class="copy-base weight-semibold">Cache rules</h2>
        </div>
        <NButton type="primary" size="small" @click="openAddCacheRuleModal">
          <template #icon><PlusIcon class="icon-sm" /></template>
          Add Cache Rule
        </NButton>
      </div>
      <div v-if="cacheRules.length" class="policy-local-filter" aria-label="Filter cache rules">
        <NInput
          v-model:value="policyFilters.cache.text"
          size="small"
          clearable
          placeholder="Filter cache rules"
          :input-props="{ 'aria-label': 'Filter cache rules by name, match, query key, priority, or warning' }"
        >
          <template #prefix><SearchIcon class="icon-sm" /></template>
        </NInput>
        <AccessibleSelect
          v-model:value="policyFilters.cache.status"
          accessible-label="Filter cache rules by state"
          size="small"
          :options="policyFilterStatusOptions"
        />
        <NButton v-if="isPolicyFilterActive('cache')" quaternary size="small" @click="clearPolicyFilter('cache')">
          <template #icon><XIcon class="icon-sm" /></template>
          Clear filters
        </NButton>
        <p class="policy-filter-result" aria-live="polite">
          {{ policyFilterResultLabel('cache', filteredCacheRules.length, cacheRules.length) }}
        </p>
      </div>
      <div v-if="filteredCacheRules.length" class="policy-data-table" role="table" aria-label="Cache rules">
        <div role="rowgroup">
          <div class="policy-data-header policy-rule-grid" role="row">
            <span class="policy-grid-identity" role="columnheader">Rule</span>
            <span class="policy-grid-match" role="columnheader">Match &amp; key</span>
            <span class="policy-grid-action" role="columnheader">TTL &amp; storage</span>
            <span class="policy-grid-state" role="columnheader">Order &amp; state</span>
            <span class="policy-grid-actions" role="columnheader">Actions</span>
          </div>
        </div>
        <div class="policy-data-rows" role="rowgroup">
          <div
            v-for="rule in filteredCacheRules"
            :key="rule.id.toString()"
            class="policy-data-row policy-rule-grid"
            role="row"
          >
            <div class="policy-data-cell policy-grid-identity" data-label="Rule" role="cell">
              <span class="policy-data-label">Rule</span>
              <p class="policy-data-primary" dir="auto" :title="rule.name">{{ rule.name }}</p>
              <p class="policy-data-secondary mono-text">Rule #{{ rule.id.toString() }}</p>
              <details class="policy-exact-disclosure">
                <summary>Exact values</summary>
                <dl>
                  <div><dt>Name</dt><dd dir="auto">{{ rule.name }}</dd></div>
                  <div><dt>Match rule</dt><dd><code dir="ltr">{{ exactPolicyMatch(rule.matchRule) }}</code></dd></div>
                  <div><dt>Key</dt><dd dir="auto">{{ cacheQueryModeLabel(rule.queryMode) }}</dd></div>
                  <div><dt>TTL &amp; storage</dt><dd dir="auto">{{ cacheRuleSummary(rule) }}</dd></div>
                </dl>
              </details>
            </div>
            <div class="policy-data-cell policy-grid-match" data-label="Match & key" role="cell">
              <span class="policy-data-label">Match &amp; key</span>
              <p class="policy-data-value" dir="auto" :title="cacheRuleMatchSummary(rule)">{{ cacheRuleMatchSummary(rule) }}</p>
              <p class="policy-data-secondary mono-text" dir="auto" :title="cacheQueryModeLabel(rule.queryMode)">{{ cacheQueryModeLabel(rule.queryMode) }}</p>
            </div>
            <div class="policy-data-cell policy-grid-action" data-label="TTL & storage" role="cell">
              <span class="policy-data-label">TTL &amp; storage</span>
              <div class="policy-data-tags">
                <span class="policy-kind">{{ cacheTtlModeLabel(rule.ttlMode) }}</span>
                <span class="policy-kind policy-kind--muted">{{ cacheScopeLabel(rule.scope) }}</span>
              </div>
              <p class="policy-data-secondary mono-text" dir="auto" :title="cacheRuleSummary(rule)">{{ cacheRuleSummary(rule) }}</p>
            </div>
            <div class="policy-data-cell policy-grid-state" data-label="Order & state" role="cell">
              <span class="policy-data-label">Order &amp; state</span>
              <div class="policy-data-tags">
                <span class="policy-order mono-text">P{{ rule.priority.toString() }}</span>
                <span class="policy-state" :class="rule.enabled ? 'policy-state--on' : 'policy-state--off'"><span class="policy-state__dot" aria-hidden="true" />{{ rule.enabled ? 'Enabled' : 'Disabled' }}</span>
              </div>
              <div v-if="visiblePolicyWarningsForRule('cache', rule.id).length" class="policy-data-tags">
                <NTag
                  v-for="warning in visiblePolicyWarningsForRule('cache', rule.id)"
                  :key="warning.code"
                  size="small"
                  :bordered="false"
                  :type="naiveTagType(warningSeverity(warning))"
                >
                  {{ warningLabel(warning) }}
                </NTag>
              </div>
            </div>
            <div class="policy-data-cell policy-data-actions policy-grid-actions" data-label="Actions" role="cell">
              <span class="policy-data-label">Actions</span>
              <NButton secondary size="small" aria-label="Edit cache rule" title="Edit cache rule" @click="editCacheRule(rule.id)">
                <template #icon><PencilIcon class="icon-sm" /></template>
              </NButton>
              <NButton secondary size="small" aria-label="Delete cache rule" title="Delete cache rule" @click="deleteCacheRule(rule.id)">
                <template #icon><TrashIcon class="icon-sm" /></template>
              </NButton>
            </div>
          </div>
        </div>
      </div>
      <div class="divided-list">
        <EmptyState
          compact
          v-if="cacheRules.length && !filteredCacheRules.length && isPolicyFilterActive('cache')"
          title="No matching cache rules"
          description="Clear or adjust the filters to show more rules."
        />
        <EmptyState
          compact
          v-if="!cacheRules.length"
          title="No cache rules configured"
          description="Store eligible public responses on the proxy."
        />
      </div>
    </section>
    <section class="surface-card" aria-labelledby="cache-storage-heading">
      <div class="surface-card__header policy-cache-header">
        <div>
          <div class="layout-row wrap-items align-center space-sm">
            <h2 id="cache-storage-heading" class="copy-base weight-semibold">Cache storage &amp; operations</h2>
            <NTag v-if="cacheSettingsDirty" size="small" :bordered="false" type="warning">Unsaved changes</NTag>
            <NTag v-else size="small" :bordered="false" :type="cacheSettingsForm.enabled ? 'success' : 'default'">
              {{ cacheSettingsForm.enabled ? 'Storage enabled' : 'Storage disabled' }}
            </NTag>
          </div>
        </div>
      </div>
      <form class="policy-cache-settings" @submit.prevent="saveCacheSettings">
        <div class="policy-cache-settings__enable">
          <div>
            <h3 class="copy-sm weight-semibold">Storage limits</h3>
            <p class="margin-top-xs copy-xs muted-text">Bodies use the public cache directory; metadata stays in SQLite.</p>
          </div>
          <NCheckbox v-model:checked="cacheSettingsForm.enabled">Cache storage enabled</NCheckbox>
        </div>
        <CacheStorageUsage :settings="cacheSettings" :stats="config?.cacheStorageStats" />
        <div class="policy-cache-fields">
          <label class="policy-cache-field">
            <span>Disk MiB</span>
            <NInputNumber
              v-model:value="cacheSettingsForm.maxDiskMiB"
              :show-button="false"
              size="small"
              :min="1"
              :step="1"
              :precision="0"
              :status="cacheSettingsErrors.maxDiskMiB ? 'error' : undefined"
            />
            <small v-if="cacheSettingsErrors.maxDiskMiB" role="alert">{{ cacheSettingsErrors.maxDiskMiB }}</small>
          </label>
          <label class="policy-cache-field">
            <span>Memory MiB</span>
            <NInputNumber
              v-model:value="cacheSettingsForm.maxMemoryMiB"
              :show-button="false"
              size="small"
              :min="1"
              :step="1"
              :precision="0"
              :status="cacheSettingsErrors.maxMemoryMiB ? 'error' : undefined"
            />
            <small v-if="cacheSettingsErrors.maxMemoryMiB" role="alert">{{ cacheSettingsErrors.maxMemoryMiB }}</small>
          </label>
          <label class="policy-cache-field">
            <span>Hot object KiB</span>
            <NInputNumber
              v-model:value="cacheSettingsForm.hotObjectKiB"
              :show-button="false"
              size="small"
              :min="1"
              :step="1"
              :precision="0"
              :status="cacheSettingsErrors.hotObjectKiB ? 'error' : undefined"
            />
            <small v-if="cacheSettingsErrors.hotObjectKiB" role="alert">{{ cacheSettingsErrors.hotObjectKiB }}</small>
          </label>
          <label class="policy-cache-field">
            <span>Max entries</span>
            <NInputNumber
              v-model:value="cacheSettingsForm.maxEntries"
              :show-button="false"
              size="small"
              :min="1"
              :max="10000000"
              :step="1"
              :precision="0"
              :status="cacheSettingsErrors.maxEntries ? 'error' : undefined"
            />
            <small v-if="cacheSettingsErrors.maxEntries" role="alert">{{ cacheSettingsErrors.maxEntries }}</small>
          </label>
          <label class="policy-cache-field">
            <span>Cleanup seconds</span>
            <NInputNumber
              v-model:value="cacheSettingsForm.cleanupIntervalSeconds"
              :show-button="false"
              size="small"
              :min="1"
              :max="3600"
              :step="1"
              :precision="0"
              :status="cacheSettingsErrors.cleanupIntervalSeconds ? 'error' : undefined"
            />
            <small v-if="cacheSettingsErrors.cleanupIntervalSeconds" role="alert">{{ cacheSettingsErrors.cleanupIntervalSeconds }}</small>
          </label>
        </div>
        <div class="policy-cache-settings__footer">
          <p class="copy-xs muted-text" role="status">
            {{ cacheSettingsDirty ? 'Automatic refresh is paused for this draft until you save or discard it.' : 'Settings match the latest server response.' }}
          </p>
          <div class="layout-row wrap-items space-sm">
            <NButton v-if="cacheSettingsDirty" secondary size="small" attr-type="button" :disabled="isBusy" @click="resetCacheSettings">
              Discard changes
            </NButton>
            <NButton
              type="primary"
              size="small"
              attr-type="submit"
              :disabled="Boolean(cacheSettingsSaveDisabledReason)"
              :title="cacheSettingsSaveDisabledReason"
            >
              Save cache settings
            </NButton>
          </div>
        </div>
      </form>
      <div class="policy-cache-danger">
        <div>
          <h3>Purge cached objects</h3>
          <p>Delete every cached public-proxy object. Eligible requests will miss until their responses are stored again.</p>
        </div>
        <NButton type="error" size="small" :disabled="isBusy" @click="purgeAllCache">
          <template #icon><TrashIcon class="icon-sm" /></template>
          Purge all cached objects
        </NButton>
      </div>
    </section>
    </div>
      </template>

      <template v-if="activePolicySection === 'retries'">
        <div class="stack-lg">
          <section class="surface-card hide-overflow">
            <div class="workbench-section-header divider-bottom frame-standard pad-x-xl pad-y-lg layout-row align-center spread-items space-lg">
              <div>
                <h2 class="copy-base weight-semibold">Request retry rules</h2>
              </div>
              <NButton type="primary" size="small" @click="openAddRetryRuleModal">
                <template #icon><PlusIcon class="icon-sm" /></template>
                Add Retry Rule
              </NButton>
            </div>
            <div v-if="retryRules.length" class="policy-local-filter" aria-label="Filter request retry rules">
              <NInput
                v-model:value="policyFilters.retries.text"
                size="small"
                clearable
                placeholder="Filter retry rules"
                :input-props="{ 'aria-label': 'Filter retry rules by name, methods, match, scope, or failure mode' }"
              >
                <template #prefix><SearchIcon class="icon-sm" /></template>
              </NInput>
              <AccessibleSelect
                v-model:value="policyFilters.retries.status"
                accessible-label="Filter retry rules by state"
                size="small"
                :options="policyFilterStatusOptions"
              />
              <NButton v-if="isPolicyFilterActive('retries')" quaternary size="small" @click="clearPolicyFilter('retries')">
                <template #icon><XIcon class="icon-sm" /></template>
                Clear filters
              </NButton>
              <p class="policy-filter-result" aria-live="polite">
                {{ policyFilterResultLabel('retries', filteredRetryRules.length, retryRules.length) }}
              </p>
            </div>

            <div v-if="filteredRetryRules.length" class="policy-data-table" role="table" aria-label="Request retry rules">
              <div role="rowgroup">
                <div class="policy-data-header policy-rule-grid" role="row">
                  <span class="policy-grid-identity" role="columnheader">Rule</span>
                  <span class="policy-grid-match" role="columnheader">Match &amp; scope</span>
                  <span class="policy-grid-action" role="columnheader">Attempt policy</span>
                  <span class="policy-grid-state" role="columnheader">Order &amp; state</span>
                  <span class="policy-grid-actions" role="columnheader">Actions</span>
                </div>
              </div>
              <div class="policy-data-rows" role="rowgroup">
                <div
                  v-for="rule in filteredRetryRules"
                  :key="rule.id.toString()"
                  class="policy-data-row policy-rule-grid"
                  role="row"
                >
                  <div class="policy-data-cell policy-grid-identity" data-label="Rule" role="cell">
                    <span class="policy-data-label">Rule</span>
                    <p class="policy-data-primary" dir="auto" :title="rule.name">{{ rule.name }}</p>
                    <p class="policy-data-secondary mono-text">Rule #{{ rule.id.toString() }}</p>
                    <details class="policy-exact-disclosure">
                      <summary>Exact values</summary>
                      <dl>
                        <div><dt>Name</dt><dd dir="auto">{{ rule.name }}</dd></div>
                        <div><dt>Methods</dt><dd><code dir="ltr">{{ rule.methods.join(', ') }}</code></dd></div>
                        <div><dt>Match rule</dt><dd><code dir="ltr">{{ exactPolicyMatch(rule.matchRule) }}</code></dd></div>
                        <div><dt>Scope</dt><dd>{{ retryScopeSummary(rule) }}</dd></div>
                        <div><dt>Failure mode</dt><dd>{{ retryFailureModeLabel(rule.failureMode) }}</dd></div>
                        <div><dt>Retry statuses</dt><dd>{{ retryStatusSummary(rule) }}</dd></div>
                        <div><dt>Body replay</dt><dd>{{ retryBodyModeLabel(rule) }}</dd></div>
                        <div><dt>Response completion</dt><dd>{{ retryResponseBodyModeLabel(rule) }}</dd></div>
                      </dl>
                    </details>
                  </div>
                  <div class="policy-data-cell policy-grid-match" data-label="Match & scope" role="cell">
                    <span class="policy-data-label">Match &amp; scope</span>
                    <p class="policy-data-value" dir="auto" :title="publicPolicyMatchSummary(rule)">{{ publicPolicyMatchSummary(rule) }}</p>
                    <p class="policy-data-secondary mono-text" :title="retryScopeSummary(rule)">{{ retryScopeSummary(rule) }}</p>
                  </div>
                  <div class="policy-data-cell policy-grid-action" data-label="Attempt policy" role="cell">
                    <span class="policy-data-label">Attempt policy</span>
                    <div class="policy-data-tags">
                      <span class="policy-kind">{{ rule.maxRetries.toString() }} {{ rule.maxRetries === 1n ? 'retry' : 'retries' }}</span>
                      <span class="policy-kind policy-kind--muted">{{ retryFailureModeLabel(rule.failureMode) }}</span>
                    </div>
                    <p class="policy-data-secondary mono-text" :title="retryMethodSummary(rule)">{{ retryMethodSummary(rule) }}</p>
                    <p class="policy-data-secondary">{{ retryStatusSummary(rule) }}</p>
                    <p class="policy-data-secondary">{{ retryBodyModeLabel(rule) }}</p>
                    <p class="policy-data-secondary">{{ retryResponseBodyModeLabel(rule) }}</p>
                  </div>
                  <div class="policy-data-cell policy-grid-state" data-label="Order & state" role="cell">
                    <span class="policy-data-label">Order &amp; state</span>
                    <div class="policy-data-tags">
                      <span class="policy-order mono-text">P{{ rule.priority.toString() }}</span>
                      <span class="policy-state" :class="rule.enabled ? 'policy-state--on' : 'policy-state--off'"><span class="policy-state__dot" aria-hidden="true" />{{ rule.enabled ? 'Enabled' : 'Disabled' }}</span>
                    </div>
                    <div v-if="visiblePolicyWarningsForRule('retry', rule.id).length" class="policy-data-tags">
                      <NTag
                        v-for="warning in visiblePolicyWarningsForRule('retry', rule.id)"
                        :key="warning.code"
                        size="small"
                        :bordered="false"
                        :type="naiveTagType(warningSeverity(warning))"
                      >
                        {{ warningLabel(warning) }}
                      </NTag>
                    </div>
                  </div>
                  <div class="policy-data-cell policy-data-actions policy-grid-actions" data-label="Actions" role="cell">
                    <span class="policy-data-label">Actions</span>
                    <NButton secondary size="small" aria-label="Edit retry rule" title="Edit retry rule" @click="editRetryRule(rule.id)">
                      <template #icon><PencilIcon class="icon-sm" /></template>
                    </NButton>
                    <NButton secondary size="small" aria-label="Delete retry rule" title="Delete retry rule" @click="deleteRetryRule(rule.id)">
                      <template #icon><TrashIcon class="icon-sm" /></template>
                    </NButton>
                  </div>
                </div>
              </div>
            </div>
            <div class="divided-list">
              <EmptyState
                compact
                v-if="retryRules.length && !filteredRetryRules.length && isPolicyFilterActive('retries')"
                title="No matching retry rules"
                description="Clear or adjust the filters to show more rules."
              />
              <EmptyState
                compact
                v-if="!retryRules.length"
                title="No request retries configured"
                description="Retry eligible failures through another agent in the same target."
              />
            </div>
          </section>
        </div>
      </template>

      <template v-if="activePolicySection === 'traffic-shaper'">
    <section class="surface-card hide-overflow">
      <div class="workbench-section-header divider-bottom frame-standard pad-x-xl pad-y-lg layout-row align-center spread-items space-lg">
        <div>
          <h2 class="copy-base weight-semibold">Traffic Shaper</h2>
        </div>
        <NButton type="primary" size="small" @click="openAddTrafficShaperRuleModal">
          <template #icon><PlusIcon class="icon-sm" /></template>
          Add Traffic Shaper
        </NButton>
      </div>
      <div v-if="trafficShaperRules.length" class="policy-local-filter" aria-label="Filter traffic-shaper rules">
        <NInput
          v-model:value="policyFilters['traffic-shaper'].text"
          size="small"
          clearable
          placeholder="Filter traffic-shaper rules"
          :input-props="{ 'aria-label': 'Filter traffic-shaper rules by name, match, key, priority, budget, protocol scope, or warning' }"
        >
          <template #prefix><SearchIcon class="icon-sm" /></template>
        </NInput>
        <AccessibleSelect
          v-model:value="policyFilters['traffic-shaper'].status"
          accessible-label="Filter traffic-shaper rules by state"
          size="small"
          :options="policyFilterStatusOptions"
        />
        <NButton
          v-if="isPolicyFilterActive('traffic-shaper')"
          quaternary
          size="small"
          @click="clearPolicyFilter('traffic-shaper')"
        >
          <template #icon><XIcon class="icon-sm" /></template>
          Clear filters
        </NButton>
        <p class="policy-filter-result" aria-live="polite">
          {{ policyFilterResultLabel('traffic-shaper', filteredTrafficShaperRules.length, trafficShaperRules.length) }}
        </p>
      </div>
      <div v-if="filteredTrafficShaperRules.length" class="policy-data-table" role="table" aria-label="Traffic-shaper rules">
        <div role="rowgroup">
          <div class="policy-data-header policy-rule-grid" role="row">
            <span class="policy-grid-identity" role="columnheader">Rule</span>
            <span class="policy-grid-match" role="columnheader">Match &amp; key</span>
            <span class="policy-grid-action" role="columnheader">Budget &amp; scope</span>
            <span class="policy-grid-state" role="columnheader">Order &amp; state</span>
            <span class="policy-grid-actions" role="columnheader">Actions</span>
          </div>
        </div>
        <div class="policy-data-rows" role="rowgroup">
          <div
            v-for="rule in filteredTrafficShaperRules"
            :key="rule.id.toString()"
            class="policy-data-row policy-rule-grid"
            role="row"
          >
            <div class="policy-data-cell policy-grid-identity" data-label="Rule" role="cell">
              <span class="policy-data-label">Rule</span>
              <p class="policy-data-primary" dir="auto" :title="rule.name">{{ rule.name }}</p>
              <p class="policy-data-secondary mono-text">Rule #{{ rule.id.toString() }}</p>
              <details class="policy-exact-disclosure">
                <summary>Exact values</summary>
                <dl>
                  <div><dt>Name</dt><dd dir="auto">{{ rule.name }}</dd></div>
                  <div><dt>Match rule</dt><dd><code dir="ltr">{{ exactPolicyMatch(rule.matchRule) }}</code></dd></div>
                  <div><dt>Key</dt><dd dir="auto">{{ trafficShaperKeySummary(rule) }}</dd></div>
                  <div><dt>Applies to</dt><dd dir="auto">{{ trafficShaperProtocolScopeLabel(rule.protocolScope) }}</dd></div>
                  <div><dt>Budget</dt><dd dir="auto">{{ trafficShaperRuleSummary(rule) }} / {{ trafficShaperBudgetSummary(rule) }}</dd></div>
                </dl>
              </details>
            </div>
            <div class="policy-data-cell policy-grid-match" data-label="Match & key" role="cell">
              <span class="policy-data-label">Match &amp; key</span>
              <p class="policy-data-value" dir="auto" :title="publicPolicyMatchSummary(rule)">{{ publicPolicyMatchSummary(rule) }}</p>
              <p class="policy-data-secondary mono-text" dir="auto" :title="trafficShaperKeySummary(rule)">Key {{ trafficShaperKeySummary(rule) }}</p>
            </div>
            <div class="policy-data-cell policy-grid-action" data-label="Budget & scope" role="cell">
              <span class="policy-data-label">Budget &amp; scope</span>
              <div class="policy-data-tags">
                <NTag size="small" :bordered="false" type="info">{{ trafficShaperScopeLabel(rule.budgetScope) }}</NTag>
                <NTag size="small" :bordered="false">{{ trafficShaperProtocolScopeLabel(rule.protocolScope) }}</NTag>
              </div>
              <p class="policy-data-secondary mono-text" :title="trafficShaperRuleSummary(rule)">{{ trafficShaperRuleSummary(rule) }}</p>
              <p class="policy-data-secondary" :title="trafficShaperBudgetSummary(rule)">{{ trafficShaperBudgetSummary(rule) }}</p>
            </div>
            <div class="policy-data-cell policy-grid-state" data-label="Order & state" role="cell">
              <span class="policy-data-label">Order &amp; state</span>
              <div class="policy-data-tags">
                <span class="policy-order mono-text">P{{ rule.priority.toString() }}</span>
                <span class="policy-state" :class="rule.enabled ? 'policy-state--on' : 'policy-state--off'"><span class="policy-state__dot" aria-hidden="true" />{{ rule.enabled ? 'Enabled' : 'Disabled' }}</span>
              </div>
              <div v-if="visiblePolicyWarningsForRule('traffic-shaper', rule.id).length" class="policy-data-tags">
                <NTag
                  v-for="warning in visiblePolicyWarningsForRule('traffic-shaper', rule.id)"
                  :key="warning.code"
                  size="small"
                  :bordered="false"
                  :type="naiveTagType(warningSeverity(warning))"
                >
                  {{ warningLabel(warning) }}
                </NTag>
              </div>
            </div>
            <div class="policy-data-cell policy-data-actions policy-grid-actions" data-label="Actions" role="cell">
              <span class="policy-data-label">Actions</span>
              <NButton secondary size="small" aria-label="Edit traffic-shaper rule" title="Edit traffic-shaper rule" @click="editTrafficShaperRule(rule.id)">
                <template #icon><PencilIcon class="icon-sm" /></template>
              </NButton>
              <NButton secondary size="small" aria-label="Delete traffic-shaper rule" title="Delete traffic-shaper rule" @click="deleteTrafficShaperRule(rule.id)">
                <template #icon><TrashIcon class="icon-sm" /></template>
              </NButton>
            </div>
          </div>
        </div>
      </div>
      <div class="divided-list">
        <EmptyState
          compact
          v-if="trafficShaperRules.length && !filteredTrafficShaperRules.length && isPolicyFilterActive('traffic-shaper')"
          title="No matching traffic-shaper rules"
          description="Clear or adjust the filters to show more rules."
        />
        <EmptyState
          compact
          v-if="!trafficShaperRules.length"
          title="No traffic-shaper rules configured"
          description="Limit bandwidth per request or client."
        />
      </div>
    </section>
      </template>

    <PublicProxyEditorHost ref="editorHost" :config="config" />
  </div>
</template>

<style scoped>
.policy-doc-link {
  color: var(--app-accent);
  font-size: 0.8125rem;
  text-decoration: underline;
  text-underline-offset: 0.18em;
}

.policy-local-filter {
  display: grid;
  gap: 0.625rem;
  border-bottom: 1px solid var(--app-border-subtle);
  padding: 0.5rem 1rem;
  background: color-mix(in srgb, var(--app-panel-muted) 55%, var(--app-panel));
}

.policy-filter-result {
  align-self: center;
  margin: 0;
  color: var(--app-text-muted);
  font-size: 0.75rem;
  line-height: 1.4;
  white-space: nowrap;
}

.policy-subtabs {
  margin-top: 0.5rem;
}

.policy-section-title {
  min-width: 0;
  padding-block: 0.25rem;
}

.policy-section-title h2 {
  margin: 0;
  line-height: 1.4;
}

.policy-section-context {
  max-width: 70ch;
  margin: 0.125rem 0 0;
  color: var(--app-text-muted);
  font-size: 0.75rem;
  line-height: 1.5;
}

.policy-inline-link {
  color: var(--app-accent);
  font-size: 0.75rem;
  line-height: 1.4;
  text-decoration: underline;
  text-underline-offset: 0.18em;
}

.policy-data-table {
  min-width: 0;
  container-type: inline-size;
}

.policy-data-header {
  display: none;
}

.policy-data-rows {
  display: grid;
}

.policy-data-row {
  display: grid;
  min-width: 0;
  align-items: start;
  gap: 0.75rem 1rem;
  padding: 0.75rem 1rem;
}

.policy-data-row + .policy-data-row {
  border-top: 1px solid var(--app-border-subtle);
}

.policy-provider-grid {
  grid-template-areas:
    "identity identity actions"
    "type secret state";
  grid-template-columns: repeat(3, minmax(0, 1fr));
}

.policy-rule-grid {
  grid-template-areas:
    "identity actions"
    "match match"
    "action state";
  grid-template-columns: repeat(2, minmax(0, 1fr));
}

.policy-grid-identity {
  grid-area: identity;
}

.policy-grid-type {
  grid-area: type;
}

.policy-grid-secret {
  grid-area: secret;
}

.policy-grid-match {
  grid-area: match;
}

.policy-grid-action {
  grid-area: action;
}

.policy-grid-state {
  grid-area: state;
}

.policy-grid-actions {
  grid-area: actions;
}

.policy-data-cell {
  display: grid;
  min-width: 0;
  align-content: start;
  justify-items: start;
  gap: 0.25rem;
}

.policy-data-label {
  color: var(--app-text-muted);
  font-size: 0.75rem;
  font-weight: 600;
  line-height: 1.35;
}

.policy-data-primary,
.policy-data-secondary,
.policy-data-value {
  max-width: 100%;
  margin: 0;
  unicode-bidi: isolate;
}

.policy-data-primary {
  overflow: hidden;
  color: var(--app-text);
  font-size: 0.875rem;
  font-weight: 600;
  line-height: 1.4;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.policy-data-value {
  display: -webkit-box;
  max-height: 2.8em;
  overflow: hidden;
  overflow-wrap: anywhere;
  color: var(--app-text);
  font-size: 0.8125rem;
  line-height: 1.4;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
}

.policy-data-secondary {
  overflow: hidden;
  color: var(--app-text-muted);
  font-size: 0.75rem;
  line-height: 1.4;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.policy-data-tags,
.policy-data-actions {
  display: flex;
  min-width: 0;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.5rem;
}

.policy-order {
  color: var(--app-text-muted);
  font-size: 0.75rem;
  font-variant-numeric: tabular-nums;
}

.policy-kind {
  display: block;
  color: var(--app-text);
  font-size: 0.8125rem;
  font-weight: 500;
}

.policy-kind--muted {
  color: var(--app-text-muted);
  font-weight: 400;
}

.policy-state {
  display: inline-flex;
  align-items: center;
  gap: 0.375rem;
  font-size: 0.75rem;
  font-weight: 500;
}

.policy-state__dot {
  width: 0.375rem;
  height: 0.375rem;
  border-radius: 50%;
  background: currentColor;
}

.policy-state--on {
  color: var(--app-success);
}

.policy-state--off {
  color: var(--app-text-muted);
}

.policy-data-actions {
  justify-content: flex-end;
  justify-self: end;
}

.policy-data-actions .policy-data-label {
  flex-basis: 100%;
  text-align: right;
}

.policy-data-cell > :deep(.n-tag) {
  max-width: 100%;
}

.policy-exact-disclosure {
  max-width: 100%;
  margin-top: 0.125rem;
  color: var(--app-text-muted);
  font-size: 0.7rem;
}

.policy-exact-disclosure > summary {
  width: max-content;
  max-width: 100%;
  cursor: pointer;
  font-weight: 600;
  line-height: 1.4;
}

.policy-exact-disclosure dl {
  display: grid;
  gap: 0.375rem;
  width: min(30rem, 100%);
  margin: 0.5rem 0 0;
  padding: 0.5rem;
  border: 1px solid var(--app-border-subtle);
  background: var(--app-panel-muted);
}

.policy-exact-disclosure dl > div {
  display: grid;
  gap: 0.125rem;
  min-width: 0;
}

.policy-exact-disclosure dt {
  font-weight: 600;
}

.policy-exact-disclosure dd {
  min-width: 0;
  margin: 0;
  overflow-wrap: anywhere;
  color: var(--app-text);
  line-height: 1.45;
  unicode-bidi: isolate;
}

.policy-exact-disclosure code {
  white-space: pre-wrap;
  word-break: break-word;
}

.policy-cache-header {
  align-items: flex-start;
  padding: 0.625rem 1rem;
}

.policy-cache-settings {
  display: grid;
  gap: 1rem;
  padding: 0.75rem 1rem;
}

.policy-cache-settings__enable,
.policy-cache-settings__footer,
.policy-cache-danger {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 1rem;
}

.policy-cache-fields {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(9rem, 1fr));
  gap: 0.75rem;
}

.policy-cache-field {
  display: grid;
  align-content: start;
  gap: 0.375rem;
  min-width: 0;
  color: var(--app-text-muted);
  font-size: 0.75rem;
  font-weight: 600;
}

.policy-cache-field small {
  color: var(--app-error);
  font-size: 0.7rem;
  font-weight: 400;
  line-height: 1.35;
}

.policy-cache-settings__footer {
  padding-top: 0.875rem;
  border-top: 1px solid var(--app-border-subtle);
}

.policy-cache-settings__footer > p {
  max-width: 64ch;
  margin: 0;
}

.policy-cache-danger {
  border-top: 1px solid color-mix(in srgb, var(--app-error) 28%, var(--app-border-subtle));
  padding: 0.75rem 1rem;
  background: color-mix(in srgb, var(--app-error) 5%, var(--app-panel));
}

.policy-cache-danger h3,
.policy-cache-danger p {
  margin: 0;
}

.policy-cache-danger h3 {
  color: var(--app-text);
  font-size: 0.875rem;
  font-weight: 600;
}

.policy-cache-danger p {
  max-width: 70ch;
  margin-top: 0.25rem;
  color: var(--app-text-muted);
  font-size: 0.75rem;
  line-height: 1.45;
}

@container (min-width: 48rem) {
  .policy-data-header {
    display: grid;
    align-items: center;
    gap: 0.75rem;
    border-bottom: 1px solid var(--app-border-subtle);
    padding: 0.5rem 1rem;
    background: color-mix(in srgb, var(--app-panel-muted) 62%, var(--app-panel));
    color: var(--app-text-muted);
    font-size: 0.75rem;
    font-weight: 600;
    line-height: 1.35;
  }

  .policy-data-row {
    align-items: center;
    gap: 0.75rem;
    padding: 0.625rem 1rem;
  }

  .policy-provider-grid {
    grid-template-areas: "identity type secret state actions";
    grid-template-columns:
      minmax(12rem, 1.3fr)
      minmax(7rem, 0.55fr)
      minmax(8rem, 0.7fr)
      minmax(7rem, 0.55fr)
      4.5rem;
  }

  .policy-rule-grid {
    grid-template-areas: "identity match action state actions";
    grid-template-columns:
      minmax(8.5rem, 0.8fr)
      minmax(10rem, 1.25fr)
      minmax(10rem, 1.05fr)
      minmax(7.5rem, 0.75fr)
      4.5rem;
  }

  .policy-data-label {
    display: none;
  }

  .policy-data-actions {
    flex-wrap: nowrap;
  }
}

@media (pointer: coarse) {
  .policy-data-actions :deep(.n-button) {
    min-width: 2.75rem;
    min-height: 2.75rem;
  }
}

.workbench-section-header {
  padding: 0.625rem 1rem;
  flex-direction: column;
  align-items: stretch;
}

.workbench-section-header > :deep(.n-button) {
  width: 100%;
}

@media (min-width: 640px) {
  .policy-local-filter {
    grid-template-columns: minmax(12rem, 1fr) minmax(9rem, 11rem) auto auto;
    align-items: center;
  }

  .workbench-section-header {
    flex-direction: row;
    align-items: center;
  }

  .workbench-section-header > :deep(.n-button) {
    width: auto;
  }
}

@media (max-width: 639px) {
  .policy-cache-settings__enable,
  .policy-cache-settings__footer,
  .policy-cache-danger {
    align-items: stretch;
    flex-direction: column;
  }

  .policy-cache-settings__footer > div,
  .policy-cache-danger > :deep(.n-button) {
    width: 100%;
  }

  .policy-cache-settings__footer :deep(.n-button) {
    flex: 1 1 auto;
  }
}
</style>
