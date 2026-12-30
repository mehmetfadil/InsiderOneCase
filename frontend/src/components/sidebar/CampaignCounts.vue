<script setup lang="ts">
import { computed } from 'vue'

import { formatNumber } from '../../domain/labels'
import type { Totals } from '../../domain/stats'
import { useStatsStore } from '../../stores/stats'

/** `totals` is null while the campaigns are not loaded. */
const props = defineProps<{ totals: Totals | null }>()

const stats = useStatsStore()

const counts = computed(() => {
  // Without tracking, only the target is known. A dash is not a zero.
  const show = (value: number | undefined, known = stats.loaded) =>
    known && value !== undefined ? formatNumber(value) : '–'
  return [
    { label: 'Targeted', value: show(props.totals?.targeted, true) },
    { label: 'Sent', value: show(props.totals?.sent) },
    { label: 'Failed', value: show(props.totals?.failed) },
    { label: 'Skipped', value: show(props.totals?.skipped) },
  ]
})
</script>

<template>
  <dl>
    <div v-for="{ label, value } in counts" :key="label">
      <dt>{{ label }}</dt>
      <dd>{{ value }}</dd>
    </div>
  </dl>
</template>

<style scoped>
dl {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
}

/* The number stands above its label. */
div {
  display: flex;
  flex-direction: column-reverse;
}

dt {
  color: var(--ink-soft);
  font-size: 12px;
}

dd {
  font-size: 13px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}
</style>
