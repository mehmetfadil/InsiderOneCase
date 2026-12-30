<script setup lang="ts">
import { computed, nextTick, onMounted, ref, useTemplateRef, watch } from 'vue'

import type { Campaign, Turn } from '../../api/types'
import { canCancel, currentBrief, currentSegment, isWorking } from '../../domain/campaign'
import { STATUS_LABELS } from '../../domain/labels'
import { useCampaignStore } from '../../stores/campaigns'
import type { DraftState } from '../draft/DraftCard.vue'
import ApprovalBar from '../draft/ApprovalBar.vue'
import DeliveryResults from '../tracking/DeliveryResults.vue'
import AppMark from '../ui/AppMark.vue'
import ConfirmDialog from '../ui/ConfirmDialog.vue'
import NoticeBox from '../ui/NoticeBox.vue'
import AssistantMessage from './AssistantMessage.vue'
import ChatInput from './ChatInput.vue'
import UserMessage from './UserMessage.vue'

const props = defineProps<{ campaign: Campaign }>()
defineEmits<{ newCampaign: [] }>()

const store = useCampaignStore()

const working = computed(() => isWorking(props.campaign))
const approved = computed(() => props.campaign.status === 'approved')
const brief = computed(() => currentBrief(props.campaign))
const recipients = computed(() => currentSegment(props.campaign)?.recipients)
const canEditBrief = computed(() => !working.value && !approved.value)

const saveState = computed(() => {
  if (store.saveError) return 'Not saved'
  if (store.edits) return 'Saving…'
  return store.draft?.content?.edited ? 'Changes saved' : ''
})

const inputHint = computed(() => {
  if (approved.value) return 'This campaign is approved and can no longer be changed'
  if (working.value) return 'Wait until the draft is finished'
  return store.draft ? null : 'Edit the brief above to continue'
})

function draftState(turn: Turn): DraftState {
  if (turn.status === 'generating') return 'writing'
  if (turn.id !== store.draft?.id) return 'replaced'
  if (approved.value) return 'approved'
  return working.value ? 'paused' : 'editable'
}

const message = ref('')

/** A new draft replaces edits made by hand, so the marketer confirms it first. */
const pending = ref<(() => void) | null>(null)

function confirmReplace(action: () => void) {
  if (store.hasManualEdits) pending.value = action
  else action()
}

function runPending() {
  pending.value?.()
  pending.value = null
}

function send() {
  confirmReplace(async () => {
    if (await store.sendMessage(message.value)) message.value = ''
  })
}

function regenerate(text: string) {
  confirmReplace(() => void store.regenerate(text))
}

const userMessages = useTemplateRef('userMessages')

function editBrief(index: number) {
  void userMessages.value?.[index]?.edit()
}

// Follows new text, unless the marketer scrolled up.
const FOLLOW_DISTANCE_PX = 120
const scroller = useTemplateRef('scroller')
let following = true

function onScroll() {
  const { scrollHeight, scrollTop, clientHeight } = scroller.value!
  following = scrollHeight - scrollTop - clientHeight < FOLLOW_DISTANCE_PX
}

async function followText() {
  await nextTick()
  if (following) scroller.value?.scrollTo({ top: scroller.value.scrollHeight })
}

/** A finished answer is read from its start: audience and notices first, approval last. */
async function showNewest() {
  if (working.value) return followText()
  await nextTick()
  if (following) scroller.value?.querySelector('[data-newest]')?.scrollIntoView()
}

onMounted(showNewest)
watch(() => [props.campaign.status, props.campaign.turns.length], showNewest)
watch(
  () => {
    if (!working.value) return null
    const { segment, content } = props.campaign.turns.at(-1)!
    return [segment, content?.sms, content?.email_subject, content?.email_body].join()
  },
  (text) => text !== null && void followText(),
)
</script>

<template>
  <div class="chat">
    <div ref="scroller" class="scroller" @scroll.passive="onScroll">
      <div class="messages">
        <h1 class="visually-hidden">{{ campaign.title }}</h1>
        <p class="visually-hidden" role="status">{{ STATUS_LABELS[campaign.status] }}</p>

        <template v-for="(turn, index) in campaign.turns" :key="turn.id">
          <UserMessage
            ref="userMessages"
            :data-newest="!approved && index === campaign.turns.length - 1 ? '' : undefined"
            :text="turn.message"
            :editable="canEditBrief && turn.id === brief?.id"
            @resend="regenerate"
          />
          <AssistantMessage
            :turn="turn"
            :last="index === campaign.turns.length - 1"
            :draft-state="draftState(turn)"
            :texts="turn.id === store.draft?.id ? store.texts : null"
            :save-state="saveState"
            :can-edit-brief="canEditBrief && turn.id === brief?.id"
            :can-cancel="index === campaign.turns.length - 1 && canCancel(campaign)"
            :busy="store.busy"
            @cancel="store.cancel()"
            @retry="store.retry()"
            @edit-brief="editBrief(index)"
            @new-campaign="$emit('newCampaign')"
            @edit="store.edit"
          >
            <template v-if="draftState(turn) === 'editable' && recipients" #approval>
              <NoticeBox v-if="store.saveError" class="save-error" tone="danger" role="alert">
                <p>Your changes are not saved. {{ store.saveError }}</p>
                <template #actions>
                  <button class="button" type="button" @click="store.flush()">Save again</button>
                </template>
              </NoticeBox>
              <ApprovalBar
                :blockers="store.blockers"
                :recipients="recipients"
                :busy="store.busy"
                @approve="store.approve()"
                @regenerate="brief && regenerate(brief.message)"
              />
            </template>
          </AssistantMessage>
        </template>

        <div v-if="approved && recipients" class="delivery" data-newest>
          <AppMark />
          <DeliveryResults :campaign-id="campaign.id" :recipients="recipients" />
        </div>
      </div>
    </div>

    <div class="bottom">
      <NoticeBox v-if="store.actionError" tone="danger" role="alert">
        <p>{{ store.actionError }}</p>
      </NoticeBox>
      <ChatInput
        v-model="message"
        label="Change the messages"
        placeholder="Ask for a change, such as “make the SMS shorter”"
        :disabled-hint="inputHint"
        :busy="store.busy"
        @submit="send"
      />
    </div>

    <ConfirmDialog
      v-if="pending"
      title="Replace your edits?"
      confirm-label="Write a new draft"
      @confirm="runPending"
      @cancel="pending = null"
    >
      <p>
        You changed these messages by hand. A new draft replaces them, and your version cannot be
        approved afterwards.
      </p>
    </ConfirmDialog>
  </div>
</template>

<style scoped>
.chat {
  display: flex;
  flex-direction: column;
  height: 100%;
}

.scroller {
  /* Hidden labels are positioned. They must scroll in here, not make the document longer. */
  position: relative;
  flex: 1;
  min-height: 0;
  overflow-y: auto;
}

.messages,
.bottom {
  width: min(100%, 768px);
  margin: 0 auto;
  padding: 0 20px;
}

.messages {
  display: grid;
  /* Long unbroken text must not widen the column. */
  grid-template-columns: minmax(0, 1fr);
  gap: 28px;
  padding-block: 20px 36px;
}

[data-newest] {
  scroll-margin-top: 20px;
}

.bottom {
  display: grid;
  gap: 10px;
  padding-bottom: 18px;
}

.save-error {
  margin: 0 18px 14px;
}

.delivery {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  gap: 14px;
}

@media (max-width: 640px) {
  .delivery {
    grid-template-columns: minmax(0, 1fr);
    gap: 8px;
  }
}
</style>
