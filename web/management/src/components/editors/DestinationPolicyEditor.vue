<script setup lang="ts">
import { NInput } from "naive-ui";
import AccessibleSelect from "@/components/ui/AccessibleSelect.vue";
import { DirectDestinationPolicy_Mode as Mode } from "@/gen/proto/p2pstream/v1/management_pb";
import { MAX_DESTINATION_NETWORKS, type DestinationPolicyForm } from "@/lib/destinationPolicy";

defineProps<{ destination: string }>();
const form = defineModel<DestinationPolicyForm>({ required: true });
const options = [
  { label: "Unrestricted (default)", value: Mode.UNRESTRICTED },
  { label: "Public IP addresses only", value: Mode.PUBLIC_ONLY },
  { label: "Allow specific IPs and networks", value: Mode.ALLOWLIST },
];
</script>

<template>
  <div class="layout-grid space-sm">
    <div class="layout-grid space-xs">
      <span class="copy-xs weight-medium muted-text">Destination policy</span>
      <AccessibleSelect
        v-model:value="form.mode"
        :accessible-label="`${destination} destination policy`"
        :options="options"
        size="small"
      />
    </div>
    <label v-if="form.mode === Mode.ALLOWLIST" class="layout-grid space-xs copy-xs weight-medium muted-text">
      Allowed IP addresses and CIDR ranges
      <NInput
        v-model:value="form.networks"
        type="textarea"
        class="mono-text"
        size="small"
        :autosize="{ minRows: 3, maxRows: 8 }"
        :placeholder="'10.0.0.8\n192.168.10.0/24\nfd00::1'"
        :input-props="{ 'aria-label': `${destination} allowed IP addresses and CIDR ranges`, spellcheck: false }"
      />
      <span class="weight-normal line-normal">
        Enter up to {{ MAX_DESTINATION_NETWORKS }} entries, one per line. Saved addresses appear as CIDR ranges.
      </span>
    </label>
    <p class="copy-xs line-normal muted-text">
      <template v-if="form.mode === Mode.UNRESTRICTED">
        DNS can resolve to any address, including private and loopback addresses.
      </template>
      <template v-else>
        Each new connection checks the resolved IP and bypasses system proxies.
        DNS changes work within the selected policy.
      </template>
    </p>
  </div>
</template>
