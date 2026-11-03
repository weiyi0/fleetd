<script setup>
import { computed } from 'vue'
import { level, pct } from '../format.js'

const props = defineProps({ value: Number }) // percent, 0–100
const fraction = computed(() => Math.min(Math.max(props.value ?? 0, 0), 100) / 100)
</script>

<template>
  <span v-if="value != null" class="meter">
    <a-progress :percent="fraction" :status="level(value)" :show-text="false" size="small" style="width: 64px" />
    <span class="num">{{ pct(value) }}</span>
  </span>
  <span v-else class="muted">-</span>
</template>

<style scoped>
.meter { display: inline-flex; align-items: center; gap: 8px; white-space: nowrap; }
.num { min-width: 44px; text-align: right; font-variant-numeric: tabular-nums; }
</style>
