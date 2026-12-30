import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { ApiError, type ApiClient, type CampaignHandlers } from '../api/client'
import { setApi } from '../api/instance'
import { campaign, content, followUp, summary, turn } from '../testing/builders'
import { useCampaignStore } from './campaigns'

let handlers: CampaignHandlers
let fake: { [K in keyof ApiClient]: ReturnType<typeof vi.fn> }

function saved(sms: string, version: number) {
  return campaign({ version, turns: [turn({ content: content({ sms, edited: true }) })] })
}

async function openStore() {
  const store = useCampaignStore()
  await store.open(7)
  return store
}

beforeEach(() => {
  vi.useFakeTimers()
  setActivePinia(createPinia())
  fake = {
    getCampaign: vi.fn(async () => campaign()),
    createCampaign: vi.fn(),
    sendMessage: vi.fn(),
    regenerate: vi.fn(),
    retry: vi.fn(),
    cancel: vi.fn(),
    saveContent: vi.fn(async (_id, version, texts) => saved(texts.sms, version + 1)),
    approve: vi.fn(async (_id, version) =>
      campaign({ status: 'approved', version: version + 1 }),
    ),
    watchCampaigns: vi.fn((_id, value) => {
      handlers = value
      return () => {}
    }),
    watchStats: vi.fn(),
  }
  setApi(fake as unknown as ApiClient)
})

it('saves an edit after a pause and blocks approval until then', async () => {
  const store = await openStore()
  store.edit('sms', 'a')
  store.edit('sms', 'ab')
  expect(store.blockers).toEqual(['Checking your changes…'])
  await vi.runAllTimersAsync()
  expect(fake.saveContent).toHaveBeenCalledOnce()
  expect(store.edits).toBeNull()
  expect(store.texts?.sms).toBe('ab')
  expect(store.blockers).toEqual([])
})

it('keeps what is typed while a save is running, and saves that too', async () => {
  const store = await openStore()
  store.edit('sms', 'first')
  const flushed = store.flush()
  store.edit('sms', 'second')
  expect(await flushed).toBe(true)
  expect(fake.saveContent.mock.calls.map(([, version, texts]) => [version, texts.sms])).toEqual([
    [3, 'first'],
    [4, 'second'],
  ])
})

it('saves again on the latest version after a conflict', async () => {
  const store = await openStore()
  fake.saveContent.mockRejectedValueOnce(new ApiError('stale_version', 'old'))
  fake.getCampaign.mockResolvedValue(campaign({ version: 9 }))
  store.edit('sms', 'mine')
  expect(await store.flush()).toBe(true)
  expect(fake.saveContent).toHaveBeenLastCalledWith(7, 9, expect.objectContaining({ sms: 'mine' }))
})

it('does not approve when the edits cannot be saved', async () => {
  const store = await openStore()
  fake.saveContent.mockRejectedValue(new ApiError('unreachable', 'offline'))
  store.edit('sms', 'mine')
  expect(await store.approve()).toBe(false)
  expect(fake.approve).not.toHaveBeenCalled()
  expect(store.edits?.sms).toBe('mine')
})

it('approves the saved version once, even on a double click', async () => {
  const store = await openStore()
  store.edit('sms', 'mine')
  await Promise.all([store.approve(), store.approve()])
  expect(fake.approve).toHaveBeenCalledOnce()
  expect(fake.approve).toHaveBeenCalledWith(7, 4)
  expect(store.campaign?.status).toBe('approved')
})

it('shows the new numbers and approves only again after the audience grew', async () => {
  const store = await openStore()
  const grown = turn()
  grown.segment!.recipients = { sms: 9, email: 8 }
  fake.approve.mockRejectedValueOnce(new ApiError('audience_grew', 'SMS: 9 instead of 6.'))
  fake.getCampaign.mockResolvedValue(campaign({ version: 4, turns: [grown] }))
  expect(await store.approve()).toBe(false)
  expect(store.actionError).toBe('SMS: 9 instead of 6.')
  expect(store.campaign?.turns[0]?.segment?.recipients.sms).toBe(9)
  expect(fake.approve).toHaveBeenCalledOnce()

  expect(await store.approve()).toBe(true)
  expect(fake.approve).toHaveBeenLastCalledWith(7, 4)
  expect(store.actionError).toBeNull()
})

it('drops edits when a newer draft replaces the one they belong to', async () => {
  const store = await openStore()
  store.edit('sms', 'mine')
  handlers.onCampaign(campaign({ version: 4, turns: [turn(), followUp()] }))
  expect(store.edits).toBeNull()
  expect(store.draft?.id).toBe(2)
})

it('removes a partly streamed draft when the answer turns out to be invalid', async () => {
  const store = await openStore()
  const writing = turn({ status: 'generating', content: null, checks: null })
  handlers.onCampaign(campaign({ status: 'generating', version: 4, turns: [writing] }))
  handlers.onContentDelta({ campaign_id: 7, version: 4, turn_id: 1, field: 'sms', text: 'Hi' })
  expect(store.campaign?.turns[0]?.content?.sms).toBe('Hi')

  const retrying = turn({ status: 'retrying', content: null, checks: null })
  handlers.onCampaign(campaign({ status: 'retrying', version: 5, turns: [retrying] }))
  expect(store.campaign?.turns[0]?.content).toBeNull()
})

it('ignores an answer for a campaign that is no longer open', async () => {
  const store = await openStore()
  fake.getCampaign.mockResolvedValue(campaign({ id: 8 }))
  const opening = store.open(8)
  handlers.onCampaign(campaign({ version: 99 }))
  await opening
  expect(store.campaign?.id).toBe(8)
})

it('saves pending edits before it opens another campaign', async () => {
  const store = await openStore()
  store.edit('sms', 'mine')
  await store.open(null)
  expect(fake.saveContent).toHaveBeenCalledWith(7, 3, expect.objectContaining({ sms: 'mine' }))
  expect(store.openId).toBeNull()
})

describe('cancelling a follow-up', () => {
  const inProgress = followUp({ status: 'generating', content: null, checks: null })
  const cancelled = { ...inProgress, status: 'cancelled' } as const
  const working = campaign({ status: 'generating', turns: [turn(), inProgress] })

  it('makes the earlier draft editable again and ignores late text', async () => {
    fake.getCampaign.mockResolvedValue(working)
    fake.cancel.mockResolvedValue(campaign({ version: 4, turns: [turn(), cancelled] }))
    const store = await openStore()
    expect(store.blockers).not.toEqual([])
    expect(await store.cancel()).toBe(true)
    expect(fake.cancel).toHaveBeenCalledWith(7, 3)

    handlers.onContentDelta({ campaign_id: 7, version: 3, turn_id: 2, field: 'sms', text: 'Hi' })
    handlers.onCampaign(working)
    expect(store.campaign?.turns[1]).toEqual(cancelled)
    expect(store.draft?.id).toBe(1)
    expect(store.blockers).toEqual([])
    store.edit('sms', 'mine')
    expect(await store.approve()).toBe(true)
  })

  it('also cancels a retry that started in the meantime', async () => {
    fake.getCampaign.mockResolvedValue(working)
    const store = await openStore()
    fake.cancel.mockRejectedValueOnce(new ApiError('stale_version', 'old'))
    fake.cancel.mockResolvedValue(campaign({ version: 6, turns: [turn(), cancelled] }))
    fake.getCampaign.mockResolvedValue({ ...working, version: 5 })
    expect(await store.cancel()).toBe(true)
    expect(fake.cancel).toHaveBeenLastCalledWith(7, 5)
  })

  it('shows the new draft when the answer was faster', async () => {
    fake.getCampaign.mockResolvedValue(working)
    const store = await openStore()
    fake.cancel.mockRejectedValue(new ApiError('stale_version', 'old'))
    fake.getCampaign.mockResolvedValue(campaign({ version: 4, turns: [turn(), followUp()] }))
    expect(await store.cancel()).toBe(false)
    expect(fake.cancel).toHaveBeenCalledOnce()
    expect(store.draft?.id).toBe(2)
    expect(store.actionError).not.toBeNull()
  })
})

it('lets the earlier draft be edited and approved after a follow-up fails for good', async () => {
  const stopped = followUp({ status: 'stopped', content: null, checks: null })
  fake.getCampaign.mockResolvedValue(campaign({ turns: [turn(), stopped] }))
  const store = await openStore()
  expect(store.draft?.id).toBe(1)
  expect(store.blockers).toEqual([])
  store.edit('sms', 'mine')
  expect(await store.approve()).toBe(true)
  expect(fake.saveContent).toHaveBeenCalledWith(7, 3, expect.objectContaining({ sms: 'mine' }))
  expect(fake.approve).toHaveBeenCalledWith(7, 4)
})

it('has no draft to edit after a changed brief fails for good', async () => {
  const stopped = turn({ id: 2, status: 'stopped', content: null, checks: null })
  fake.getCampaign.mockResolvedValue(campaign({ status: 'stopped', turns: [turn(), stopped] }))
  const store = await openStore()
  expect(store.draft).toBeNull()
  store.edit('sms', 'mine')
  expect(store.edits).toBeNull()
})

it('knows whether the backend uses its mock LLM, also after a restart with a key', async () => {
  const store = await openStore()
  handlers.onCampaigns({ campaigns: [], mock_ai: true })
  expect(store.mockAi).toBe(true)
  handlers.onCampaigns({ campaigns: [], mock_ai: false })
  expect(store.mockAi).toBe(false)
})

describe('the campaign list', () => {
  const oldest = summary({ id: 3, created_at: '2026-12-28T09:00:00Z' })
  // The same moment, written with and without fractions of a second.
  const middle = summary({ id: 1, created_at: '2026-12-29T09:00:00Z' })
  const middleLaterId = summary({ id: 2, created_at: '2026-12-29T09:00:00.000Z' })

  async function openList() {
    const store = await openStore()
    handlers.onCampaigns({ campaigns: [middle, oldest, middleLaterId], mock_ai: false })
    return { store, ids: () => store.summaries?.map(({ id }) => id) }
  }

  it('is sorted by creation time, then ID, newest first', async () => {
    const { ids } = await openList()
    expect(ids()).toEqual([2, 1, 3])
  })

  it('shows a new campaign at the top', async () => {
    const { ids } = await openList()
    handlers.onSummary(summary({ id: 4, created_at: '2026-12-30T09:00:00Z' }))
    expect(ids()).toEqual([4, 2, 1, 3])
  })

  it('keeps its order when a campaign changes', async () => {
    const { store, ids } = await openList()
    handlers.onSummary({ ...oldest, status: 'approved' })
    expect(ids()).toEqual([2, 1, 3])
    expect(store.summaries?.at(-1)?.status).toBe('approved')
  })
})
