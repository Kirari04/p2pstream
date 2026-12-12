<script setup lang="ts">
import { computed, h, ref, type Component } from "vue";
import { NDropdown, type DropdownOption } from "naive-ui";
import {
  Activity as ActivityIcon,
  Download as DownloadIcon,
  Bot as AgentIcon,
  ChevronsUpDown as AccountIcon,
  FileCode2 as TemplateIcon,
  Gauge as OverviewIcon,
  KeyRound as TokenIcon,
  LockKeyhole as TlsIcon,
  LogOut as LogoutIcon,
  Network as ProxyIcon,
  PanelLeftClose as CollapseIcon,
  RadioTower as MonitorIcon,
  Settings2 as EnvironmentIcon,
  ShieldCheck as PolicyIcon,
  X as CloseIcon,
} from "@lucide/vue";
import { useRoute } from "vue-router";
import {
  MANAGEMENT_NAVIGATION,
  isManagementNavigationItemActive,
  type ManagementNavigationItem,
} from "@/lib/managementNavigation";

const props = defineProps<{
  collapsed: boolean;
  mobileOpen: boolean;
  username: string;
  logoutDisabledReason: string;
}>();

const emit = defineEmits<{
  (event: "close-mobile"): void;
  (event: "toggle-collapsed"): void;
  (event: "logout"): void;
}>();

const route = useRoute();
const sidebarElement = ref<HTMLElement | null>(null);
const navElement = ref<HTMLElement | null>(null);
const accountOpen = ref(false);
const accountOptions = computed<DropdownOption[]>(() => [
  { key: "logout", label: "Log out", disabled: Boolean(props.logoutDisabledReason), icon: () => h(LogoutIcon, { "aria-hidden": "true", size: 15 }) },
]);

function selectAccountAction(key: string) {
  if (key === "logout" && !props.logoutDisabledReason) emit("logout");
}

const icons: Record<string, Component> = {
  overview: OverviewIcon,
  monitor: MonitorIcon,
  proxy: ProxyIcon,
  agents: AgentIcon,
  "traffic-policy": PolicyIcon,
  templates: TemplateIcon,
  tls: TlsIcon,
  environments: EnvironmentIcon,
  "api-tokens": TokenIcon,
  "management-tls": TlsIcon,
  "server-updates": DownloadIcon,
};

function itemIcon(item: ManagementNavigationItem): Component {
  return icons[item.key] ?? ActivityIcon;
}

function isActive(item: ManagementNavigationItem): boolean {
  return isManagementNavigationItemActive(item, route.path);
}

/**
 * Arrow keys move between visible links without replacing normal Tab navigation.
 */
function handleNavKeydown(event: KeyboardEvent) {
  if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) return;
  const links = Array.from(
    navElement.value?.querySelectorAll<HTMLAnchorElement>("a[href]") ?? [],
  ).filter((link) => link.getClientRects().length > 0);
  if (links.length === 0) return;
  const currentIndex = links.findIndex((link) => link === document.activeElement);
  if (currentIndex < 0) return;
  event.preventDefault();
  let nextIndex = currentIndex;
  if (event.key === "ArrowDown") nextIndex = (currentIndex + 1) % links.length;
  else if (event.key === "ArrowUp") nextIndex = (currentIndex - 1 + links.length) % links.length;
  else if (event.key === "Home") nextIndex = 0;
  else nextIndex = links.length - 1;
  links[nextIndex]?.focus();
}

function trapMobileFocus(event: KeyboardEvent) {
  if (!props.mobileOpen || event.key !== "Tab" || !sidebarElement.value) return;
  const focusable = Array.from(sidebarElement.value.querySelectorAll<HTMLElement>(
    'a[href], button:not([disabled]), input, [tabindex]:not([tabindex="-1"])',
  )).filter((element) => element.getClientRects().length > 0 && !element.hasAttribute("inert"));
  const first = focusable[0];
  const last = focusable.at(-1);
  if (!first || !last) return;
  if (event.shiftKey && document.activeElement === first) {
    event.preventDefault();
    last.focus();
  } else if (!event.shiftKey && document.activeElement === last) {
    event.preventDefault();
    first.focus();
  }
}
</script>

<template>
  <aside
    ref="sidebarElement"
    id="management-navigation"
    class="app-sidebar"
    :class="{
      'app-sidebar--collapsed': collapsed,
      'app-sidebar--mobile-open': mobileOpen,
    }"
    aria-label="Management navigation"
    @keydown="trapMobileFocus"
  >
    <div class="app-sidebar__brand-row">
      <router-link to="/overview" class="app-sidebar__brand" aria-label="p2pstream overview" @click="emit('close-mobile')">
        <span class="app-brand__mark" aria-hidden="true"><span class="app-brand__diamond" /></span>
        <span class="app-sidebar__brand-name">p2pstream</span>
      </router-link>
      <button type="button" class="app-sidebar__mobile-close" aria-label="Close navigation" @click="emit('close-mobile')">
        <CloseIcon aria-hidden="true" />
      </button>
      <button type="button" class="app-sidebar__collapse" aria-label="Collapse navigation" title="Collapse navigation" @click="emit('toggle-collapsed')">
        <CollapseIcon aria-hidden="true" />
      </button>
    </div>

    <div v-if="$slots.environment" class="app-sidebar__scope">
      <slot name="environment" />
    </div>

    <nav ref="navElement" class="app-sidebar__nav" aria-label="Primary" @keydown="handleNavKeydown">
      <section v-for="group in MANAGEMENT_NAVIGATION" :key="group.key" class="app-sidebar__group" :aria-label="group.label">
        <h2 class="app-sidebar__group-label">{{ group.label }}</h2>
        <ul class="app-sidebar__list">
          <li v-for="item in group.items" :key="item.key" class="app-sidebar__item">
            <router-link
              :to="item.path"
              class="app-sidebar__link"
              :class="{ 'app-sidebar__link--active': isActive(item) }"
              :aria-current="isActive(item) ? (route.path === item.path ? 'page' : 'location') : undefined"
              :aria-label="item.label"
              :title="item.label"
              @click="emit('close-mobile')"
            >
              <component :is="itemIcon(item)" class="app-sidebar__icon" aria-hidden="true" />
              <span class="app-sidebar__label">{{ item.label }}</span>
            </router-link>
          </li>
        </ul>
      </section>
    </nav>

    <div class="app-sidebar__footer">
      <NDropdown trigger="click" placement="top-start" :z-index="70" :options="accountOptions" @select="selectAccountAction" @update:show="accountOpen = $event">
        <button
          type="button"
          class="app-sidebar__operator"
          :aria-label="`Account menu for ${username}`"
          :aria-expanded="accountOpen"
          aria-haspopup="menu"
          :title="username"
        >
          <span class="app-sidebar__avatar" aria-hidden="true">{{ username.slice(0, 1).toUpperCase() }}</span>
          <bdi class="app-sidebar__operator-name">{{ username }}</bdi>
          <AccountIcon class="app-sidebar__operator-icon" aria-hidden="true" />
        </button>
      </NDropdown>
    </div>
  </aside>
</template>
