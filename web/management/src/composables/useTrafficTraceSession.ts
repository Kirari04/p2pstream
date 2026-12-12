import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch, type ComputedRef } from "vue";
import type { ManagementClient } from "@/api/managementClient";
import { messageFromError } from "@/lib/errors";
import { TRACE_BUSY_REASON } from "@/lib/disabledReasons";
import { TrafficTraceStore, traceStreamRequestForSequence } from "@/lib/trafficTraceStore";
import { emptyTraceRenderStats, type TraceRenderStats, type TraceRequest, type TraceRequestView } from "@/types/trafficTrace";
import { TrafficTraceLevel, type TrafficTraceEvent, type TrafficTraceSettings } from "@/gen/proto/p2pstream/v1/management_pb";

export type TraceSettingsState = "loading" | "ready" | "error" | "blocked";
export type TraceStreamState = "idle" | "connecting" | "live" | "retrying" | "error";

interface TrafficTraceSessionOptions {
  managementClient: ManagementClient;
  selectedEnvironmentId: ComputedRef<string>;
  selectedEnvironmentBlocked: ComputedRef<string>;
}

/**
 * Owns the authoritative trace settings, the server event stream with retry
 * and pause semantics, and the bounded client-side trace store. The Traffic
 * view (and any future monitoring surface) renders from the snapshots this
 * session publishes instead of talking to the stream itself.
 */
export function useTrafficTraceSession({
  managementClient,
  selectedEnvironmentId,
  selectedEnvironmentBlocked,
}: TrafficTraceSessionOptions) {
  const traceSettings = ref<TrafficTraceSettings | null>(null);
  const selectedTraceLevel = ref<TrafficTraceLevel>(TrafficTraceLevel.UNSPECIFIED);
  const traceSettingsState = ref<TraceSettingsState>("loading");
  const isTraceBusy = ref(false);
  const isPaused = ref(false);
  const streamState = ref<TraceStreamState>("idle");
  const streamError = ref("");
  const tableRequests = shallowRef<TraceRequestView[]>([]);
  const diagramRequests = shallowRef<TraceRequest[]>([]);
  const renderStats = shallowRef<TraceRenderStats>(emptyTraceRenderStats());
  const traceSnapshotVersion = ref(0);
  const traceStore = new TrafficTraceStore(applyTraceStoreSnapshot);

  let streamController: AbortController | null = null;
  let retryTimer: number | null = null;
  let retryDelayMs = 1000;
  let traceSettingsLoadVersion = 0;

  const tracingEnabled = computed(() => traceSettings.value?.enabled === true);
  const traceControlsDisabledReason = computed(() => {
    if (selectedEnvironmentBlocked.value) return selectedEnvironmentBlocked.value;
    if (traceSettingsState.value === "loading") return "Loading authoritative trace settings from the server.";
    if (traceSettingsState.value === "error") return "Reload trace settings before changing server tracing.";
    if (isTraceBusy.value) return TRACE_BUSY_REASON;
    return "";
  });
  const pauseDisabledReason = computed(() => {
    if (traceControlsDisabledReason.value) return traceControlsDisabledReason.value;
    return tracingEnabled.value ? "" : "Enable tracing before pausing live updates.";
  });

  async function loadTraceSettings(loadVersion: number) {
    if (selectedEnvironmentBlocked.value) {
      traceSettingsState.value = "blocked";
      return;
    }
    traceSettingsState.value = "loading";
    traceSettings.value = null;
    selectedTraceLevel.value = TrafficTraceLevel.UNSPECIFIED;
    try {
      const resp = await managementClient.getTrafficTraceSettings({});
      if (loadVersion !== traceSettingsLoadVersion) return;
      if (!resp.settings) throw new Error("The server returned no trace settings.");
      applyTraceSettings(resp.settings);
      traceSettingsState.value = "ready";
      if (resp.settings.enabled && !isPaused.value) {
        startTraceStream();
      }
    } catch (err) {
      if (loadVersion !== traceSettingsLoadVersion) return;
      traceSettings.value = null;
      traceSettingsState.value = "error";
      streamError.value = messageFromError(err);
      streamState.value = "error";
    }
  }

  function retryTraceSettings() {
    traceSettingsLoadVersion += 1;
    streamError.value = "";
    void loadTraceSettings(traceSettingsLoadVersion);
  }

  async function setTracingEnabled(enabled: boolean) {
    await updateTraceSettings(enabled, selectedTraceLevel.value);
  }

  async function setTraceLevel(level: TrafficTraceLevel) {
    await updateTraceSettings(tracingEnabled.value, level);
  }

  async function updateTraceSettings(enabled: boolean, level: TrafficTraceLevel) {
    if (traceControlsDisabledReason.value) return;
    isTraceBusy.value = true;
    streamError.value = "";
    try {
      const resp = await managementClient.setTrafficTraceSettings({ enabled, level });
      if (!resp.settings) throw new Error("The server did not confirm the trace settings change.");
      applyTraceSettings(resp.settings);
      traceSettingsState.value = "ready";
      if (resp.settings?.enabled) {
        startTraceStream();
      } else {
        stopTraceStream("idle");
      }
    } catch (err) {
      streamError.value = messageFromError(err);
    } finally {
      isTraceBusy.value = false;
    }
  }

  function applyTraceSettings(settings: TrafficTraceSettings | null) {
    if (!settings) return;
    traceSettings.value = settings;
    selectedTraceLevel.value = settings.level;
    if (!settings.enabled) {
      stopTraceStream("idle");
    }
  }

  function startTraceStream() {
    if (streamController || isPaused.value || traceSettingsState.value !== "ready" || !traceSettings.value?.enabled || selectedEnvironmentBlocked.value) return;
    clearRetryTimer();
    streamController = new AbortController();
    streamState.value = "connecting";
    streamError.value = "";
    void consumeTraceStream(streamController);
  }

  async function consumeTraceStream(controller: AbortController) {
    try {
      const streamRequest = traceStreamRequestForSequence(traceStore.lastSequence);
      const stream = managementClient.streamTrafficTraceEvents(
        streamRequest,
        { signal: controller.signal },
      );
      streamState.value = "live";
      retryDelayMs = 1000;
      for await (const message of stream) {
        if (message.settings) {
          applyTraceSettings(message.settings);
          if (!message.settings.enabled) return;
        }
        if (message.event) {
          mergeTraceEvent(message.event);
        }
      }
      if (!controller.signal.aborted && traceSettings.value?.enabled) {
        scheduleTraceReconnect("Trace stream closed");
      }
    } catch (err) {
      if (controller.signal.aborted) return;
      scheduleTraceReconnect(messageFromError(err));
    } finally {
      if (streamController === controller) {
        streamController = null;
      }
    }
  }

  function scheduleTraceReconnect(message: string) {
    streamError.value = message;
    if (!traceSettings.value?.enabled || isPaused.value) {
      streamState.value = "idle";
      return;
    }
    streamState.value = "retrying";
    clearRetryTimer();
    const delay = retryDelayMs;
    retryDelayMs = Math.min(retryDelayMs * 2, 8000);
    retryTimer = window.setTimeout(() => {
      retryTimer = null;
      startTraceStream();
    }, delay);
  }

  function stopTraceStream(nextState: "idle" | "error" = "idle") {
    clearRetryTimer();
    if (streamController) {
      streamController.abort();
      streamController = null;
    }
    streamState.value = nextState;
  }

  function clearRetryTimer() {
    if (retryTimer !== null) {
      window.clearTimeout(retryTimer);
      retryTimer = null;
    }
  }

  function mergeTraceEvent(event: TrafficTraceEvent) {
    traceStore.enqueue(event);
  }

  function applyTraceStoreSnapshot(snapshot: ReturnType<TrafficTraceStore["snapshot"]>) {
    tableRequests.value = snapshot.tableRows;
    diagramRequests.value = snapshot.diagramRequests;
    renderStats.value = snapshot.stats;
    traceSnapshotVersion.value += 1;
  }

  function togglePause() {
    if (pauseDisabledReason.value) return;
    isPaused.value = !isPaused.value;
    if (isPaused.value) {
      stopTraceStream("idle");
      return;
    }
    startTraceStream();
  }

  function handlePageHide() {
    stopTraceStream("idle");
  }

  onMounted(() => {
    window.addEventListener("pagehide", handlePageHide);
    traceSettingsLoadVersion += 1;
    if (!selectedEnvironmentBlocked.value) {
      void loadTraceSettings(traceSettingsLoadVersion);
    }
  });

  watch([selectedEnvironmentId, selectedEnvironmentBlocked], () => {
    traceSettingsLoadVersion += 1;
    stopTraceStream("idle");
    traceStore.clear();
    traceSettings.value = null;
    selectedTraceLevel.value = TrafficTraceLevel.UNSPECIFIED;
    traceSettingsState.value = selectedEnvironmentBlocked.value ? "blocked" : "loading";
    isPaused.value = false;
    streamError.value = "";
    if (selectedEnvironmentBlocked.value) return;
    void loadTraceSettings(traceSettingsLoadVersion);
  });

  onBeforeUnmount(() => {
    window.removeEventListener("pagehide", handlePageHide);
    stopTraceStream();
    traceStore.clear();
  });

  return {
    traceStore,
    traceSettings,
    selectedTraceLevel,
    traceSettingsState,
    isTraceBusy,
    isPaused,
    streamState,
    streamError,
    tableRequests,
    diagramRequests,
    renderStats,
    traceSnapshotVersion,
    tracingEnabled,
    traceControlsDisabledReason,
    pauseDisabledReason,
    retryTraceSettings,
    setTracingEnabled,
    setTraceLevel,
    togglePause,
  };
}
