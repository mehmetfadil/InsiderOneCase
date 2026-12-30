<script setup lang="ts">
import { ref } from 'vue'

import { useCampaignStore } from '../../stores/campaigns'
import AppMark from '../ui/AppMark.vue'
import NoticeBox from '../ui/NoticeBox.vue'
import ChatInput from './ChatInput.vue'

defineProps<{ examples: { label: string; brief: string }[] }>()
const emit = defineEmits<{ created: [id: number] }>()

const store = useCampaignStore()
const brief = ref('')

async function submit() {
  const id = await store.create(brief.value)
  if (id !== null) emit('created', id)
}
</script>

<template>
  <div class="new">
    <h1><AppMark />What are we sending today?</h1>
    <ChatInput
      v-model="brief"
      large
      label="Campaign brief"
      placeholder="Describe who should get it, the offer and the tone"
      :busy="store.busy"
      @submit="submit"
    />
    <NoticeBox v-if="store.actionError" tone="danger" role="alert">
      <p>{{ store.actionError }}</p>
    </NoticeBox>
    <div v-if="examples.length" class="examples">
      <button
        v-for="example in examples"
        :key="example.label"
        class="button"
        type="button"
        @click="brief = example.brief"
      >
        {{ example.label }}
      </button>
    </div>
  </div>
</template>

<style scoped>
.new {
  display: grid;
  align-content: center;
  gap: 18px;
  width: min(100%, 712px);
  min-height: 100%;
  margin: auto;
  padding: 72px 20px 14vh;
}

h1 {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 14px;
  margin-bottom: 14px;
  font-family: var(--serif);
  font-size: clamp(27px, 5vw, 40px);
  font-weight: 380;
  letter-spacing: -0.015em;
  line-height: 1.2;
}

h1 svg {
  width: 34px;
  height: 34px;
}

.examples {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 8px;
}

.examples .button {
  color: var(--ink-soft);
  font-weight: 400;
}
</style>
