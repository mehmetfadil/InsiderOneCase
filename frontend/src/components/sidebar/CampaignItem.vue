<script setup lang="ts">
import { computed } from 'vue'

import type { CampaignSummary } from '../../api/types'
import { useNow } from '../../composables/useNow'
import { countdown, formatNumber, STATUS_LABELS } from '../../domain/labels'
import { summaryTotals } from '../../domain/stats'
import { useStatsStore } from '../../stores/stats'
import AppIcon from '../ui/AppIcon.vue'
import CampaignCounts from './CampaignCounts.vue'

const props = defineProps<{ campaign: CampaignSummary; open: boolean }>()

const stats = useStatsStore()
const now = useNow()

const totals = computed(() => summaryTotals(props.campaign, stats.byCampaign))

const status = computed(() => {
  const { next_attempt_at, status, recipients } = props.campaign
  if (status === 'retrying' && next_attempt_at) {
    const timeLeft = countdown(next_attempt_at, now.value)
    return timeLeft ? `Being retried in ${timeLeft}` : 'Being retried now'
  }
  if (status === 'draft' && recipients) {
    return `${STATUS_LABELS.draft}, ${formatNumber(recipients.sms + recipients.email)} targeted`
  }
  return STATUS_LABELS[status]
})
</script>

<template>
  <li>
    <a
      :href="`#/campaigns/${campaign.id}`"
      :class="{ open }"
      :aria-current="open ? 'page' : undefined"
    >
      <span class="title">{{ campaign.title }}</span>
      <CampaignCounts v-if="totals" :totals="totals" />
      <span v-else class="status" :class="campaign.status">
        <AppIcon v-if="campaign.status === 'retrying'" name="clock" :size="14" />
        <AppIcon v-else-if="campaign.status === 'stopped'" name="alert" :size="14" />
        {{ status }}
      </span>
    </a>
  </li>
</template>

<style scoped>
a {
  display: grid;
  gap: 4px;
  padding: 8px 10px;
  border-radius: 8px;
  color: inherit;
  text-decoration: none;
}

a:hover,
.open {
  background: var(--hover);
}

.title {
  overflow: hidden;
  font-size: 14px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.status {
  display: flex;
  align-items: center;
  gap: 4px;
  color: var(--ink-soft);
  font-size: 12px;
  font-variant-numeric: tabular-nums;
}

.status.retrying,
.status.stopped {
  color: var(--warning-ink);
}
</style>
