<script setup lang="ts">
import { computed, ref } from 'vue'

import { formatNumber, plural } from '../../domain/labels'
import type { FilledText } from '../../domain/personalize'

const PAGE = 20

const props = defineProps<{ people: FilledText[]; limit: number }>()

const shown = ref(PAGE)
const visible = computed(() => props.people.slice(0, shown.value))
</script>

<template>
  <div class="over">
    <p class="title">
      Too long for {{ plural(people.length, 'person', 'people') }}. Approval is blocked until it fits
      everyone.
    </p>
    <!-- Focusable, so that the keyboard can scroll it. -->
    <ul tabindex="0" aria-label="People over the limit">
      <li v-for="{ recipient, text, count } in visible" :key="recipient.user_id">
        <p class="person">
          <span>{{ recipient.first_name }} {{ recipient.last_name }}</span>
          <span>{{ formatNumber(count) }} of {{ limit }}</span>
        </p>
        <p class="text">{{ text }}</p>
      </li>
    </ul>
    <button v-if="shown < people.length" class="button" type="button" @click="shown += PAGE">
      Show more ({{ formatNumber(people.length - shown) }} left)
    </button>
  </div>
</template>

<style scoped>
.over {
  display: grid;
  gap: 8px;
  justify-items: start;
  padding: 12px 14px;
  border-radius: 10px;
  background: var(--danger-bg);
  font-size: 13px;
}

.title {
  color: var(--danger-ink);
  font-weight: 600;
}

ul {
  display: grid;
  gap: 10px;
  width: 100%;
  max-height: 260px;
  overflow-y: auto;
}

.person {
  display: flex;
  justify-content: space-between;
  gap: 12px;
  font-weight: 600;
}

.person span:last-child {
  flex: none;
  font-variant-numeric: tabular-nums;
}

.text {
  overflow-wrap: anywhere;
}
</style>
