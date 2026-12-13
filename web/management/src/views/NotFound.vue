<script setup lang="ts">
import { RouterLink } from "vue-router";
import { NButton } from "naive-ui";
import PageHeader from "@/components/kit/PageHeader.vue";
</script>

<template>
  <PageHeader title="Page not found">
    <template #actions>
      <div class="not-found-actions">
        <RouterLink to="/overview" custom>
          <template #default="{ navigate }">
            <NButton type="primary" size="small" @click="navigate">Go to overview</NButton>
          </template>
        </RouterLink>
        <RouterLink to="/monitor/traffic" custom>
          <template #default="{ navigate }">
            <NButton quaternary size="small" @click="navigate">Open monitor</NButton>
          </template>
        </RouterLink>
      </div>
    </template>
  </PageHeader>
</template>

<style scoped>
.not-found-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 0.5rem;
}
</style>
