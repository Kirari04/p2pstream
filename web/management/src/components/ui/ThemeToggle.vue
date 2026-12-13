<script setup lang="ts">
import { NButton, NDropdown, NIcon } from "naive-ui";
import { Monitor, Moon, Sun } from "@lucide/vue";
import { computed, h, ref } from "vue";
import { useThemeMode } from "@/composables/useThemeMode";

const { themeMode, setThemeMode } = useThemeMode();

const themeOptions = [
  { mode: "system", label: "System theme", icon: Monitor },
  { mode: "light", label: "Light theme", icon: Sun },
  { mode: "dark", label: "Dark theme", icon: Moon },
] as const;
const open = ref(false);
const activeOption = computed(() => themeOptions.find((option) => option.mode === themeMode.value) ?? themeOptions[0]);
const menuOptions = themeOptions.map(({ mode, label, icon }) => ({
  key: mode,
  label,
  icon: () => h(icon, { "aria-hidden": "true", size: 15 }),
}));

function selectTheme(key: string) {
  const option = themeOptions.find((item) => item.mode === key);
  if (option) setThemeMode(option.mode);
}
</script>

<template>
  <NDropdown
    trigger="click"
    placement="bottom-end"
    :options="menuOptions"
    :value="themeMode"
    @select="selectTheme"
    @update:show="open = $event"
  >
    <NButton
      class="theme-toggle"
      size="small"
      quaternary
      type="default"
      attr-type="button"
      :aria-label="`Color theme: ${activeOption.label}`"
      aria-haspopup="menu"
      :aria-expanded="open"
      :title="activeOption.label"
    >
      <template #icon>
        <NIcon :component="activeOption.icon" aria-hidden="true" />
      </template>
    </NButton>
  </NDropdown>
</template>

<style scoped>
.theme-toggle {
  min-width: 2rem;
  min-height: 2rem;
}

@media (max-width: 639px), (pointer: coarse) {
  .theme-toggle {
    min-width: 2.75rem;
    min-height: 2.75rem;
  }
}
</style>
