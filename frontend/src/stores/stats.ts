import { defineStore } from 'pinia'
import { ref } from 'vue'

import type { Connection } from '../api/client'
import { api } from '../api/instance'
import type { CampaignStats } from '../api/types'

/** Live delivery results of every approved campaign, by campaign ID. */
export const useStatsStore = defineStore('stats', () => {
  const byCampaign = ref<Record<number, CampaignStats>>({})
  const connection = ref<Connection>('connecting')
  /** False until the first results arrive, so that "unknown" is not shown as 0. */
  const loaded = ref(false)

  function start() {
    api().watchStats({
      onConnection: (value) => (connection.value = value),
      onStats: (stats) => {
        loaded.value = true
        for (const item of stats) byCampaign.value[item.campaign_id] = item
      },
    })
  }

  return { byCampaign, connection, loaded, start }
})
