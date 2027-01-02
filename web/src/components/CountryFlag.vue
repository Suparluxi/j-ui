<script setup lang="ts">
import { computed } from "vue";
import { resolveCountryFlag } from "../countries";

const props = defineProps<{ code?: string }>();

const normalized = computed(() => (props.code || "").trim().toUpperCase());
const flag = computed(() => resolveCountryFlag(normalized.value));
</script>

<template>
  <span
    class="country-flag"
    role="img"
    :aria-label="normalized ? `${normalized} flag` : 'unknown flag'"
    :data-flag-fallback="flag.isFallback ? 'true' : undefined"
  >
    <svg
      :viewBox="flag.viewBox"
      preserveAspectRatio="xMidYMid slice"
      aria-hidden="true"
      focusable="false"
      v-html="flag.body"
    ></svg>
  </span>
</template>

<style scoped>
.country-flag {
  display: inline-flex;
  flex: 0 0 auto;
  width: 18px;
  height: 12px;
  overflow: hidden;
  border-radius: 2px;
  box-shadow: 0 0 0 1px rgba(15, 23, 42, 0.14);
  background: #e8ecf2;
}
:global(html[data-theme="dark"]) .country-flag {
  box-shadow: 0 0 0 1px rgba(255, 255, 255, 0.16);
  background: #1e2433;
}
.country-flag svg { display: block; width: 100%; height: 100%; }
</style>
