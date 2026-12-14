import { create } from "@bufbuild/protobuf";
import { expect, test } from "bun:test";
import { ServerUpdatesResponseSchema } from "../gen/proto/p2pstream/v1/management_pb";
import { useServerUpdateRequests } from "./useServerUpdateRequests";

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>(done => { resolve = done; });
  return { promise, resolve };
}

test("confirmation supersedes a poll and sends the displayed revision once", async () => {
  const pending = deferred<string>();
  const dialog = deferred<boolean>();
  const sent: string[] = [];
  let revision = "7";
  const { run, loading } = useServerUpdateRequests(async payload => {
    sent.push([payload.action, payload.target, payload.revision].join("/"));
    return create(ServerUpdatesResponseSchema, {
      revision: payload.action === "status" ? await pending.promise : "9",
    });
  }, response => { revision = response.revision; }, error => { throw error; }, () => true);

  const poll = run({ action: "status" }, { poll: true });
  expect(loading.value).toBe(false);
  const restore = run({ action: "restore", target: "backup", revision }, { confirm: () => dialog.promise });
  expect(loading.value).toBe(true);
  await run({ action: "status" }, { poll: true });
  pending.resolve("8");
  await poll;
  expect(revision).toBe("7");
  dialog.resolve(true);
  await restore;
  expect(sent).toEqual(["status//", "restore/backup/7"]);
  expect(revision).toBe("9");
  expect(loading.value).toBe(false);
});

test("cancel and environment changes prevent dispatch and a late poll cannot undo a save", async () => {
  const pending = deferred<string>();
  let local = true;
  const received: string[] = [];
  const sent: string[] = [];
  const { run } = useServerUpdateRequests(async payload => {
    sent.push(payload.action ?? "");
    return create(ServerUpdatesResponseSchema, {
      revision: payload.action === "status" ? await pending.promise : "2",
    });
  }, response => { received.push(response.revision); }, error => { throw error; }, () => local);
  await run({ action: "install" }, { confirm: async () => false });
  await run({ action: "restore" }, { confirm: async () => { local = false; return true; } });
  local = true;
  const poll = run({ action: "status" }, { poll: true });
  await run({ action: "save" });
  pending.resolve("1");
  await poll;
  expect(sent).toEqual(["status", "save"]);
  expect(received).toEqual(["2"]);
});
