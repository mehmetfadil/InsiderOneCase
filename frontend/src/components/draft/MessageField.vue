<script setup lang="ts">
import { computed, useId } from 'vue'

import type { LengthCheck } from '../../api/types'
import { hasVariables, longestCount, overLimit, personalize } from '../../domain/personalize'
import GrowingTextarea from '../ui/GrowingTextarea.vue'
import OverLimitList from './OverLimitList.vue'

const props = defineProps<{
  label: string
  editable: boolean
  /** Text is still arriving. */
  writing: boolean
  /** Takes no line breaks. */
  singleLine?: boolean
  /** The most characters allowed after personalization. */
  limit?: number
  check?: LengthCheck
}>()
const text = defineModel<string>({ required: true })

const id = useId()
const count = computed(() => longestCount(text.value, props.check?.longest ?? null))
const personalized = computed(() => hasVariables(text.value))
const tooLong = computed(() =>
  props.limit ? overLimit(text.value, props.check?.over_limit ?? [], props.limit) : [],
)
</script>

<template>
  <div class="field">
    <div class="head">
      <component :is="editable ? 'label' : 'p'" :for="editable ? id : undefined" class="label">
        {{ label }}
      </component>
      <p v-if="limit && check" :id="`${id}-count`" class="count" :class="{ over: count > limit }">
        {{ count }} of {{ limit }} characters{{ personalized ? ' for the longest name' : '' }}
      </p>
    </div>
    <div v-if="editable" class="input">
      <GrowingTextarea
        :id="id"
        v-model="text"
        :single-line="singleLine"
        :aria-describedby="limit ? `${id}-count` : undefined"
        :aria-invalid="tooLong.length > 0"
      />
    </div>
    <p v-else class="text">{{ text }}<span v-if="writing" class="caret" /></p>

    <OverLimitList v-if="limit && tooLong.length" :people="tooLong" :limit="limit" />
    <details v-else-if="personalized && check?.longest">
      <summary>Preview for {{ check.longest.first_name }} {{ check.longest.last_name }}</summary>
      <p class="preview">{{ personalize(text, check.longest) }}</p>
    </details>
  </div>
</template>

<style scoped>
.field {
  display: grid;
  gap: 6px;
}

.head {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 0 12px;
  font-size: 13px;
}

.label {
  font-weight: 600;
}

.count {
  color: var(--ink-soft);
  font-variant-numeric: tabular-nums;
}

.count.over {
  color: var(--danger-ink);
  font-weight: 600;
}

.input {
  padding: 10px 12px;
  border: 1px solid var(--border);
  border-radius: 10px;
  background: var(--page);
  font-size: 15px;
}

.input:hover {
  border-color: var(--border-strong);
}

.input:focus-within {
  border-color: var(--accent);
  box-shadow: 0 0 0 1px var(--accent);
}

.text {
  min-height: 1.5em;
  font-size: 15px;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.caret {
  display: inline-block;
  width: 8px;
  height: 1em;
  margin-left: 2px;
  border-radius: 2px;
  background: var(--accent);
  vertical-align: -2px;
}

details {
  color: var(--ink-soft);
  font-size: 13px;
}

summary {
  width: fit-content;
  cursor: pointer;
}

.preview {
  padding-top: 6px;
  color: var(--ink);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
</style>
