import {
  DirectDestinationPolicy_Mode as Mode,
  type DirectDestinationPolicy,
} from "@/gen/proto/p2pstream/v1/management_pb";
import { isValidIpOrCidr } from "./publicVisitorIdentityForm";

export const MAX_DESTINATION_NETWORKS = 256;

export type DestinationPolicyForm = {
  mode: Mode;
  networks: string;
};

export function destinationPolicyForm(policy?: DirectDestinationPolicy): DestinationPolicyForm {
  return {
    mode: policy?.mode ?? Mode.UNRESTRICTED,
    networks: policy?.allowedNetworks.join("\n") ?? "",
  };
}

export function destinationPolicyPayload(form: DestinationPolicyForm) {
  return {
    mode: form.mode,
    allowedNetworks: form.mode === Mode.ALLOWLIST
      ? form.networks.split("\n").map((line) => line.trim()).filter(Boolean)
      : [],
  };
}

export function destinationPolicyError(form: DestinationPolicyForm): string {
  if (form.mode !== Mode.ALLOWLIST) return "";
  const { allowedNetworks } = destinationPolicyPayload(form);
  if (!allowedNetworks.length) return "Add at least one allowed IP address or CIDR range.";
  if (allowedNetworks.length > MAX_DESTINATION_NETWORKS) {
    return `Enter at most ${MAX_DESTINATION_NETWORKS} allowed IP addresses or CIDR ranges.`;
  }
  if (!allowedNetworks.every(isValidIpOrCidr)) return "Enter one valid IPv4 or IPv6 address or CIDR range per line.";
  return "";
}
