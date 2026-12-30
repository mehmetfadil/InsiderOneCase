<script setup lang="ts">
import { computed } from 'vue'

import type { PerChannel } from '../../api/types'
import { campaignTotals } from '../../domain/stats'
import { useStatsStore } from '../../stores/stats'
import NoticeBox from '../ui/NoticeBox.vue'
import ChannelResults from './ChannelResults.vue'

const props = defineProps<{ campaignId: number; recipients: PerChannel }>()

const store = useStatsStore()
const stats = computed(() => store.byCampaign[props.campaignId])
const finished = computed(() => campaignTotals(props.recipients, stats.value).waiting === 0)
</script>

<template>
  <section class="results" aria-label="Delivery">
    <p class="lead" role="status">
      <template v-if="!store.loaded">Loading the delivery results…</template>
      <template v-else-if="finished">Sending is finished. These are the results.</template>
      <template v-else>Approved. The messages are being sent now.</template>
    </p>
    <NoticeBox v-if="store.connection === 'reconnecting'" tone="warning">
      <p>
        The live results are not reachable. Sending is not affected.
        {{ store.loaded ? 'These are the last known numbers.' : '' }}
      </p>
    </NoticeBox>
    <div v-if="store.loaded" class="card">
      <ChannelResults name="SMS" :targeted="recipients.sms" :stats="stats?.channels.sms" />
      <ChannelResults name="Email" :targeted="recipients.email" :stats="stats?.channels.email" />
    </div>
  </section>
</template>

<style scoped>
.results {
  display: grid;
  gap: 12px;
}

.lead {
  font-family: var(--serif);
  font-size: 17px;
  line-height: 1.6;
}

.card {
  display: grid;
  border: 1px solid var(--border);
  border-radius: 16px;
  background: var(--surface);
}

.card > * {
  padding: 16px 18px 18px;
}

.card > * + * {
  border-top: 1px solid var(--border);
}
</style>
