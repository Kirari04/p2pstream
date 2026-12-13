<script setup lang="ts">
import { Pencil as PencilIcon } from "@lucide/vue";
import { Plus as PlusIcon } from "@lucide/vue";
import { Trash2 as TrashIcon } from "@lucide/vue";
import { computed, ref } from "vue";
import { NButton } from "naive-ui";
import { useManagementClient } from "@/composables/useManagementClient";
import DisabledHint from "@/components/DisabledHint.vue";
import EmptyState from "@/components/kit/EmptyState.vue";
import PageHeader from "@/components/kit/PageHeader.vue";
import PublicResponseTemplateEditorModal from "@/components/editors/PublicResponseTemplateEditorModal.vue";
import { useConfirmDialog } from "@/composables/useConfirmDialog";
import { useManagementContext } from "@/composables/useManagementContext";
import {
  PublicResponseBodyMode,
  PublicResponseTemplateKind,
  type PublicResponseTemplate,
} from "@/gen/proto/p2pstream/v1/management_pb";

const managementClient = useManagementClient();

const { publicProxyConfig, isBusy, runManagementAction } = useManagementContext();
const editor = ref<InstanceType<typeof PublicResponseTemplateEditorModal> | null>(null);
const { confirm } = useConfirmDialog();

const templates = computed(() => [...(publicProxyConfig.value?.responseTemplates ?? [])].sort((a, b) => {
  const kindOrder = kindRank(a.kind) - kindRank(b.kind);
  if (kindOrder !== 0) return kindOrder;
  return a.name.localeCompare(b.name);
}));
const templateUsageCounts = computed(() => {
  const counts = new Map<string, number>();
  const config = publicProxyConfig.value;
  if (!config) return counts;
  const increment = (id: bigint) => {
    const key = id.toString();
    counts.set(key, (counts.get(key) ?? 0) + 1);
  };
  for (const target of config.routeTargets) {
    if (target.staticResponseBodyMode === PublicResponseBodyMode.TEMPLATE) increment(target.staticResponseTemplateId);
  }
  for (const rule of config.rateLimitRules) {
    if (rule.responseBodyMode === PublicResponseBodyMode.TEMPLATE) increment(rule.responseBodyTemplateId);
  }
  for (const rule of config.wafRules) {
    if (rule.blockResponseBodyMode === PublicResponseBodyMode.TEMPLATE) increment(rule.blockResponseTemplateId);
    if (rule.captchaPageTemplateId) increment(rule.captchaPageTemplateId);
    if (rule.waitingRoomPageTemplateId) increment(rule.waitingRoomPageTemplateId);
  }
  for (const provider of config.accessProviders) {
    if (provider.localAuthLoginTemplateId > 0n) increment(provider.localAuthLoginTemplateId);
  }
  return counts;
});

function kindRank(kind: PublicResponseTemplateKind): number {
  switch (kind) {
    case PublicResponseTemplateKind.GENERIC_BODY:
      return 1;
    case PublicResponseTemplateKind.WAF_CAPTCHA_PAGE:
      return 2;
    case PublicResponseTemplateKind.WAF_WAITING_ROOM_PAGE:
      return 3;
    case PublicResponseTemplateKind.LOCAL_ACCESS_LOGIN_PAGE:
      return 4;
    default:
      return 9;
  }
}

function kindLabel(kind: PublicResponseTemplateKind): string {
  switch (kind) {
    case PublicResponseTemplateKind.GENERIC_BODY:
      return "Generic body";
    case PublicResponseTemplateKind.WAF_CAPTCHA_PAGE:
      return "WAF captcha";
    case PublicResponseTemplateKind.WAF_WAITING_ROOM_PAGE:
      return "Waiting room";
    case PublicResponseTemplateKind.LOCAL_ACCESS_LOGIN_PAGE:
      return "Local sign-in";
    default:
      return "Unknown";
  }
}

function usageCount(template: PublicResponseTemplate): number {
  return templateUsageCounts.value.get(template.id.toString()) ?? 0;
}

function formatUpdatedAt(template: PublicResponseTemplate): string {
  const millis = Number(template.updatedAtUnixMillis || template.createdAtUnixMillis || 0n);
  if (!millis) return "never";
  return new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" }).format(new Date(millis));
}

function openCreate(kind = PublicResponseTemplateKind.GENERIC_BODY) {
  editor.value?.openCreate(kind);
}

function openEdit(template: PublicResponseTemplate) {
  editor.value?.openEdit(template);
}

async function deleteTemplate(template: PublicResponseTemplate) {
  const uses = usageCount(template);
  if (uses > 0) return;
  if (!await confirm("Delete Response Template", `Delete ${template.name}? This cannot be undone.`)) return;
  if (!runManagementAction) return;
  await runManagementAction(async () => {
    await managementClient.deletePublicResponseTemplate({ id: template.id });
  }, "Response template deleted");
}
</script>

<template>
  <div>
    <PageHeader title="Response Templates">
      <template #actions>
        <NButton type="primary" size="small" @click="openCreate()">
          <template #icon><PlusIcon class="icon-sm" /></template>
          Add Template
        </NButton>
      </template>
    </PageHeader>

    <section class="surface-card template-table-shell">
      <div
        v-if="templates.length"
        class="template-table"
        role="table"
        aria-label="Response templates"
        :aria-rowcount="templates.length + 1"
        aria-colcount="5"
      >
        <div class="template-table-header" role="row">
          <span role="columnheader">Template</span>
          <span role="columnheader">Kind</span>
          <span role="columnheader">Usage</span>
          <span role="columnheader">Updated</span>
          <span role="columnheader" class="template-actions-heading">Actions</span>
        </div>
        <div
          v-for="template in templates"
          :key="template.id.toString()"
          :data-testid="`template-row-${template.id.toString()}`"
          class="template-table-row"
          role="row"
        >
          <div class="template-name-cell" role="cell">
            <p class="template-primary-text copy-sm weight-medium base-text" :title="template.name">{{ template.name }}</p>
            <p v-if="template.description" class="template-secondary-text copy-xs muted-text" :title="template.description">{{ template.description }}</p>
          </div>
          <div class="template-kind-cell" role="cell">
            <span class="template-cell-label copy-xs muted-text">Kind</span>
            <span class="copy-sm base-text">{{ kindLabel(template.kind) }}</span>
            <span v-if="template.contentType" class="template-content-type copy-xs muted-text" :title="template.contentType">{{ template.contentType }}</span>
          </div>
          <div class="template-usage-cell" role="cell">
            <span class="template-cell-label copy-xs muted-text">Usage</span>
            <span class="copy-sm" :class="usageCount(template) ? 'base-text' : 'muted-text'">
              {{ usageCount(template).toString() }} {{ usageCount(template) === 1 ? "reference" : "references" }}
            </span>
          </div>
          <div class="template-updated-cell" role="cell">
            <span class="template-cell-label copy-xs muted-text">Updated</span>
            <span class="copy-xs muted-text">{{ formatUpdatedAt(template) }}</span>
          </div>
          <div class="template-actions" role="cell">
            <NButton secondary size="small" aria-label="Edit template" title="Edit template" @click="openEdit(template)">
              <template #icon><PencilIcon class="icon-sm icon-sm" /></template>
            </NButton>
            <DisabledHint :disabled="usageCount(template) > 0 || isBusy" :reason="usageCount(template) > 0 ? 'Remove all references before deleting this template.' : ''">
              <NButton
                secondary
                size="small"
                aria-label="Delete template"
                title="Delete template"
                :disabled="usageCount(template) > 0 || isBusy"
                @click="deleteTemplate(template)"
              >
                <template #icon><TrashIcon class="icon-sm icon-sm" /></template>
              </NButton>
            </DisabledHint>
          </div>
        </div>
      </div>
      <EmptyState
        v-else
        compact
        title="No response templates"
        description="Create reusable bodies for static targets, rate limits, WAF pages, and local-access sign-in forms."
      />
    </section>

    <PublicResponseTemplateEditorModal ref="editor" />
  </div>
</template>

<style scoped>
.template-table-shell {
  --template-actions-width: 5rem;
  container-type: inline-size;
  overflow: hidden;
}

.template-table-header,
.template-table-row {
  display: grid;
  grid-template-columns: minmax(9rem, 1.6fr) minmax(7rem, 1fr) minmax(5rem, 0.65fr) minmax(7rem, 0.85fr) var(--template-actions-width);
  align-items: center;
  column-gap: 1rem;
}

.template-table-header {
  min-height: 2.25rem;
  padding: 0.375rem 1rem;
  border-bottom: 1px solid var(--app-border-subtle);
  background: var(--app-panel-muted);
  color: var(--app-text-muted);
  font-size: 0.6875rem;
  font-weight: 600;
}

.template-table-row {
  min-height: 3rem;
  padding: 0.5rem 1rem;
  border-bottom: 1px solid var(--app-border-subtle);
  transition: background-color 0.15s ease-out;
}

.template-table-row:last-child {
  border-bottom: 0;
}

.template-table-row:hover {
  background: var(--app-panel-muted);
}

.template-table-row > *,
.template-name-cell,
.template-kind-cell,
.template-usage-cell,
.template-updated-cell {
  min-width: 0;
}

.template-primary-text,
.template-secondary-text,
.template-content-type {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  unicode-bidi: plaintext;
}

.template-primary-text,
.template-secondary-text {
  margin: 0;
  line-height: 1.4;
}

.template-kind-cell {
  display: flex;
  min-width: 0;
  flex-direction: column;
  align-items: flex-start;
  gap: 0.125rem;
}

.template-content-type {
  display: block;
  max-width: 100%;
}

.template-usage-cell,
.template-updated-cell {
  display: flex;
  align-items: center;
}

.template-cell-label {
  display: none;
  font-weight: 500;
}

.template-actions {
  display: flex;
  justify-content: flex-end;
  gap: 0.25rem;
}

.template-actions-heading {
  text-align: right;
}

@container (max-width: 42rem) {
  .template-table-header {
    display: none;
  }

  .template-table-row {
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 0.375rem 0.5rem;
    padding: 0.625rem 0.75rem;
  }

  .template-name-cell {
    grid-column: 1 / 3;
  }

  .template-actions {
    grid-column: 3;
    grid-row: 1;
  }

  .template-usage-cell,
  .template-updated-cell {
    align-items: flex-start;
    flex-direction: column;
  }

  .template-cell-label {
    display: block;
  }
}

@media (hover: none), (pointer: coarse) {
  .template-table-shell {
    --template-actions-width: 6rem;
  }

  .template-actions :deep(.n-button) {
    min-width: 2.75rem;
    min-height: 2.75rem;
  }
}

@media (prefers-reduced-motion: reduce) {
  .template-table-row {
    transition: none;
  }
}
</style>
