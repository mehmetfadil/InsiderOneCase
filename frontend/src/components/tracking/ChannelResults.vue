<script setup lang="ts">
import { computed } from 'vue'

import type { ChannelStats, ReasonCount } from '../../api/types'
import { formatNumber, reasonLabel } from '../../domain/labels'
import { channelTotals } from '../../domain/stats'

const props = defineProps<{ name: string; targeted: number; stats?: ChannelStats }>()

const totals = computed(() => channelTotals(props.targeted, props.stats))
const done = computed(() => props.targeted - totals.value.waiting)

const PARTS = [
  { key: 'sent', label: 'Sent' },
  { key: 'failed', label: 'Failed' },
  { key: 'skipped', label: 'Skipped' },
  { key: 'waiting', label: 'Waiting' },
] as const

const reasons = computed(() =>
  [
    { title: 'Why failed', items: byCount(props.stats?.failed_reasons) },
    { title: 'Why skipped', items: byCount(props.stats?.skipped_reasons) },
  ].filter(({ items }) => items.length > 0),
)

function byCount(items: ReasonCount[] = []) {
  return items.toSorted((a, b) => b.count - a.count)
}
</script>

<template>
  <section class="channel" :aria-label="`${name} results`">
    <header>
      <h4>{{ name }}</h4>
      <p>{{ formatNumber(done) }} of {{ formatNumber(targeted) }} done</p>
    </header>
    <!-- The numbers below say the same in text. -->
    <div class="bar" aria-hidden="true">
      <template v-for="{ key, label } in PARTS" :key="key">
        <span
          v-if="totals[key] > 0"
          :class="key"
          :style="{ flexGrow: totals[key] }"
          :title="`${label}: ${formatNumber(totals[key])}`"
        />
      </template>
    </div>
    <dl class="numbers">
      <div>
        <dt>Targeted</dt>
        <dd>{{ formatNumber(targeted) }}</dd>
      </div>
      <div v-for="{ key, label } in PARTS" :key="key">
        <dt><span class="swatch" :class="key" />{{ label }}</dt>
        <dd>{{ formatNumber(totals[key]) }}</dd>
      </div>
    </dl>
    <div v-if="reasons.length" class="reasons">
      <div v-for="{ title, items } in reasons" :key="title">
        <h5>{{ title }}</h5>
        <ul>
          <li v-for="{ reason, count } in items" :key="reason">
            <span>{{ reasonLabel(reason) }}</span>
            <span class="count">{{ formatNumber(count) }}</span>
          </li>
        </ul>
      </div>
    </div>
  </section>
</template>

<style scoped>
.channel {
  display: grid;
  gap: 12px;
}

header {
  display: flex;
  justify-content: space-between;
  gap: 12px;
  font-size: 14px;
}

h4,
h5 {
  margin: 0;
  font-size: inherit;
  font-weight: 600;
}

header p {
  color: var(--ink-soft);
  font-variant-numeric: tabular-nums;
}

.bar {
  display: flex;
  gap: 2px;
  height: 8px;
  border-radius: 4px;
  overflow: hidden;
}

.bar span {
  flex: 0 1 0;
  /* A few failures among thousands stay visible. */
  min-width: 3px;
}

.sent {
  background: var(--sent);
}

.failed {
  background: var(--failed);
}

.skipped {
  background: var(--skipped);
}

.waiting {
  background: var(--waiting);
}

.numbers {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(84px, 1fr));
  gap: 10px;
}

dt {
  display: flex;
  align-items: center;
  gap: 6px;
  color: var(--ink-soft);
  font-size: 13px;
}

.swatch {
  width: 8px;
  height: 8px;
  border-radius: 2px;
}

dd {
  font-size: 20px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}

.reasons {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(230px, 1fr));
  gap: 12px 24px;
  font-size: 13px;
}

.reasons li {
  display: flex;
  justify-content: space-between;
  gap: 12px;
  color: var(--ink-soft);
}

.count {
  color: var(--ink);
  font-variant-numeric: tabular-nums;
}
</style>
