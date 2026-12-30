<script setup lang="ts">
import { computed } from 'vue'

import type { ContentChecks, MessageTexts, TextField } from '../../api/types'
import { EMAIL_SUBJECT_LIMIT, SMS_LIMIT } from '../../domain/personalize'
import MessageField from './MessageField.vue'

export type DraftState = 'writing' | 'editable' | 'paused' | 'replaced' | 'approved'

const props = defineProps<{
  texts: MessageTexts
  checks: ContentChecks | null
  state: DraftState
  saveState?: string
}>()
const emit = defineEmits<{ edit: [field: TextField, value: string] }>()

const LABELS: Record<DraftState, string> = {
  writing: 'Draft, still being written',
  editable: 'Draft',
  paused: 'Draft, waiting for new messages',
  replaced: 'Older draft, read-only',
  approved: 'Approved messages, locked',
}

const editable = computed(() => props.state === 'editable')
/** A field appears when its first text arrives. */
const started = (field: TextField) => props.state !== 'writing' || props.texts[field] !== ''
/** Texts arrive in this order, so the last started one is being written. */
const current = computed(() =>
  props.state === 'writing'
    ? (['email_body', 'email_subject', 'sms'] as TextField[]).find((field) => props.texts[field])
    : undefined,
)

const warnings = computed(() =>
  (props.checks?.changed_values ?? []).map(({ channel, brief_value, text_value }) => {
    const text = channel === 'sms' ? 'SMS' : 'email'
    if (brief_value === null) return `The ${text} says ${text_value}, which is not in the brief.`
    if (text_value === null) return `The ${text} no longer says ${brief_value}, as in the brief.`
    return `The brief says ${brief_value}, but the ${text} says ${text_value}.`
  }),
)
</script>

<template>
  <section class="card" :class="state" :aria-label="LABELS[state]">
    <header>
      <h3>{{ LABELS[state] }}</h3>
      <p v-if="editable" role="status">{{ saveState }}</p>
    </header>
    <div class="fields">
      <MessageField
        v-if="started('sms')"
        label="SMS"
        :model-value="texts.sms"
        :editable="editable"
        :writing="current === 'sms'"
        :limit="SMS_LIMIT"
        :check="checks?.sms"
        @update:model-value="emit('edit', 'sms', $event)"
      />
      <MessageField
        v-if="started('email_subject')"
        label="Email subject"
        single-line
        :model-value="texts.email_subject"
        :editable="editable"
        :writing="current === 'email_subject'"
        :limit="EMAIL_SUBJECT_LIMIT"
        :check="checks?.email_subject"
        @update:model-value="emit('edit', 'email_subject', $event)"
      />
      <MessageField
        v-if="started('email_body')"
        label="Email body"
        :model-value="texts.email_body"
        :editable="editable"
        :writing="current === 'email_body'"
        @update:model-value="emit('edit', 'email_body', $event)"
      />
      <ul v-if="warnings.length && state !== 'replaced'" class="warnings">
        <li v-for="warning in warnings" :key="warning">{{ warning }}</li>
      </ul>
    </div>
    <slot />
  </section>
</template>

<style scoped>
.card {
  border: 1px solid var(--border);
  border-radius: 16px;
  background: var(--surface);
}

.replaced {
  background: transparent;
}

.replaced .fields {
  color: var(--ink-soft);
}

header {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 0 12px;
  padding: 12px 18px;
  border-bottom: 1px solid var(--border);
  font-size: 14px;
}

h3 {
  font-size: inherit;
  font-weight: 600;
}

header p {
  color: var(--ink-soft);
}

.fields {
  display: grid;
  gap: 18px;
  padding: 16px 18px 18px;
}

.warnings {
  padding: 10px 14px;
  border-radius: 10px;
  background: var(--warning-bg);
  color: var(--warning-ink);
  font-size: 14px;
}
</style>
