<script setup lang="ts">
import { computed } from 'vue'

import type { MessageTexts, TextField, Turn } from '../../api/types'
import DraftCard, { type DraftState } from '../draft/DraftCard.vue'
import AppMark from '../ui/AppMark.vue'
import NoticeBox from '../ui/NoticeBox.vue'
import ProblemNotice from './ProblemNotice.vue'
import RetryNotice from './RetryNotice.vue'
import SegmentSummary from './SegmentSummary.vue'

const props = defineProps<{
  turn: Turn
  /** The last message of the chat. */
  last: boolean
  draftState: DraftState
  /** The marketer's version of the texts, for the draft that can be edited. */
  texts: MessageTexts | null
  saveState: string
  /** The brief of this message is the current one and can be changed. */
  canEditBrief: boolean
  /** This message is a follow-up in progress. */
  canCancel: boolean
  busy: boolean
}>()
defineEmits<{
  retry: []
  cancel: []
  editBrief: []
  newCampaign: []
  edit: [field: TextField, value: string]
}>()

const working = computed(() => props.turn.status === 'generating')
const progress = computed(() => {
  if (!working.value) return null
  if (props.turn.kind === 'brief' && !props.turn.segment) return 'Finding the audience…'
  return props.turn.content ? null : 'Writing the messages…'
})
</script>

<template>
  <article class="message">
    <AppMark class="mark" :working="working" />
    <div class="content">
      <h2 class="visually-hidden">Answer</h2>
      <NoticeBox v-if="turn.ignored_parts.length" tone="info" title="Part of your message was ignored">
        <p>Only the part about the campaign was used. This was left out:</p>
        <ul>
          <li v-for="part in turn.ignored_parts" :key="part">“{{ part }}”</li>
        </ul>
      </NoticeBox>
      <NoticeBox v-if="turn.audience_change_refused" tone="info" title="The audience stays the same">
        <p>
          A message here can change only the SMS and email texts. For other people, start a new
          campaign.
        </p>
        <template v-if="last" #actions>
          <button class="button" type="button" @click="$emit('newCampaign')">New campaign</button>
        </template>
      </NoticeBox>
      <SegmentSummary v-if="turn.segment" :segment="turn.segment" />
      <DraftCard
        v-if="turn.content"
        :texts="texts ?? turn.content"
        :checks="turn.checks"
        :state="draftState"
        :save-state="saveState"
        @edit="(field, value) => $emit('edit', field, value)"
      >
        <slot name="approval" />
      </DraftCard>
      <p v-if="progress" class="progress">{{ progress }}</p>
      <RetryNotice v-if="turn.retry" :retry="turn.retry" :busy="busy" @retry="$emit('retry')" />
      <button
        v-if="canCancel"
        class="button cancel"
        type="button"
        :disabled="busy"
        @click="$emit('cancel')"
      >
        Cancel this change
      </button>
      <p v-if="turn.status === 'cancelled'" class="progress">
        Cancelled. The draft before this message was kept.
      </p>
      <ProblemNotice
        v-if="turn.problem"
        :problem="turn.problem"
        :turn-kind="turn.kind"
        :actionable="last"
        :can-edit-brief="canEditBrief"
        :busy="busy"
        @retry="$emit('retry')"
        @edit-brief="$emit('editBrief')"
      />
    </div>
  </article>
</template>

<style scoped>
.message {
  display: flex;
  gap: 14px;
}

.mark {
  margin-top: 2px;
}

.content {
  display: grid;
  flex: 1;
  gap: 16px;
  min-width: 0;
}

.cancel {
  justify-self: start;
}

.progress {
  color: var(--ink-soft);
  font-family: var(--serif);
  font-size: 17px;
  line-height: 1.6;
}

@media (max-width: 640px) {
  .message {
    flex-direction: column;
    gap: 8px;
  }

  .content {
    width: 100%;
  }
}
</style>
