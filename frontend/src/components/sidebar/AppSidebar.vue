<script setup lang="ts">
import { useCampaignStore } from '../../stores/campaigns'
import AppIcon from '../ui/AppIcon.vue'
import CampaignItem from './CampaignItem.vue'

defineProps<{ expanded: boolean }>()
defineEmits<{ toggle: []; newCampaign: [] }>()

const store = useCampaignStore()
</script>

<template>
  <nav class="sidebar" :class="{ expanded }" aria-label="Campaigns">
    <div class="top">
      <button
        class="icon-button"
        type="button"
        :aria-expanded="expanded"
        :title="expanded ? 'Close sidebar' : 'Open sidebar'"
        @click="$emit('toggle')"
      >
        <AppIcon name="sidebar" />
        <span class="visually-hidden">{{ expanded ? 'Close sidebar' : 'Open sidebar' }}</span>
      </button>
      <p v-if="expanded" class="name">Smart Campaign Composer</p>
    </div>

    <button class="new" type="button" title="New campaign" @click="$emit('newCampaign')">
      <span class="plus"><AppIcon name="plus" :size="16" /></span>
      <span :class="{ 'visually-hidden': !expanded }">New campaign</span>
    </button>

    <div v-if="expanded" class="list">
      <h2>Campaigns</h2>
      <ul v-if="store.summaries?.length">
        <CampaignItem
          v-for="campaign in store.summaries"
          :key="campaign.id"
          :campaign="campaign"
          :open="campaign.id === store.openId"
        />
      </ul>
      <p v-else-if="store.summaries" class="note">
        No campaigns yet. Write a brief to start the first one.
      </p>
      <p v-else-if="store.connection === 'reconnecting'" class="note">
        The campaigns cannot be loaded. Trying again…
      </p>
      <p v-else class="note">Loading campaigns…</p>
    </div>
  </nav>
</template>

<style scoped>
.sidebar {
  display: flex;
  flex-direction: column;
  width: 52px;
  height: 100%;
  border-right: 1px solid var(--border);
  background: var(--page);
}

.sidebar.expanded {
  width: 296px;
  background: var(--sidebar);
}

.top {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 8px 7px;
}

.name {
  overflow: hidden;
  font-family: var(--serif);
  font-size: 18px;
  font-weight: 520;
  letter-spacing: -0.01em;
  white-space: nowrap;
}

.new {
  display: flex;
  align-items: center;
  gap: 10px;
  margin: 4px 7px 12px;
  padding: 6px;
  border: 0;
  border-radius: 8px;
  background: transparent;
  color: var(--accent);
  font-size: 14px;
  font-weight: 500;
  text-align: left;
}

.new:hover {
  background: var(--hover);
}

.plus {
  display: grid;
  flex: none;
  place-items: center;
  width: 24px;
  height: 24px;
  border-radius: 50%;
  background: var(--accent);
  color: var(--on-accent);
}

.list {
  flex: 1;
  min-height: 0;
  padding: 0 7px 16px;
  overflow-y: auto;
}

h2,
.note {
  padding: 4px 10px;
  color: var(--ink-soft);
  font-size: 13px;
  font-weight: 500;
}

.note {
  font-weight: 400;
}

ul {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 2px;
}
</style>
