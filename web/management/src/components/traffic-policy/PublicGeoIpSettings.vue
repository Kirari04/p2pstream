<script setup lang="ts">
import { computed, inject, onBeforeUnmount, onMounted, reactive, ref, watch } from "vue";
import { onBeforeRouteLeave, onBeforeRouteUpdate } from "vue-router";
import { KeyRound as KeyIcon, RefreshCw as RefreshIcon } from "@lucide/vue";
import { NAlert, NButton, NCheckbox, NInput } from "naive-ui";
import DisabledHint from "@/components/DisabledHint.vue";
import KeyValueList, { type KeyValueRow } from "@/components/kit/KeyValueList.vue";
import StatusDot, { type StatusTone } from "@/components/kit/StatusDot.vue";
import { isBusyKey, runManagementActionKey } from "@/composables/managementContextKeys";
import { useConfirmDialog } from "@/composables/useConfirmDialog";
import { useManagementClient } from "@/composables/useManagementClient";
import { BUSY_REASON } from "@/lib/disabledReasons";
import {
  formatRefreshTimestamp,
  geoIpSettingsFormFromProto,
  geoIpSettingsPayloadFromForm,
  geoIpSettingsValidationReason,
  isRefreshStale,
  type GeoIpSettingsForm,
} from "@/lib/publicVisitorIdentityForm";
import {
  WAF_SECTION_PATHS,
  geoIpAvailability,
  geoIpAvailabilityLabel,
  wafRuleUsesGeography,
} from "@/lib/wafPolicySections";
import type { GetPublicProxyConfigResponse } from "@/gen/proto/p2pstream/v1/management_pb";

const props = defineProps<{
  config: GetPublicProxyConfigResponse | null;
}>();

const managementClient = useManagementClient();
const runManagementAction = inject(runManagementActionKey);
const isBusy = inject(isBusyKey, computed(() => false));
const { confirm } = useConfirmDialog();

const geoIpSettings = computed(() => props.config?.geoIpSettings);
const geoIpStatus = computed(() => geoIpSettings.value?.databaseStatus);
const availability = computed(() => geoIpAvailability(geoIpSettings.value));
const availabilityTone = computed<StatusTone>(() => {
  if (availability.value === "ready") return "success";
  return availability.value === "not-ready" ? "warning" : "neutral";
});
const geoDatabaseStale = computed(() => Boolean(
  geoIpSettings.value?.enabled
  && geoIpStatus.value?.ready
  && isRefreshStale(geoIpStatus.value.lastUpdateSuccessAtUnixMillis),
));
const geoRuleCount = computed(() => (props.config?.wafRules ?? []).filter(wafRuleUsesGeography).length);
const databaseFacts = computed<KeyValueRow[]>(() => [
  { key: "database", label: "Database", value: geoIpStatus.value?.databaseType || "No database loaded" },
  { key: "build", label: "Build date", value: formatRefreshTimestamp(geoIpStatus.value?.buildAtUnixMillis) },
  { key: "success", label: "Last success", value: formatRefreshTimestamp(geoIpStatus.value?.lastUpdateSuccessAtUnixMillis) },
  { key: "attempt", label: "Last attempt", value: formatRefreshTimestamp(geoIpStatus.value?.lastUpdateAttemptAtUnixMillis) },
]);

const geoForm = reactive(geoIpSettingsFormFromProto());
const geoFormDirty = ref(false);
let geoFormSyncing = false;

const geoSaveDisabledReason = computed(() => {
  if (isBusy.value) return BUSY_REASON;
  return geoIpSettingsValidationReason(geoForm);
});
const geoRefreshDisabledReason = computed(() => {
  if (isBusy.value) return BUSY_REASON;
  if (geoFormDirty.value) return "Save or discard the pending GeoIP changes first.";
  if (!geoIpSettings.value?.maxmindAccountId || !geoIpSettings.value.maxmindLicenseKeySet) {
    return "Save valid MaxMind credentials first.";
  }
  return "";
});

watch(geoIpSettings, (settings) => {
  if (!geoFormDirty.value) syncGeoForm(geoIpSettingsFormFromProto(settings));
}, { immediate: true });
watch(geoForm, () => {
  if (!geoFormSyncing) geoFormDirty.value = true;
}, { deep: true, flush: "sync" });

// The draft holds a secret the API never returns, so leaving this page with
// unsaved input asks first instead of dropping it silently.
onBeforeRouteUpdate((to, from) => (to.path === from.path ? true : confirmDiscardGeoIpChanges()));
onBeforeRouteLeave(() => confirmDiscardGeoIpChanges());
onMounted(() => window.addEventListener("beforeunload", protectGeoIpDraftBeforeUnload));
onBeforeUnmount(() => window.removeEventListener("beforeunload", protectGeoIpDraftBeforeUnload));

function syncGeoForm(value: GeoIpSettingsForm) {
  geoFormSyncing = true;
  Object.assign(geoForm, value);
  geoFormDirty.value = false;
  geoFormSyncing = false;
}

function discardGeoIpChanges() {
  syncGeoForm(geoIpSettingsFormFromProto(geoIpSettings.value));
}

async function confirmDiscardGeoIpChanges(): Promise<boolean> {
  if (!geoFormDirty.value) return true;
  const shouldDiscard = await confirm(
    "Discard unsaved GeoIP settings?",
    "The MaxMind credentials and GeoIP state in this form have not been saved and will be lost.",
    "Discard changes",
  );
  if (shouldDiscard) discardGeoIpChanges();
  return shouldDiscard;
}

function protectGeoIpDraftBeforeUnload(event: BeforeUnloadEvent) {
  if (!geoFormDirty.value) return;
  event.preventDefault();
  event.returnValue = "";
}

async function run(action: () => Promise<void>, successMessage?: string): Promise<boolean> {
  if (!runManagementAction) return false;
  return runManagementAction(action, successMessage);
}

async function saveGeoIpSettings() {
  if (geoSaveDisabledReason.value) return;
  const payload = geoIpSettingsPayloadFromForm(geoForm);
  const ok = await run(async () => {
    await managementClient.updatePublicGeoIpSettings(payload);
  }, payload.enabled ? "GeoIP settings saved" : "GeoIP disabled");
  if (ok) {
    syncGeoForm({
      enabled: payload.enabled,
      maxmindAccountId: payload.maxmindAccountId,
      maxmindLicenseKey: "",
      licenseKeySaved: payload.clearLicenseKey
        ? false
        : geoForm.licenseKeySaved || Boolean(payload.maxmindLicenseKey),
      clearLicenseKey: false,
    });
  }
}

async function refreshGeoIpDatabase() {
  if (geoRefreshDisabledReason.value) return;
  await run(async () => {
    await managementClient.refreshPublicGeoIpDatabase({});
  }, "GeoIP database refreshed");
}
</script>

<template>
  <section class="geoip surface-card" aria-labelledby="geoip-heading">
    <div class="geoip__header surface-card__header">
      <div class="geoip__title">
        <h2 id="geoip-heading" class="copy-base weight-semibold">GeoLite2 Country database</h2>
        <StatusDot :tone="availabilityTone" :label="geoIpAvailabilityLabel(availability)" />
        <span v-if="geoFormDirty" class="geoip__unsaved">Unsaved changes</span>
      </div>
      <DisabledHint :disabled="Boolean(geoRefreshDisabledReason)" :reason="geoRefreshDisabledReason">
        <NButton secondary size="small" :disabled="Boolean(geoRefreshDisabledReason)" @click="refreshGeoIpDatabase">
          <template #icon><RefreshIcon class="icon-sm" /></template>
          Refresh database
        </NButton>
      </DisabledHint>
    </div>

    <div class="geoip__status">
      <p class="geoip__copy">
        Lookups stay local. MaxMind credentials are used only to maintain the country database; the license key is never returned by the API.
        <template v-if="geoRuleCount">
          <router-link class="geoip__link" :to="WAF_SECTION_PATHS.rules">{{ geoRuleCount.toString() }} WAF {{ geoRuleCount === 1 ? 'rule targets' : 'rules target' }} countries</router-link>
          and {{ geoRuleCount === 1 ? 'depends' : 'depend' }} on it.
        </template>
      </p>

      <NAlert v-if="geoIpStatus?.lastUpdateError" type="warning" :show-icon="false" class="wrap-anywhere">
        <strong>Last refresh failed.</strong> {{ geoIpStatus.lastUpdateError }}
        <span v-if="geoIpStatus.ready"> The last valid database remains active.</span>
      </NAlert>
      <NAlert v-if="geoDatabaseStale" type="warning" :show-icon="false">
        <strong>The country database has not refreshed successfully in more than 24 hours.</strong>
        The last valid database remains active; check credentials and outbound access if the next automatic refresh also fails.
      </NAlert>

      <KeyValueList class="geoip__facts" layout="columns" :rows="databaseFacts" aria-label="GeoIP database status" />

      <p v-if="geoRefreshDisabledReason" class="geoip__note" role="status">
        Database refresh unavailable: {{ geoRefreshDisabledReason }}
      </p>
    </div>

    <form class="geoip__form" @submit.prevent="saveGeoIpSettings">
      <h3 class="copy-sm weight-semibold">MaxMind credentials</h3>
      <div class="geoip__fields">
        <label class="geoip__field">
          <span>MaxMind account ID</span>
          <NInput v-model:value="geoForm.maxmindAccountId" size="small" :maxlength="64" autocomplete="off" placeholder="Account ID" />
        </label>
        <label class="geoip__field">
          <span>MaxMind license key</span>
          <NInput
            v-model:value="geoForm.maxmindLicenseKey"
            size="small"
            type="password"
            :maxlength="256"
            autocomplete="new-password"
            :disabled="geoForm.clearLicenseKey"
            :placeholder="geoForm.licenseKeySaved ? 'Saved — leave blank to retain' : 'License key'"
          >
            <template #prefix><KeyIcon class="icon-sm muted-text" aria-hidden="true" /></template>
          </NInput>
        </label>
      </div>
      <p v-if="geoSaveDisabledReason" class="geoip__note" role="status">
        GeoIP settings cannot be saved: {{ geoSaveDisabledReason }}
      </p>
      <div class="geoip__footer">
        <div class="geoip__toggles">
          <NCheckbox v-model:checked="geoForm.enabled">Enable GeoIP country lookups</NCheckbox>
          <NCheckbox v-if="geoForm.licenseKeySaved" v-model:checked="geoForm.clearLicenseKey">
            Clear saved license key
          </NCheckbox>
        </div>
        <div class="geoip__actions">
          <NButton v-if="geoFormDirty" secondary size="small" attr-type="button" :disabled="isBusy" @click="discardGeoIpChanges">
            Discard changes
          </NButton>
          <DisabledHint :disabled="Boolean(geoSaveDisabledReason)" :reason="geoSaveDisabledReason">
            <NButton type="primary" size="small" attr-type="submit" :disabled="Boolean(geoSaveDisabledReason)">
              Save GeoIP settings
            </NButton>
          </DisabledHint>
        </div>
      </div>
    </form>
  </section>
</template>

<style scoped>
.geoip__header {
  align-items: center;
}

.geoip__title {
  display: flex;
  min-width: 0;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.375rem 0.75rem;
}

.geoip__title h2,
.geoip__form h3 {
  margin: 0;
  line-height: 1.4;
}

.geoip__unsaved {
  color: var(--app-warning);
  font-size: 0.75rem;
  font-weight: 500;
}

.geoip__status,
.geoip__form {
  display: grid;
  gap: 1rem;
  padding: 1rem 1.25rem 1.25rem;
}

.geoip__form {
  border-top: 1px solid var(--app-border-subtle);
}

.geoip__copy,
.geoip__note {
  max-width: 70ch;
  margin: 0;
  color: var(--app-text-muted);
  font-size: 0.8125rem;
  line-height: 1.55;
}

.geoip__note {
  font-size: 0.75rem;
}

.geoip__link {
  color: var(--app-accent);
  text-decoration: underline;
  text-underline-offset: 0.18em;
}

.geoip__facts {
  border-block: 1px solid var(--app-border-subtle);
  padding-block: 0.875rem;
}

.geoip__fields {
  display: grid;
  gap: 1rem;
}

.geoip__field {
  display: grid;
  min-width: 0;
  gap: 0.375rem;
  color: var(--app-text-muted);
  font-size: 0.75rem;
  font-weight: 500;
}

.geoip__footer,
.geoip__toggles,
.geoip__actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
}

.geoip__footer {
  justify-content: space-between;
  gap: 0.75rem 1rem;
}

.geoip__toggles {
  gap: 0.5rem 1.25rem;
}

.geoip__actions {
  gap: 0.5rem;
}

@media (min-width: 40rem) {
  .geoip__fields {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 39.99rem) {
  .geoip__header {
    align-items: flex-start;
    flex-direction: column;
  }
}
</style>
