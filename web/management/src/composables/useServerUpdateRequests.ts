import { ref } from "vue";
import type { MessageInitShape } from "@bufbuild/protobuf";
import type { ServerUpdatesRequestSchema, ServerUpdatesResponse } from "@/gen/proto/p2pstream/v1/management_pb";

type Request = MessageInitShape<typeof ServerUpdatesRequestSchema>;

export function useServerUpdateRequests(
  send: (payload: Request) => Promise<ServerUpdatesResponse>,
  receive: (response: ServerUpdatesResponse, action: string) => void,
  fail: (error: unknown) => void,
  isLocal: () => boolean,
) {
  const loading = ref(false);
  let polling = false;
  let generation = 0;

  async function run(payload: Request, options: { poll?: boolean; confirm?: () => Promise<boolean> } = {}) {
    if (!isLocal() || loading.value || (options.poll && polling)) return;
    // A user action supersedes a pending poll, including while its dialog
    // is open. Keep the target and revision the administrator actually saw.
    const current = ++generation;
    if (options.poll) polling = true;
    else loading.value = true;
    try {
      if (options.confirm && !(await options.confirm())) return;
      if (!isLocal()) return;
      const response = await send(payload);
      if (current === generation && isLocal()) receive(response, payload.action ?? "status");
    } catch (error) {
      if (current === generation && isLocal()) fail(error);
    } finally {
      if (options.poll) polling = false;
      else loading.value = false;
    }
  }

  return { loading, run };
}
