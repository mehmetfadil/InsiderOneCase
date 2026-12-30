import { defineStore } from 'pinia'
import { computed, ref } from 'vue'

import { ApiError, type Connection, type Unsubscribe } from '../api/client'
import { api } from '../api/instance'
import type {
  Campaign,
  CampaignSummary,
  ErrorCode,
  MessageTexts,
  TextField,
} from '../api/types'
import { approvalBlockers } from '../domain/approval'
import {
  applyDelta,
  canCancel,
  currentDraft,
  isNewer,
  lastTurn,
  mergeSummary,
  newestFirst,
  sameTexts,
  textsOf,
} from '../domain/campaign'

const SAVE_DELAY_MS = 600

/** After these errors the backend has a newer campaign than the one on screen. */
const CHANGED: ErrorCode[] = ['stale_version', 'locked', 'approval_blocked', 'audience_grew']

/** The campaign list, the open campaign and the marketer's unsaved edits. */
export const useCampaignStore = defineStore('campaigns', () => {
  /** Null until the first list arrives. */
  const summaries = ref<CampaignSummary[] | null>(null)
  const connection = ref<Connection>('connecting')
  /** The backend has no API key and uses its mock LLM. */
  const mockAi = ref(false)

  const openId = ref<number | null>(null)
  const campaign = ref<Campaign | null>(null)
  const loadError = ref<ApiError | null>(null)
  /** The last action that failed. */
  const actionError = ref<string | null>(null)
  /** An action other than saving is running. */
  const busy = ref(false)

  /** Texts that are not saved yet, or null. */
  const edits = ref<MessageTexts | null>(null)
  const saveError = ref<string | null>(null)

  const draft = computed(() => (campaign.value ? currentDraft(campaign.value) : null))
  const texts = computed(() => edits.value ?? draft.value?.content ?? null)
  const blockers = computed(() =>
    campaign.value && texts.value
      ? approvalBlockers(campaign.value, texts.value, edits.value !== null)
      : [],
  )
  const hasManualEdits = computed(
    () => edits.value !== null || draft.value?.content?.edited === true,
  )

  let stopWatching: Unsubscribe | undefined
  let saveTimer: ReturnType<typeof setTimeout> | undefined
  let saving: Promise<boolean> | undefined
  let openRequest = 0

  function receive(next: Campaign, source: 'answer' | 'stream') {
    if (next.id !== openId.value || !isNewer(campaign.value, next, source)) return
    const previousDraft = draft.value?.id
    campaign.value = next
    loadError.value = null
    // Edits belong to one draft. They end with it, and with approval.
    if (draft.value?.id !== previousDraft || next.status === 'approved') discardEdits()
  }

  function discardEdits() {
    clearTimeout(saveTimer)
    edits.value = null
    saveError.value = null
  }

  function watch(id: number | null) {
    stopWatching?.()
    stopWatching = api().watchCampaigns(id, {
      onConnection: (value) => (connection.value = value),
      onCampaigns: ({ campaigns, mock_ai }) => {
        summaries.value = newestFirst(campaigns)
        mockAi.value = mock_ai
      },
      onSummary: (summary) => (summaries.value = mergeSummary(summaries.value ?? [], summary)),
      onCampaign: (value) => receive(value, 'stream'),
      onContentDelta: (delta) => campaign.value && applyDelta(campaign.value, delta),
    })
  }

  /** Shows a campaign, or with null the start of a new one. */
  async function open(id: number | null) {
    const request = ++openRequest
    if (stopWatching && id === openId.value) return
    const title = campaign.value?.title
    const lostEdits = edits.value !== null && !(await flush())
    if (request !== openRequest) return
    openId.value = id
    campaign.value = null
    loadError.value = null
    actionError.value = lostEdits ? `Your last changes to “${title}” were not saved.` : null
    discardEdits()
    watch(id)
    if (id !== null) await load(id)
  }

  async function load(id: number) {
    loadError.value = null
    try {
      receive(await api().getCampaign(id), 'answer')
    } catch (error) {
      if (id === openId.value && !campaign.value) loadError.value = asApiError(error)
    }
  }

  /** Runs one action at a time and shows its error. Returns whether it worked. */
  async function act(action: () => Promise<Campaign>): Promise<boolean> {
    if (busy.value) return false
    busy.value = true
    actionError.value = null
    const id = openId.value
    try {
      receive(await action(), 'answer')
      return true
    } catch (error) {
      const { code, message } = asApiError(error)
      if (id !== openId.value) return false
      actionError.value =
        code === 'stale_version'
          ? 'This campaign changed somewhere else. Check the latest version and try again.'
          : message
      if (id !== null && CHANGED.includes(code)) await load(id)
      return false
    } finally {
      busy.value = false
    }
  }

  /** Returns the new campaign's ID, or null if it was not created. */
  async function create(brief: string): Promise<number | null> {
    let id: number | null = null
    await act(async () => {
      const created = await api().createCampaign(brief)
      id = created.id
      return created
    })
    return id
  }

  /** Saves the edits first, because the backend starts from the saved texts. */
  function actOnSaved(action: (current: Campaign) => Promise<Campaign>): Promise<boolean> {
    return act(async () => {
      if (!(await flush())) throw new ApiError('internal', 'Your changes are not saved yet.')
      if (!campaign.value) throw new ApiError('internal', 'No campaign is open.')
      return action(campaign.value)
    })
  }

  const sendMessage = (message: string) =>
    actOnSaved(({ id, version }) => api().sendMessage(id, version, message))

  const approve = () => actOnSaved(({ id, version }) => api().approve(id, version))

  /** Replaces the draft, so unsaved edits are dropped. The marketer confirmed that before. */
  function regenerate(brief: string): Promise<boolean> {
    return act(async () => {
      clearTimeout(saveTimer)
      await saving
      if (!campaign.value) throw new ApiError('internal', 'No campaign is open.')
      return api().regenerate(campaign.value.id, campaign.value.version, brief)
    })
  }

  const retry = () =>
    act(() => {
      if (openId.value === null) throw new ApiError('internal', 'No campaign is open.')
      return api().retry(openId.value)
    })

  /** Cancels the running follow-up, so that the draft before it can be used again. */
  const cancel = () =>
    act(async () => {
      if (!campaign.value) throw new ApiError('internal', 'No campaign is open.')
      const { id, version } = campaign.value
      const turnId = lastTurn(campaign.value)?.id
      try {
        return await api().cancel(id, version)
      } catch (error) {
        if (asApiError(error).code !== 'stale_version') throw error
        // A retry that just started or failed also changes the version. Cancel that one too.
        const latest = await api().getCampaign(id)
        if (!canCancel(latest) || lastTurn(latest)?.id !== turnId) throw error
        return api().cancel(id, latest.version)
      }
    })

  function edit(field: TextField, value: string) {
    if (!texts.value || !draft.value?.content) return
    const next = { ...textsOf(texts.value), [field]: value }
    clearTimeout(saveTimer)
    // A running save may store something else, so only an idle editor can be back to "saved".
    if (!saving && sameTexts(next, draft.value.content)) return discardEdits()
    edits.value = next
    saveTimer = setTimeout(() => void flush(), SAVE_DELAY_MS)
  }

  /** Saves until nothing is unsaved. Returns false if saving failed; the edits then stay. */
  function flush(): Promise<boolean> {
    clearTimeout(saveTimer)
    saving ??= saveAll().finally(() => (saving = undefined))
    return saving
  }

  async function saveAll(): Promise<boolean> {
    let conflicts = 0
    while (edits.value && campaign.value) {
      const target = campaign.value
      const sent = edits.value
      saveError.value = null
      try {
        const saved = await api().saveContent(target.id, target.version, sent)
        receive(saved, 'answer')
        if (edits.value === sent) edits.value = null
      } catch (error) {
        const { code, message } = asApiError(error)
        if (code === 'stale_version' && conflicts === 0) {
          // Try once more on the latest version, unless its draft is another one.
          conflicts += 1
          await load(target.id)
          continue
        }
        saveError.value = message
        return false
      }
    }
    return true
  }

  return {
    summaries,
    connection,
    mockAi,
    openId,
    campaign,
    loadError,
    actionError,
    busy,
    draft,
    texts,
    edits,
    saveError,
    blockers,
    hasManualEdits,
    open,
    load,
    create,
    sendMessage,
    regenerate,
    retry,
    cancel,
    approve,
    edit,
    flush,
  }
})

function asApiError(error: unknown): ApiError {
  return error instanceof ApiError
    ? error
    : new ApiError('internal', 'Something went wrong. Try again.')
}
