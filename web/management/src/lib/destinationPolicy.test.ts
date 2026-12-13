import { describe, expect, test } from "bun:test";
import { create } from "@bufbuild/protobuf";
import {
  DirectDestinationPolicy_Mode as Mode,
  DirectDestinationPolicySchema,
} from "@/gen/proto/p2pstream/v1/management_pb";
import { destinationPolicyError, destinationPolicyForm, destinationPolicyPayload } from "./destinationPolicy";

describe("destination policy editors", () => {
  test("default to unrestricted and omit stale networks when switching modes", () => {
    const form = destinationPolicyForm();
    expect(form.mode).toBe(Mode.UNRESTRICTED);
    form.networks = "127.0.0.1";
    for (const mode of [Mode.PUBLIC_ONLY, Mode.UNRESTRICTED]) {
      form.mode = mode;
      expect(destinationPolicyPayload(form)).toEqual({ mode, allowedNetworks: [] });
    }
  });

  test("preserve explicit IPs and CIDRs across edits", () => {
    const policy = { mode: Mode.ALLOWLIST, allowedNetworks: ["10.0.0.1", "fd00::/64", "::1", "192.168.10.0/24"] };
    const form = destinationPolicyForm(create(DirectDestinationPolicySchema, policy));
    expect(destinationPolicyError(form)).toBe("");
    expect(destinationPolicyPayload(form)).toEqual(policy);
    form.networks = " 10.1.2.3 \n\n::1\n";
    expect(destinationPolicyPayload(form).allowedNetworks).toEqual(["10.1.2.3", "::1"]);
  });

  test("count at most 256 nonempty entries before deduplication", () => {
    const form = { mode: Mode.ALLOWLIST, networks: "10.0.0.1\n\n".repeat(256) };
    expect(destinationPolicyError(form)).toBe("");
    form.networks += "::1";
    expect(destinationPolicyError(form)).toContain("256");
  });

  test("require at least 96 prefix bits only for IPv4-mapped IPv6 networks", () => {
    for (const networks of ["::ffff:192.0.2.1/90", "0:0:0:0:0:ffff:c000:201/95"]) {
      expect(destinationPolicyError({ mode: Mode.ALLOWLIST, networks })).toBeTruthy();
    }
    for (const networks of ["::ffff:192.0.2.1/96", "::ffff:c000:201/120", "::ffff:192.0.2.1", "fd00::/8", "10.0.0.0/8"]) {
      expect(destinationPolicyError({ mode: Mode.ALLOWLIST, networks })).toBe("");
    }
  });

  test("reject empty lists, hostnames, scoped IPv6 and invalid networks", () => {
    for (const networks of ["  \n", "localhost", "10.0.0.1/33", "::1\nfd00::/129", "fe80::1%eth0"]) {
      expect(destinationPolicyError({ mode: Mode.ALLOWLIST, networks })).toBeTruthy();
    }
  });
});
