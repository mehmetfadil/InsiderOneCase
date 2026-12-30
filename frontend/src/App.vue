<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'

import CampaignChat from './components/chat/CampaignChat.vue'
import NewCampaign from './components/chat/NewCampaign.vue'
import AppSidebar from './components/sidebar/AppSidebar.vue'
import AppIcon from './components/ui/AppIcon.vue'
import DemoBadge from './components/ui/DemoBadge.vue'
import NoticeBox from './components/ui/NoticeBox.vue'
import { useRoute } from './composables/useRoute'
import { useDemo } from './demo'
import { useCampaignStore } from './stores/campaigns'
import { useStatsStore } from './stores/stats'

const NARROW = '(max-width: 800px)'

const store = useCampaignStore()
const demo = useDemo()
const { campaignId, go } = useRoute()

useStatsStore().start()
watch(campaignId, (id) => void store.open(id), { immediate: true })

const title = computed(() => (campaignId.value === null ? '' : (store.campaign?.title ?? '')))
watch(title, (value) => {
  document.title = value ? `${value} | Smart Campaign Composer` : 'Smart Campaign Composer'
})

const narrow = matchMedia(NARROW)
const isNarrow = ref(narrow.matches)
const sidebarOpen = ref(!narrow.matches)

function onWidthChange() {
  isNarrow.value = narrow.matches
  sidebarOpen.value = !narrow.matches
}

/** On a narrow screen the sidebar covers the page, so it closes after a choice. */
function closeCover() {
  if (isNarrow.value) sidebarOpen.value = false
}
watch(campaignId, closeCover)

function newCampaign() {
  go(null)
  closeCover()
}

function onKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape') closeCover()
}

function onBeforeUnload(event: BeforeUnloadEvent) {
  if (store.edits) event.preventDefault()
}

onMounted(() => {
  narrow.addEventListener('change', onWidthChange)
  addEventListener('keydown', onKeydown)
  addEventListener('beforeunload', onBeforeUnload)
})
onUnmounted(() => {
  narrow.removeEventListener('change', onWidthChange)
  removeEventListener('keydown', onKeydown)
  removeEventListener('beforeunload', onBeforeUnload)
})
</script>

<template>
  <div class="app" :class="{ narrow: isNarrow }">
    <AppSidebar
      v-if="!isNarrow || sidebarOpen"
      class="side"
      :expanded="sidebarOpen"
      @toggle="sidebarOpen = !sidebarOpen"
      @new-campaign="newCampaign"
    />
    <div v-if="isNarrow && sidebarOpen" class="scrim" @click="closeCover" />

    <div class="page" :inert="isNarrow && sidebarOpen">
      <header>
        <button
          v-if="isNarrow"
          class="icon-button"
          type="button"
          aria-label="Open sidebar"
          @click="sidebarOpen = true"
        >
          <AppIcon name="sidebar" />
        </button>
        <!-- The chat has the same text as its heading. -->
        <p class="title" aria-hidden="true">{{ title }}</p>
        <p v-if="store.connection === 'reconnecting'" class="offline" role="status">
          Connection lost, reconnecting…
        </p>
        <p v-if="store.mockAi" class="mock-ai">Mock AI: no API key set</p>
        <DemoBadge v-if="demo" @online="demo.setOnline" />
      </header>

      <main>
        <!-- openId follows the URL only after pending edits are saved. -->
        <NewCampaign
          v-if="store.openId === null"
          :examples="demo?.briefs ?? []"
          @created="go"
        />
        <CampaignChat
          v-else-if="store.campaign"
          :key="store.campaign.id"
          :campaign="store.campaign"
          @new-campaign="newCampaign"
        />
        <div v-else class="center">
          <NoticeBox
            v-if="store.loadError"
            tone="danger"
            role="alert"
            title="This campaign could not be opened"
          >
            <p>{{ store.loadError.message }}</p>
            <template #actions>
              <button
                v-if="store.loadError.code !== 'not_found'"
                class="button"
                type="button"
                @click="store.load(store.openId)"
              >
                Try again
              </button>
              <button class="button" type="button" @click="newCampaign">New campaign</button>
            </template>
          </NoticeBox>
          <p v-else role="status">Opening the campaign…</p>
        </div>
      </main>
    </div>
  </div>
</template>

<style scoped>
.app {
  display: flex;
  height: 100dvh;
  overflow: hidden;
}

.side {
  flex: none;
}

.narrow .side {
  position: fixed;
  z-index: 4;
  inset: 0 auto 0 0;
  max-width: 88vw;
}

.scrim {
  position: fixed;
  z-index: 3;
  inset: 0;
  background: rgb(20 20 19 / 40%);
}

.page {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-width: 0;
}

header {
  display: flex;
  flex: none;
  align-items: center;
  gap: 10px;
  min-height: 52px;
  padding: 8px 14px;
}

.title {
  flex: 1;
  overflow: hidden;
  font-size: 14px;
  font-weight: 500;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.offline {
  color: var(--warning-ink);
  font-size: 13px;
}

.mock-ai {
  flex: none;
  color: var(--ink-soft);
  font-size: 13px;
}

main {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
}

.center {
  display: grid;
  place-content: center;
  height: 100%;
  padding: 20px;
  color: var(--ink-soft);
}

.center .notice {
  color: var(--ink);
}
</style>
