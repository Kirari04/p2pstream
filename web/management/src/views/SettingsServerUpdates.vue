<script setup lang="ts">
import { clone, create, equals } from "@bufbuild/protobuf";
import { RefreshCw, Trash2 } from "@lucide/vue";
import { NAlert, NButton, NCheckbox, NCheckboxGroup, NInput, NInputNumber, NPagination, NSelect, NSwitch, NTag } from "naive-ui";
import { computed, inject, onBeforeUnmount, onMounted, ref, toRaw } from "vue";
import { localManagementClient } from "@/api/managementClient";
import PageHeader from "@/components/ui/PageHeader.vue";
import { selectedEnvironmentIdKey } from "@/composables/managementContextKeys";
import { useServerUpdateRequests } from "@/composables/useServerUpdateRequests";
import { useConfirmDialog } from "@/composables/useConfirmDialog";
import { ServerUpdatePolicySchema, ServerUpdateWindowSchema, type ServerUpdatePolicy, type ServerUpdatesResponse } from "@/gen/proto/p2pstream/v1/management_pb";
import { messageFromError } from "@/lib/errors";

const environment = inject(selectedEnvironmentIdKey, computed(() => "0"));
const remote = computed(() => environment.value !== "0");
const dialog = useConfirmDialog();
const status = ref<ServerUpdatesResponse>();
const draft = ref<ServerUpdatePolicy>();
const revision = ref("");
const error = ref("");
const { loading, run } = useServerUpdateRequests(
  payload => localManagementClient.serverUpdates(payload),
  (response, action) => {
    const refresh = action === "save" || !dirty.value;
    status.value = response;
    if (refresh) reset();
    error.value = "";
  },
  e => { error.value = messageFromError(e); },
  () => !remote.value,
);
const busy = computed(() => loading.value || !!status.value?.busy || !!status.value?.recoveryRequired || remote.value);
const dirty = computed(() => !!draft.value && !!status.value?.policy && !equals(ServerUpdatePolicySchema, draft.value, status.value?.policy));
const days = ["Sun","Mon","Tue","Wed","Thu","Fri","Sat"];
const zones = ["UTC", ...Intl.supportedValuesOf("timeZone")].map(value => ({ value, label: value }));
const channels = [{ value: "stable", label: "Stable" }, { value: "staging", label: "Staging" }];
const scopes = [{ value: "patch", label: "Patch only" }, { value: "minor", label: "Minor and patch" }, { value: "all", label: "All releases" }];
let timer: number | undefined;

function date(value: string) {
  return value ? new Date(value).toLocaleString() : "Never";
}

function reset() {
  if (status.value?.policy) {
    draft.value = clone(ServerUpdatePolicySchema, toRaw(status.value.policy));
    revision.value = status.value.revision;
  }
}

function request(action = "status", target = "", options: {
  failurePage?: number;
  cleanupPage?: number;
  poll?: boolean;
  confirm?: () => Promise<boolean>;
} = {}) {
  return run({
    action, target, revision: revision.value,
    failurePage: options.failurePage ?? status.value?.failurePage,
    cleanupPage: options.cleanupPage ?? status.value?.cleanupPage,
    policy: action === "save" ? toRaw(draft.value) : undefined,
  }, options);
}

function install() {
  const target = status.value?.available;
  if (target) void request("install", target, {
    confirm: () => dialog.confirm("Install " + target + " now?", "This overrides the maintenance window, pause, minimum release age and failed-release skip. Public requests and agent tunnels will be interrupted.", "Install now"),
  });
}

function clearFailure(version: string) {
  void request("clear-failure", version, {
    confirm: () => dialog.confirm("Allow " + version + " again?", "This release will be eligible for automatic installation under your saved schedule. Other skipped versions stay blocked.", "Allow release"),
  });
}

function retryUpdater() {
  const target = status.value?.current;
  if (target) void request("retry-updater", target, {
    confirm: () => dialog.confirm("Retry updater replacement?", "The helper will start the updater from " + target + ". The server stays online while the updater restarts.", "Retry replacement"),
  });
}

function restore(time: string, version: string) {
  void request("restore", time, {
    confirm: () => dialog.confirm("Restore " + version + "?", "This immediately restores all server data from " + date(time) + ", including users and credentials. Later changes will no longer be active. Automatic updates will turn off.", "Restore backup"),
  });
}

function addWindow() {
  draft.value?.windows.push(create(ServerUpdateWindowSchema, { days: [1,2,3,4,5], start: "02:00", end: "05:00" }));
}

onMounted(() => {
  void request();
  timer = window.setInterval(() => {
    if (status.value?.busy || !dirty.value) void request("status", "", { poll: true });
  }, 5000);
});
onBeforeUnmount(() => { window.clearInterval(timer); dialog.handleCancel(); });
</script>

<template>
  <div class="stack-xl updates">
    <PageHeader title="Server updates" description="Manage releases and recovery for the local Compose server.">
      <template #actions>
        <NButton secondary size="small" :disabled="loading || remote" @click="request()">
          <template #icon><RefreshCw class="icon-sm" /></template>Refresh
        </NButton>
      </template>
    </PageHeader>
    <NAlert v-if="remote" type="warning">Select the local environment to manage server updates.</NAlert>
    <NAlert v-if="error" type="warning">{{ error }} <span v-if="!status"><a href="https://kirari04.github.io/p2pstream/operations/server-updates" target="_blank" rel="noopener">Troubleshoot the Compose updater</a></span></NAlert>
    <template v-if="status && draft && !remote">
      <section class="stack-md">
        <div class="row">
          <div class="stack-sm">
            <div class="actions">
              <div>
                <p class="copy-xs muted-text">Server</p>
                <strong class="version">{{ status.current }}</strong>
              </div>
              <div class="updater-version">
                <p class="copy-xs muted-text">Updater</p>
                <strong class="version">{{ status.updaterVersion || "Unknown" }}</strong>
              </div>
              <NTag v-if="status.available" type="info" :bordered="false">{{ status.available }} available</NTag>
            </div>
            <p role="status">{{ status.status }}</p>
            <p class="copy-xs muted-text">Last checked {{ date(status.checked) }}</p>
          </div>
          <div class="actions">
            <a v-if="status.available" :href="'https://github.com/Kirari04/p2pstream/releases/tag/' + status.available" target="_blank" rel="noopener">Release notes</a>
            <NButton :disabled="busy || dirty" @click="request('check')">Check for updates</NButton>
            <NButton type="primary" :disabled="busy || dirty || status.repairRequired || !status.available" @click="install">Update now</NButton>
          </div>
        </div>
        <NAlert v-if="status.recoveryRequired" type="error" title="Server recovery required">
          {{ status.lastError || "Check the server and restart the updater." }} Automatic updates are off. See
          <a href="https://kirari04.github.io/p2pstream/operations/server-updates#restore-when-the-server-is-offline" target="_blank" rel="noopener">emergency restore</a>.
        </NAlert>
        <NAlert v-else-if="status.lastError" type="warning" title="Last update problem">
          {{ status.lastError }}
          <p v-if="status.retryAt">Next automatic check after {{ date(status.retryAt) }}</p>
        </NAlert>
        <details class="diagnostics">
          <summary>Deployment and recovery details</summary>
          <dl class="copy-sm">
            <dt>Image source</dt><dd>{{ status.managed ? "Dashboard · generated Compose override" : "Compose · initial image" }}</dd>
            <dt>Server image</dt><dd><code>{{ status.activeImage }}</code></dd>
            <dt>Active data volume</dt><dd><code>{{ status.activeVolume }}</code></dd>
            <dt>Latest recovery point</dt><dd>{{ status.backups[0] ? status.backups[0].version + " · " + date(status.backups[0].time) : "None yet" }}</dd>
            <dt>Updater downloads</dt>
            <dd>{{ status.managedImages }} {{ status.managedImages === 1 ? "image" : "images" }} · {{ Math.ceil(Number(status.managedImageBytes) / 1048576) }} MiB including shared layers</dd>
            <dt>Last space check</dt><dd>{{ status.disk || "No check yet" }}</dd>
            <dt>Last live check</dt><dd>{{ status.health || "No check yet" }}</dd>
          </dl>
        </details>
        <NAlert v-if="status.updaterWarning" type="warning" title="Updater needs attention">
          <div class="row">
            <span>{{ status.updaterWarning }}</span>
            <NButton v-if="!status.busy" size="small" :disabled="busy || dirty" @click="retryUpdater">Retry updater</NButton>
          </div>
        </NAlert>
        <NAlert v-if="status.failures.length" type="warning" title="Skipped releases">
          <div class="stack-md">
            <div v-for="failure in status.failures" :key="failure.version" class="row">
              <div>
                <strong>{{ failure.version }}</strong> · {{ failure.reason }}
                <p class="copy-xs">{{ failure.attempts }} failed {{ failure.attempts === 1 ? "attempt" : "attempts" }} · {{ date(failure.time) }}</p>
              </div>
              <NButton size="small" :disabled="busy || dirty" @click="clearFailure(failure.version)">Allow again</NButton>
            </div>
            <NPagination v-if="status.failurePages > 1" simple size="small" :disabled="loading"
              :page="status.failurePage" :page-count="status.failurePages"
              @update:page="failurePage => request('status', '', { failurePage })" />
          </div>
        </NAlert>
        <NAlert v-else-if="status.quarantined" type="warning">Automatic updates skip {{ status.quarantined }} after a failed installation.</NAlert>
      </section>

      <fieldset :disabled="busy" :inert="busy" class="stack-lg">
        <div class="row">
          <h3>Automatic updates</h3>
          <NSwitch v-model:value="draft.enabled" aria-label="Automatic updates" :disabled="busy" />
        </div>
        <div class="fields">
          <label>Release channel<NSelect v-model:value="draft.channel" :options="channels" /></label>
          <label>Update scope<NSelect v-model:value="draft.scope" :disabled="!!draft.pin" :options="scopes" /></label>
          <label>Minimum age (hours)<NInputNumber v-model:value="draft.minimumAgeHours" :min="0" :max="8760" :precision="0" /></label>
          <label>Exact version (optional)<NInput v-model:value="draft.pin" placeholder="v1.2.3" /></label>
        </div>
        <p class="copy-sm muted-text">An exact version overrides the update scope. Clear it to follow the selected channel. After the first managed activation, the dashboard controls the image and P2PSTREAM_IMAGE no longer selects it.</p>
        <NCheckbox v-model:checked="draft.downloadAhead">Download before the maintenance window</NCheckbox>
        <div v-if="draft.enabled" class="actions">
          <template v-if="Date.parse(draft.pausedUntil) > Date.now()">
            Paused until {{ date(draft.pausedUntil) }}
            <NButton size="small" @click="draft.pausedUntil = ''">Resume</NButton>
          </template>
          <NButton v-else secondary size="small" @click="draft.pausedUntil = new Date(Date.now() + 7 * 86400000).toISOString()">Pause for 7 days</NButton>
        </div>
        <div class="row divider">
          <h3>Maintenance windows</h3>
          <NSelect v-model:value="draft.timezone" aria-label="Time zone" class="zone" filterable :options="zones" />
        </div>
        <p class="copy-sm muted-text">Select the days each window starts. An earlier end time means the following day. Recovery can finish outside the window.</p>
        <div v-for="(w, i) of draft.windows" :key="i" class="row">
          <NCheckboxGroup v-model:value="w.days" class="actions">
            <NCheckbox v-for="d in [1,2,3,4,5,6,0]" :key="d" :value="d">{{ days[d] }}</NCheckbox>
          </NCheckboxGroup>
          <div class="actions">
            <input v-model="w.start" type="time" aria-label="Start time" /> to
            <input v-model="w.end" type="time" aria-label="End time" />
            <NButton quaternary aria-label="Remove window" @click="draft.windows.splice(i,1)"><Trash2 class="icon-sm" /></NButton>
          </div>
        </div>
        <NAlert v-if="!draft.windows.length" type="warning">No time restrictions. Automatic updates may start at any time.</NAlert>
        <div class="row">
          <NButton secondary size="small" :disabled="draft.windows.length >= 14" @click="addWindow">Add window</NButton>
          <p v-if="!dirty && status.nextWindow" class="copy-sm muted-text">
            {{ Date.parse(status.nextWindow) <= Date.now() ? "Window open" : "Next window · " + status.nextWindow.replace("T"," ") }}
          </p>
        </div>
        <h3 class="divider">Backup and recovery</h3>
        <p class="copy-sm muted-text">Each installation keeps the previous image and data volume. Failed readiness checks trigger automatic rollback. If the active data is damaged, restore a verified recovery point below. The updater keeps the damaged volume separately for inspection.</p>
        <div class="fields">
          <label>Backups to keep<NInputNumber v-model:value="draft.retain" :min="1" :max="20" :precision="0" /></label>
          <label>Public HTTPS hostname (optional)<NInput v-model:value="draft.healthHost" placeholder="app.example.com" /></label>
          <label>Health timeout (seconds)<NInputNumber v-model:value="draft.timeoutSeconds" :min="15" :max="900" :precision="0" /></label>
        </div>
        <p class="copy-sm muted-text">After traffic resumes, the updater can check the hostname’s root path on local port 443. Use a route with a trusted certificate that returns 2xx or 3xx. A failed live check turns off automatic updates and keeps new writes.</p>
        <div class="actions divider">
          <NButton type="primary" :disabled="busy || !dirty" @click="request('save')">Save settings</NButton>
          <NButton :disabled="!dirty || busy" @click="reset">Discard changes</NButton>
          <span v-if="dirty" class="copy-xs muted-text">Unsaved changes</span>
        </div>
      </fieldset>
      <section class="stack-lg">
        <h3>Recovery points</h3>
        <NAlert v-if="status.pendingCleanup.length || status.pendingImages" type="warning" title="Storage cleanup pending">
          <div class="stack-sm">
            <p>The updater retries cleanup every five minutes while idle.</p>
            <p v-if="status.pendingImages">{{ status.pendingImages }} unused {{ status.pendingImages === 1 ? "image" : "images" }} pending removal</p>
            <div v-for="name in status.pendingCleanup" :key="name" class="volume"><code>{{ name }}</code></div>
            <NPagination v-if="status.cleanupPages > 1" simple size="small" :disabled="loading"
              :page="status.cleanupPage" :page-count="status.cleanupPages"
              @update:page="cleanupPage => request('status', '', { cleanupPage })" />
          </div>
        </NAlert>
        <p v-if="!status.backups.length" class="muted-text">Your first backup will appear here after an update.</p>
        <div v-for="b in status.backups" :key="b.time" class="row divider">
          <strong>{{ b.version }}</strong><span>{{ date(b.time) }}</span>
          <NButton secondary size="small" :disabled="busy || dirty || status.repairRequired" @click="restore(b.time,b.version)">Restore</NButton>
        </div>
      </section>
      <section class="stack-lg">
        <h3>Update history</h3>
        <p v-if="!status.history.length" class="muted-text">No installations yet.</p>
        <div v-for="entry in status.history" :key="entry.time" class="row divider">
          <strong>{{ entry.version }}</strong>
          <NTag :type="['Updated','Restored','Updater updated'].includes(entry.result) ? 'success' : 'warning'">{{ entry.result }}</NTag>
          <span>{{ entry.detail }}</span>
          <span class="copy-xs muted-text">{{ date(entry.time) }} · {{ entry.seconds }}s</span>
        </div>
      </section>
    </template>
  </div>
</template>

<style scoped>
.volume { margin-top: .5rem; overflow-wrap: anywhere; }
.diagnostics summary { cursor: pointer; }
.diagnostics dl { display: grid; grid-template-columns: auto minmax(0,1fr); gap: .6rem 1rem; }
.diagnostics dt { color: var(--app-text-muted); }
.diagnostics dd { margin: 0; overflow-wrap: anywhere; }
@media (max-width: 35rem) { .diagnostics dl { grid-template-columns: 1fr; } }
.updates { max-width: 72rem; }
.version { font-size: 1.125rem; font-variant-numeric: tabular-nums; }
.updater-version { border-inline-start: 1px solid var(--app-border-subtle); padding-inline-start: .875rem; }
section, fieldset { min-width: 0; margin: 0; padding: 1.25rem; border: 1px solid var(--app-border-subtle); border-radius: 10px; background: var(--app-panel); }
.row,.actions { display: flex; align-items: center; flex-wrap: wrap; gap: .75rem; }
.row { justify-content: space-between; }
.fields { display: grid; grid-template-columns: repeat(auto-fit,minmax(min(100%,13rem),1fr)); gap: 1rem; }
label { display: grid; gap: .5rem; font-size: .85rem; }
.divider { border-top: 1px solid var(--app-border-subtle); padding-top: 1rem; }
.zone { max-width: 17rem; }
input { background: var(--app-panel); color: inherit; border: 1px solid var(--app-border); border-radius: .4rem; padding: .45rem; }
a { color: var(--app-accent); }
</style>
