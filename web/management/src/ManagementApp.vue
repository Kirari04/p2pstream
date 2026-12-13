<script setup lang="ts">
import { Menu as MenuIcon, PanelLeftOpen as ExpandIcon, RefreshCw as RefreshIcon, Search as SearchIcon } from "@lucide/vue";
import { NAlert, NButton, NCard, NForm, NFormItem, NInput, NModal, NSkeleton, useMessage, useNotification } from "naive-ui";
import { computed, nextTick, onBeforeUnmount, onMounted, provide, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import DisabledHint from "@/components/DisabledHint.vue";
import AppSidebar from "@/components/shell/AppSidebar.vue";
import CommandPalette from "@/components/shell/CommandPalette.vue";
import EnvironmentSwitcher from "@/components/shell/EnvironmentSwitcher.vue";
import ThemeToggle from "@/components/ui/ThemeToggle.vue";
import {
  type ManagementActionOptions,
  dashboardKey,
  environmentsKey,
  isBusyKey,
  logoutKey,
  managementClientKey,
  publicProxyConfigKey,
  reloadEnvironmentsKey,
  runManagementActionKey,
  selectedEnvironmentBlockedKey,
  selectedEnvironmentIdKey,
  selectedEnvironmentLabelKey,
  setProxyRunningKey,
} from "@/composables/managementContextKeys";
import { useDashboardRefresh } from "@/composables/useDashboardRefresh";
import { useManagementSession } from "@/composables/useManagementSession";
import { useThemeMode } from "@/composables/useThemeMode";
import { navigationCommandItems, navigationCommandPath, type CommandPaletteItem } from "@/lib/commandPalette";
import { BUSY_REASON } from "@/lib/disabledReasons";
import { messageFromError } from "@/lib/errors";
import { managementBreadcrumbsForPath, managementRouteLabel } from "@/lib/managementNavigation";

const message = useMessage();
const notification = useNotification();
const route = useRoute();
const router = useRouter();
const { themeMode, setThemeMode } = useThemeMode();
const commandShortcut = /Mac|iPhone|iPad|iPod/.test(navigator.platform) ? "⌘ K" : "Ctrl K";

const session = useManagementSession();
const {
  setupState,
  currentUser,
  setupForm,
  loginForm,
  isLoading,
  isBusy,
  isLogoutConfirmOpen,
  error,
  requestLogout,
  cancelLogout,
} = session;
const dashboardRefresh = useDashboardRefresh({ currentUser, error, isBusy, isLoading });
const {
  dashboard,
  publicProxyConfig,
  environments,
  selectedEnvironmentId,
  selectedEnvironmentLabel,
  selectedEnvironmentBlocked,
  environmentSelectOptions,
  managementClient,
  isRefreshing,
  loadEnvironments,
  loadDashboard,
  loadAuthenticatedData,
  clearDashboardState,
  clearAuthenticatedData,
  stopAutoRefresh,
} = dashboardRefresh;

const sidebarStorageKey = "p2pstream:management-sidebar-collapsed";
const sidebarCollapsed = ref(loadSidebarPreference());
const mobileNavigationOpen = ref(false);
const commandPaletteOpen = ref(false);
const mobileMenuButton = ref<HTMLButtonElement | null>(null);
const expandSidebarButton = ref<HTMLButtonElement | null>(null);
const mainContent = ref<HTMLElement | null>(null);
const showNavigation = computed(() => Boolean(currentUser.value) && !isLoading.value && !setupState.value?.setupRequired);
const pageLabel = computed(() => managementRouteLabel(route.path));
const breadcrumbs = computed(() => managementBreadcrumbsForPath(route.path).filter((crumb) => crumb.path));
let desktopNavigationQuery: MediaQueryList | undefined;

function closeNavigationAtDesktop(event: MediaQueryListEvent | MediaQueryList) {
  if (event.matches) mobileNavigationOpen.value = false;
}

const releaseChannel = computed(() => {
  const configured = import.meta.env.VITE_RELEASE_CHANNEL?.trim().toLowerCase();
  return configured || dashboard.value?.status?.releaseChannel?.trim().toLowerCase() || "development";
});
const releaseReference = computed(() =>
  import.meta.env.VITE_RELEASE_REF?.trim() || dashboard.value?.status?.version?.trim() || "unversioned",
);
const showStagingIdentity = computed(() => releaseChannel.value === "staging");

const refreshDisabledReason = computed(() => {
  if (isRefreshing.value) return "Dashboard refresh is already running.";
  if (isBusy.value) return BUSY_REASON;
  return "";
});
const busyDisabledReason = computed(() => isBusy.value ? BUSY_REASON : "");
const canShowRouteContent = computed(() =>
  Boolean(dashboard.value) || route.path.startsWith("/settings") || route.name === "not-found",
);

function loadSidebarPreference(): boolean {
  try {
    return window.localStorage.getItem(sidebarStorageKey) === "true";
  } catch {
    return false;
  }
}

function toggleSidebar() {
  sidebarCollapsed.value = !sidebarCollapsed.value;
}

async function toggleSidebarFromControl() {
  toggleSidebar();
  await nextTick();
  const nextControl = sidebarCollapsed.value
    ? expandSidebarButton.value
    : document.querySelector<HTMLButtonElement>("#management-navigation .app-sidebar__collapse");
  nextControl?.focus();
}

async function openMobileNavigation() {
  mobileNavigationOpen.value = true;
  await nextTick();
  document.querySelector<HTMLElement>("#management-navigation a")?.focus();
}

async function closeMobileNavigation() {
  const wasOpen = mobileNavigationOpen.value;
  mobileNavigationOpen.value = false;
  if (wasOpen) {
    await nextTick();
    mobileMenuButton.value?.focus();
  }
}

async function logoutFromSidebar() {
  await closeMobileNavigation();
  requestLogout();
}

// Provide state to views
provide(dashboardKey, computed(() => dashboard.value));
provide(publicProxyConfigKey, computed(() => publicProxyConfig.value));
provide(isBusyKey, computed(() => isBusy.value));
provide(managementClientKey, managementClient);
provide(environmentsKey, computed(() => environments.value));
provide(selectedEnvironmentIdKey, computed(() => selectedEnvironmentId.value));
provide(selectedEnvironmentLabelKey, selectedEnvironmentLabel);
provide(selectedEnvironmentBlockedKey, selectedEnvironmentBlocked);
provide(reloadEnvironmentsKey, loadEnvironments);

async function bootstrap() {
  isLoading.value = true;
  error.value = null;
  stopAutoRefresh();

  try {
    const sessionState = await session.bootstrapSession();
    if (sessionState !== "authenticated") {
      clearDashboardState();
      return;
    }

    await loadAuthenticatedData();
  } catch (err) {
    error.value = messageFromError(err);
  } finally {
    isLoading.value = false;
  }
}

async function submitSetup() {
  await session.submitSetup(loadAuthenticatedData);
}

async function submitLogin() {
  await session.submitLogin(loadAuthenticatedData);
}

async function confirmLogout() {
  await session.confirmLogout(clearAuthenticatedData);
}

async function setProxyRunning(shouldRun: boolean) {
  await runManagementAction(async () => {
    if (shouldRun) {
      await managementClient.startProxy({});
    } else {
      await managementClient.stopProxy({});
    }
  });
}

async function runManagementAction(action: () => Promise<void>, successMessage?: string, options?: ManagementActionOptions): Promise<boolean> {
  isBusy.value = true;
  error.value = null;
  try {
    try {
      await action();
    } catch (actionError) {
      // Refresh even after a failed mutation because refresh endpoints persist
      // their attempt/error status before returning the failure.
      await loadDashboard();
      throw actionError;
    }
    // The mutation has already succeeded. A failed authoritative read-back
    // must not be reported as a failed mutation because retrying could create
    // duplicate resources or repeat an expensive operation.
    try {
      await loadDashboard({ propagateError: true });
    } catch (refreshError) {
      const refreshMessage = messageFromError(refreshError);
      error.value = refreshMessage;
      notification.warning({
        title: "Change saved; refresh failed",
        content: "The change was accepted, but the latest configuration could not be loaded. Refresh before retrying.",
        duration: 7000,
      });
      return true;
    }
    if (successMessage) {
      message.success(successMessage);
    }
    return true;
  } catch (err) {
    if (options?.onError) {
      options.onError(err);
      return false;
    }
    error.value = messageFromError(err);
    notification.error({
      title: "Operation failed",
      content: messageFromError(err),
      duration: 5000,
    });
    return false;
  } finally {
    isBusy.value = false;
  }
}

provide(setProxyRunningKey, setProxyRunning);
provide(runManagementActionKey, runManagementAction);
provide(logoutKey, requestLogout);

// Command palette ------------------------------------------------------------

const commandItems = computed<CommandPaletteItem[]>(() => {
  const items: CommandPaletteItem[] = [...navigationCommandItems(route.path)];

  for (const option of environmentSelectOptions.value) {
    items.push({
      id: `environment:${option.value}`,
      title: option.label,
      group: "Switch environment",
      keywords: ["environment", "scope", "switch"],
      current: option.value === selectedEnvironmentId.value,
      disabled: option.disabled,
      disabledReason: option.disabled ? "Environment is disabled or not trusted." : undefined,
    });
  }

  const themes = [
    { mode: "system", title: "Use system theme" },
    { mode: "light", title: "Use light theme" },
    { mode: "dark", title: "Use dark theme" },
  ] as const;
  for (const theme of themes) {
    items.push({
      id: `theme:${theme.mode}`,
      title: theme.title,
      group: "Appearance",
      keywords: ["theme", "appearance", "color", theme.mode],
      current: themeMode.value === theme.mode,
    });
  }

  items.push({
    id: "action:refresh",
    title: "Refresh dashboard and proxy configuration",
    group: "Actions",
    keywords: ["reload", "refresh", "data"],
    disabled: Boolean(refreshDisabledReason.value),
    disabledReason: refreshDisabledReason.value || undefined,
  });
  items.push({
    id: "action:toggle-sidebar",
    title: sidebarCollapsed.value ? "Expand navigation" : "Collapse navigation",
    group: "Actions",
    keywords: ["sidebar", "navigation", "collapse", "expand"],
  });
  items.push({
    id: "action:logout",
    title: "Log out…",
    group: "Session",
    keywords: ["logout", "sign out", "session"],
    disabled: isBusy.value,
    disabledReason: isBusy.value ? BUSY_REASON : undefined,
  });

  return items;
});

function runCommand(item: CommandPaletteItem) {
  const path = navigationCommandPath(item.id);
  if (path) {
    void router.push(path);
    return;
  }
  if (item.id.startsWith("environment:")) {
    selectedEnvironmentId.value = item.id.slice("environment:".length);
    return;
  }
  if (item.id.startsWith("theme:")) {
    setThemeMode(item.id.slice("theme:".length) as "system" | "light" | "dark");
    return;
  }
  switch (item.id) {
    case "action:refresh":
      void loadDashboard();
      break;
    case "action:toggle-sidebar":
      toggleSidebar();
      break;
    case "action:logout":
      requestLogout();
      break;
    default:
      break;
  }
}

function openCommandPalette() {
  if (!showNavigation.value) return;
  mobileNavigationOpen.value = false;
  commandPaletteOpen.value = true;
}

function handleGlobalKeydown(event: KeyboardEvent) {
  if ((event.metaKey || event.ctrlKey) && !event.altKey && event.key.toLowerCase() === "k") {
    if (!showNavigation.value) return;
    event.preventDefault();
    if (commandPaletteOpen.value) {
      commandPaletteOpen.value = false;
    } else {
      openCommandPalette();
    }
  }
}

onMounted(() => {
  desktopNavigationQuery = window.matchMedia("(min-width: 768px)");
  closeNavigationAtDesktop(desktopNavigationQuery);
  desktopNavigationQuery.addEventListener("change", closeNavigationAtDesktop);
  window.addEventListener("keydown", handleGlobalKeydown);
  void bootstrap();
});

onBeforeUnmount(() => {
  desktopNavigationQuery?.removeEventListener("change", closeNavigationAtDesktop);
  window.removeEventListener("keydown", handleGlobalKeydown);
});

watch(sidebarCollapsed, (collapsed) => {
  try {
    window.localStorage.setItem(sidebarStorageKey, collapsed ? "true" : "false");
  } catch {
    // Storage is optional; keep the in-memory navigation preference.
  }
});

watch(() => route.fullPath, async () => {
  mobileNavigationOpen.value = false;
  await nextTick();
  mainContent.value?.focus({ preventScroll: true });
});

</script>

<template>
  <div
    class="app-shell"
    :class="{ 'app-shell--authenticated': showNavigation, 'app-shell--sidebar-collapsed': sidebarCollapsed }"
    @keydown.esc.capture="closeMobileNavigation"
  >
    <a href="#management-main" class="skip-link" :tabindex="mobileNavigationOpen ? -1 : undefined">Skip to main content</a>
    <AppSidebar
      v-if="showNavigation"
      :collapsed="sidebarCollapsed"
      :mobile-open="mobileNavigationOpen"
      :username="currentUser?.username || 'Administrator'"
      :logout-disabled-reason="busyDisabledReason"
      @close-mobile="closeMobileNavigation"
      @toggle-collapsed="toggleSidebarFromControl"
      @logout="logoutFromSidebar"
    >
      <template #environment>
        <EnvironmentSwitcher
          v-model:value="selectedEnvironmentId"
          test-id="environment-select"
          :options="environmentSelectOptions"
          :selected-label="selectedEnvironmentLabel"
          :blocked-reason="selectedEnvironmentBlocked"
        />
      </template>
    </AppSidebar>

    <div
      v-if="showNavigation && mobileNavigationOpen"
      class="app-sidebar-backdrop"
      aria-hidden="true"
      @click="closeMobileNavigation"
    />

    <div class="app-workspace" :inert="mobileNavigationOpen || undefined">
      <header class="app-header">
        <div class="app-header__bar">
          <div v-if="showNavigation" class="app-header__context">
            <button
              ref="mobileMenuButton"
              type="button"
              class="app-header__menu"
              aria-label="Open navigation"
              aria-controls="management-navigation"
              :aria-expanded="mobileNavigationOpen"
              @click="openMobileNavigation"
            >
              <MenuIcon aria-hidden="true" />
            </button>
            <button ref="expandSidebarButton" type="button" class="app-header__expand" aria-label="Expand navigation" title="Expand navigation" @click="toggleSidebarFromControl">
              <ExpandIcon aria-hidden="true" />
            </button>
            <nav class="app-breadcrumbs" aria-label="Breadcrumb">
              <ol>
                <li v-for="(crumb, index) in breadcrumbs" :key="crumb.key">
                  <router-link v-if="crumb.path && index < breadcrumbs.length - 1" :to="crumb.path">
                    {{ crumb.label }}
                  </router-link>
                  <span v-else :aria-current="index === breadcrumbs.length - 1 ? 'page' : undefined">
                    {{ crumb.label }}
                  </span>
                </li>
              </ol>
            </nav>
            <strong class="app-header__mobile-title">{{ pageLabel }}</strong>
          </div>

          <router-link v-else to="/overview" class="app-brand__group" aria-label="p2pstream home">
            <span class="app-brand__mark" aria-hidden="true"><span class="app-brand__diamond" /></span>
            <span class="app-brand__name">p2pstream</span>
          </router-link>

          <div class="app-header__actions">
            <span
              v-if="showStagingIdentity"
              class="app-release-channel"
              data-testid="release-channel"
              :title="`Staging prerelease ${releaseReference}`"
            >
              <span class="app-release-channel__signal" aria-hidden="true" />
              Staging
              <code>{{ releaseReference }}</code>
            </span>
            <EnvironmentSwitcher
              v-if="showNavigation"
              v-model:value="selectedEnvironmentId"
              class="app-header__environment"
              test-id="environment-select-compact"
              compact
              :options="environmentSelectOptions"
              :selected-label="selectedEnvironmentLabel"
              :blocked-reason="selectedEnvironmentBlocked"
            />
            <button
              v-if="showNavigation"
              type="button"
              class="app-command-button"
              data-testid="command-palette-button"
              aria-label="Search pages and actions"
              aria-keyshortcuts="Control+K Meta+K"
              @click="openCommandPalette"
            >
              <SearchIcon aria-hidden="true" />
              <span class="app-command-button__label">Search</span>
              <kbd class="app-command-button__kbd" aria-hidden="true">{{ commandShortcut }}</kbd>
            </button>
            <div class="app-header__tools">
              <ThemeToggle />
              <DisabledHint v-if="currentUser" :disabled="Boolean(refreshDisabledReason)" :reason="refreshDisabledReason">
                <NButton
                  quaternary
                  class="app-header__tool"
                  size="small"
                  :loading="isRefreshing"
                  :disabled="Boolean(refreshDisabledReason)"
                  aria-label="Refresh dashboard and proxy configuration"
                  title="Refresh dashboard and proxy configuration"
                  @click="() => loadDashboard()"
                >
                  <template #icon><RefreshIcon class="icon-sm" /></template>
                </NButton>
              </DisabledHint>
            </div>
          </div>
        </div>
      </header>

      <main id="management-main" ref="mainContent" class="app-main" tabindex="-1">
      <NAlert v-if="error" type="error" class="margin-bottom-xl" :bordered="false">
        {{ error }}
      </NAlert>
      <NAlert v-if="selectedEnvironmentBlocked" type="warning" class="margin-bottom-xl" :bordered="false">
        {{ selectedEnvironmentBlocked }}
      </NAlert>

      <div v-if="isLoading" class="management-loading" role="status">
        <span class="visually-hidden">Loading management</span>
        <NSkeleton aria-hidden="true" text width="10rem" height="1.125rem" />
      </div>

      <div v-else-if="setupState?.setupRequired && setupState.setupAvailable" class="auth-panel">
        <NCard size="small">
          <h1>Setup Admin</h1>
          <p>Create the first administrator for this p2pstream instance.</p>
          <NForm :model="setupForm" @submit.prevent="submitSetup">
            <NFormItem path="token">
              <template #label><label for="setup-token">Setup token</label></template>
              <NInput v-model:value="setupForm.token" type="password" :input-props="{ id: 'setup-token', autocomplete: 'off' }" placeholder="Paste the server’s setup token" />
            </NFormItem>
            <p>Use the configured setup token or read <code>setup-token</code> in the server configuration directory. Direct loopback setup can omit an unconfigured token.</p>
            <NFormItem path="username">
              <template #label><label for="setup-username">Username</label></template>
              <NInput v-model:value="setupForm.username" :input-props="{ id: 'setup-username', autocomplete: 'username' }" placeholder="Choose an administrator name" />
            </NFormItem>
            <NFormItem path="password">
              <template #label><label for="setup-password">Password</label></template>
              <NInput v-model:value="setupForm.password" type="password" :minlength="12" :input-props="{ id: 'setup-password', autocomplete: 'new-password' }" placeholder="At least 12 characters" />
            </NFormItem>
            <NButton type="primary" attr-type="submit" class="fill-width" :loading="isBusy">
              Create administrator
            </NButton>
          </NForm>
        </NCard>
      </div>

      <div v-else-if="setupState?.setupRequired" class="auth-panel">
        <NCard size="small">
          <h1>Restart required</h1>
          <p class="wrap-anywhere copy-sm line-relaxed muted-text">
            {{ setupState.setupUnavailableReason || "Setup window expired; restart the server to retry setup." }}
          </p>
        </NCard>
      </div>

      <div v-else-if="!currentUser" class="auth-panel">
        <NCard size="small">
          <h1>Log in</h1>
          <NForm :model="loginForm" @submit.prevent="submitLogin">
            <NFormItem path="username">
              <template #label><label for="login-username">Username</label></template>
              <NInput v-model:value="loginForm.username" :input-props="{ id: 'login-username', autocomplete: 'username' }" placeholder="Administrator username" />
            </NFormItem>
            <NFormItem path="password">
              <template #label><label for="login-password">Password</label></template>
              <NInput v-model:value="loginForm.password" type="password" :input-props="{ id: 'login-password', autocomplete: 'current-password' }" placeholder="Password" />
            </NFormItem>
            <NButton type="primary" attr-type="submit" class="fill-width" :loading="isBusy">
              Log in
            </NButton>
          </NForm>
        </NCard>
      </div>

        <router-view v-else-if="canShowRouteContent"></router-view>
      </main>
    </div>

    <CommandPalette
      v-model:show="commandPaletteOpen"
      :items="commandItems"
      @run="runCommand"
    />

    <NModal
      :show="isLogoutConfirmOpen && Boolean(currentUser)"
      :mask-closable="!isBusy"
      @update:show="(show) => { if (!show) cancelLogout(); }"
    >
      <NCard
        class="logout-card"
        :bordered="false"
        role="dialog"
        aria-modal="true"
        aria-labelledby="logout-confirm-title"
        aria-describedby="logout-confirm-description"
      >
        <div class="margin-bottom-xl">
          <div class="margin-bottom-md inline-row round-full framed frame-standard pad-x-smd pad-y-xs copy-xs weight-semibold muted-text">
            Session
          </div>
          <h2 id="logout-confirm-title" class="margin-bottom-sm copy-xl weight-semibold letter-normal base-text">
            Log out of p2pstream?
          </h2>
          <p id="logout-confirm-description" class="copy-sm line-relaxed muted-text">
            Your current session will end and dashboard data will be cleared from this browser view.
          </p>
        </div>

        <div class="layout-row layout-column-reverse space-md mq-sm-row mq-sm-end">
          <DisabledHint :disabled="Boolean(busyDisabledReason)" :reason="busyDisabledReason">
            <NButton
              secondary
              :disabled="Boolean(busyDisabledReason)"
              @click="cancelLogout"
            >
              Stay logged in
            </NButton>
          </DisabledHint>
          <DisabledHint :disabled="Boolean(busyDisabledReason)" :reason="busyDisabledReason">
            <NButton
              type="error"
              :loading="isBusy"
              :disabled="Boolean(busyDisabledReason)"
              @click="confirmLogout"
            >
              Log out
            </NButton>
          </DisabledHint>
        </div>
      </NCard>
    </NModal>
  </div>
</template>

<style scoped>
.auth-panel {
  width: min(100%, 24rem);
  margin: clamp(1rem, 8vh, 5rem) auto 0;
}

.auth-panel h1 {
  margin: 0 0 1rem;
  color: var(--app-text);
  font-size: 1.1875rem;
  font-weight: 600;
  letter-spacing: -0.015em;
}

.auth-panel p {
  margin: -0.5rem 0 0.875rem;
  color: var(--app-text-muted);
  font-size: 0.8125rem;
}

.management-loading {
  padding-block: 0.25rem;
}
</style>
