<script setup lang="ts">
import { Search as SearchIcon } from "@lucide/vue";
import { computed, nextTick, ref, watch } from "vue";
import {
  groupCommandPaletteMatches,
  matchCommandPaletteItems,
  type CommandPaletteItem,
  type CommandPaletteMatch,
} from "@/lib/commandPalette";

const props = defineProps<{
  show: boolean;
  items: readonly CommandPaletteItem[];
}>();

const emit = defineEmits<{
  (event: "update:show", show: boolean): void;
  (event: "run", item: CommandPaletteItem): void;
}>();

const query = ref("");
const activeIndex = ref(0);
const inputElement = ref<HTMLInputElement | null>(null);
const listElement = ref<HTMLElement | null>(null);
let previousFocus: HTMLElement | null = null;

const matches = computed(() => matchCommandPaletteItems(props.items, query.value));
const groups = computed(() => groupCommandPaletteMatches(matches.value));
const flatMatches = computed(() => groups.value.flatMap((group) => group.matches));

const activeMatch = computed<CommandPaletteMatch | null>(
  () => flatMatches.value[activeIndex.value] ?? null,
);
const activeOptionId = computed(() =>
  activeMatch.value ? optionId(activeMatch.value.item) : undefined,
);

function optionId(item: CommandPaletteItem): string {
  return `command-option-${item.id.replace(/[^a-zA-Z0-9_-]/g, "-")}`;
}

function titleSegments(match: CommandPaletteMatch): Array<{ text: string; marked: boolean }> {
  const segments: Array<{ text: string; marked: boolean }> = [];
  let cursor = 0;
  for (const [start, end] of match.titleRanges) {
    if (start > cursor) segments.push({ text: match.item.title.slice(cursor, start), marked: false });
    segments.push({ text: match.item.title.slice(start, end), marked: true });
    cursor = end;
  }
  if (cursor < match.item.title.length) {
    segments.push({ text: match.item.title.slice(cursor), marked: false });
  }
  return segments;
}

function close() {
  emit("update:show", false);
}

function run(item: CommandPaletteItem) {
  if (item.disabled) return;
  emit("run", item);
  close();
}

function moveActive(delta: number) {
  const count = flatMatches.value.length;
  if (count === 0) return;
  activeIndex.value = (activeIndex.value + delta + count) % count;
  scrollActiveIntoView();
}

function setActiveEdge(end: boolean) {
  const count = flatMatches.value.length;
  if (count === 0) return;
  activeIndex.value = end ? count - 1 : 0;
  scrollActiveIntoView();
}

function scrollActiveIntoView() {
  void nextTick(() => {
    const id = activeOptionId.value;
    if (!id) return;
    listElement.value?.querySelector(`[id="${id}"]`)?.scrollIntoView({ block: "nearest" });
  });
}

function handleInputKeydown(event: KeyboardEvent) {
  switch (event.key) {
    case "ArrowDown":
      event.preventDefault();
      moveActive(1);
      break;
    case "ArrowUp":
      event.preventDefault();
      moveActive(-1);
      break;
    case "Home":
      if (query.value === "") {
        event.preventDefault();
        setActiveEdge(false);
      }
      break;
    case "End":
      if (query.value === "") {
        event.preventDefault();
        setActiveEdge(true);
      }
      break;
    case "Enter": {
      event.preventDefault();
      const match = activeMatch.value;
      if (match) run(match.item);
      break;
    }
    default:
      break;
  }
}

function handleDialogKeydown(event: KeyboardEvent) {
  if (event.key === "Escape") {
    event.stopPropagation();
    close();
    return;
  }
  // The palette is a single combobox; keep keyboard focus on the input so
  // aria-activedescendant stays truthful instead of letting Tab escape.
  if (event.key === "Tab") {
    event.preventDefault();
    inputElement.value?.focus();
  }
}

watch(
  () => props.show,
  async (show) => {
    if (show) {
      previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
      query.value = "";
      activeIndex.value = 0;
      await nextTick();
      inputElement.value?.focus();
    } else if (previousFocus) {
      const target = previousFocus;
      previousFocus = null;
      await nextTick();
      target.focus();
    }
  },
);

watch([query, () => props.items], () => {
  activeIndex.value = 0;
});
</script>

<template>
  <Teleport to="body">
    <div
      v-if="show"
      class="command-overlay"
      data-testid="command-palette"
      @click.self="close"
      @keydown="handleDialogKeydown"
    >
      <div
        class="command-dialog"
        role="dialog"
        aria-modal="true"
        aria-label="Command palette"
      >
        <div class="command-dialog__input-row">
          <SearchIcon class="command-dialog__search-icon" aria-hidden="true" />
          <input
            ref="inputElement"
            v-model="query"
            class="command-dialog__input"
            type="text"
            role="combobox"
            aria-label="Search pages and actions"
            aria-expanded="true"
            aria-controls="command-palette-options"
            aria-haspopup="listbox"
            aria-autocomplete="list"
            :aria-activedescendant="activeOptionId"
            autocomplete="off"
            autocapitalize="off"
            spellcheck="false"
            placeholder="Search pages and actions…"
            @keydown="handleInputKeydown"
          />
          <kbd class="command-dialog__esc" aria-hidden="true">esc</kbd>
        </div>

        <div
          id="command-palette-options"
          ref="listElement"
          class="command-dialog__list"
          role="listbox"
          aria-label="Commands"
        >
          <template v-if="flatMatches.length > 0">
            <div v-for="group in groups" :key="group.group" class="command-group">
              <div class="command-group__label" role="presentation">{{ group.group }}</div>
              <div
                v-for="match in group.matches"
                :id="optionId(match.item)"
                :key="match.item.id"
                class="command-option"
                :class="{
                  'command-option--active': activeOptionId === optionId(match.item),
                  'command-option--disabled': match.item.disabled,
                }"
                role="option"
                :aria-selected="activeOptionId === optionId(match.item)"
                :aria-disabled="match.item.disabled || undefined"
                @pointermove="activeIndex = flatMatches.indexOf(match)"
                @click="run(match.item)"
              >
                <span class="command-option__title">
                  <template v-for="(segment, index) in titleSegments(match)" :key="index">
                    <mark v-if="segment.marked">{{ segment.text }}</mark>
                    <template v-else>{{ segment.text }}</template>
                  </template>
                </span>
                <span v-if="match.item.disabled && match.item.disabledReason" class="command-option__hint">
                  {{ match.item.disabledReason }}
                </span>
                <span v-else-if="match.item.current" class="command-option__hint command-option__hint--current">
                  Current
                </span>
                <span v-else-if="match.item.hint" class="command-option__hint">{{ match.item.hint }}</span>
              </div>
            </div>
          </template>
          <p v-else class="command-dialog__empty" role="status">
            No pages or actions match “{{ query }}”.
          </p>
        </div>

        <div class="command-dialog__footer" aria-hidden="true">
          <span><kbd>↑</kbd><kbd>↓</kbd> navigate</span>
          <span><kbd>↵</kbd> select</span>
          <span><kbd>esc</kbd> close</span>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.command-overlay {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal);
  display: flex;
  justify-content: center;
  align-items: flex-start;
  background: var(--app-overlay);
  padding: min(12vh, 7rem) 1rem 1rem;
}

.command-dialog {
  display: flex;
  width: min(37rem, 100%);
  max-height: min(60vh, 32rem);
  flex-direction: column;
  overflow: hidden;
  border: 1px solid var(--app-border-subtle);
  border-radius: 10px;
  background: var(--app-panel);
  box-shadow: 0 24px 60px rgba(0, 0, 0, 0.14);
}

.command-dialog__input-row {
  display: flex;
  flex: 0 0 auto;
  align-items: center;
  gap: 0.625rem;
  border-bottom: 1px solid var(--app-border-subtle);
  padding: 0.75rem 1rem;
}

.command-dialog__search-icon {
  width: 1rem;
  height: 1rem;
  flex: 0 0 auto;
  color: var(--app-text-muted);
}

.command-dialog__input {
  min-width: 0;
  flex: 1 1 auto;
  border: 0;
  background: transparent;
  color: var(--app-text);
  font-size: 0.9375rem;
  outline: none;
}

.command-dialog__input::placeholder {
  color: var(--app-text-muted);
  opacity: 1;
}

.command-dialog__esc,
.command-dialog__footer kbd {
  flex: 0 0 auto;
  border: 1px solid var(--app-border-subtle);
  border-radius: 4px;
  background: var(--app-panel-muted);
  padding: 0.0625rem 0.3125rem;
  color: var(--app-text-muted);
  font-family: var(--font-body);
  font-size: 0.6875rem;
  line-height: 1.4;
}

.command-dialog__list {
  min-height: 0;
  flex: 1 1 auto;
  overflow-y: auto;
  overscroll-behavior: contain;
  padding: 0.5rem;
}

.command-group + .command-group {
  margin-top: 0.375rem;
}

.command-group__label {
  padding: 0.375rem 0.625rem 0.25rem;
  color: var(--app-text-muted);
  font-size: 0.6875rem;
  font-weight: 600;
}

.command-option {
  display: flex;
  align-items: center;
  gap: 0.75rem;
  min-height: 2.25rem;
  border-radius: 6px;
  padding: 0.375rem 0.625rem;
  color: var(--app-text);
  cursor: pointer;
  font-size: 0.8125rem;
}

.command-option--active {
  background: var(--app-accent-soft);
}

.command-option--disabled {
  color: var(--app-text-muted);
  cursor: not-allowed;
}

.command-option__title {
  min-width: 0;
  flex: 1 1 auto;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.command-option__title mark {
  background: transparent;
  color: var(--app-accent);
  font-weight: 600;
}

.command-option--disabled .command-option__title mark {
  color: inherit;
}

.command-option__hint {
  flex: 0 1 auto;
  overflow: hidden;
  color: var(--app-text-muted);
  font-size: 0.75rem;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.command-option__hint--current {
  color: var(--app-accent);
  font-weight: 500;
}

.command-dialog__empty {
  margin: 0;
  padding: 1.5rem 1rem;
  color: var(--app-text-muted);
  font-size: 0.8125rem;
  text-align: center;
  overflow-wrap: anywhere;
}

.command-dialog__footer {
  display: flex;
  flex: 0 0 auto;
  gap: 1rem;
  border-top: 1px solid var(--app-border-subtle);
  padding: 0.5rem 1rem;
  color: var(--app-text-muted);
  font-size: 0.6875rem;
}

.command-dialog__footer span {
  display: inline-flex;
  align-items: center;
  gap: 0.25rem;
}

@media (max-width: 639px) {
  .command-overlay {
    padding: 0.75rem;
  }

  .command-dialog {
    max-height: min(70vh, 32rem);
  }

  .command-dialog__footer {
    display: none;
  }
}

@media (pointer: coarse) {
  .command-option {
    min-height: 2.75rem;
  }
}
</style>
