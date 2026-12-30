import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, expect, it, vi } from 'vitest'

import { setApi } from '../api/instance'
import { campaignTotals } from '../domain/stats'
import { useCampaignStore } from '../stores/campaigns'
import { useStatsStore } from '../stores/stats'
import { createMockClient, type MockClient } from './mockClient'
import { CART_BRIEF } from './seed'

let client: MockClient

beforeEach(async () => {
  vi.useFakeTimers()
  setActivePinia(createPinia())
  client = createMockClient()
  setApi(client)
  useStatsStore().start()
})

/** Lets the timers of the demo run until a promise settles. */
async function settle<T>(promise: Promise<T>): Promise<T> {
  await vi.advanceTimersByTimeAsync(1000)
  return promise
}

async function start(brief: string) {
  const store = useCampaignStore()
  await settle(store.open(null))
  const id = await settle(store.create(brief))
  await settle(store.open(id))
  return store
}

it('goes from a brief over a follow-up to approval and results', async () => {
  const store = await start(CART_BRIEF)
  expect(store.campaign?.status).toBe('generating')
  await vi.advanceTimersByTimeAsync(10_000)
  expect(store.campaign?.status).toBe('draft')
  expect(store.blockers).toEqual([])
  const audience = store.campaign?.turns[0]?.segment

  expect(await settle(store.sendMessage("SMS'i kısalt ve İzmir'i de ekle"))).toBe(true)
  await vi.advanceTimersByTimeAsync(10_000)
  expect(store.draft).toMatchObject({ id: 2, audience_change_refused: true, segment: null })
  expect(store.campaign?.turns[0]?.segment).toEqual(audience)

  expect(await settle(store.approve())).toBe(true)
  expect(store.campaign?.status).toBe('approved')
  await vi.advanceTimersByTimeAsync(20_000)
  const results = useStatsStore().byCampaign[store.campaign!.id]
  expect(campaignTotals(audience!.recipients, results).waiting).toBe(0)
})

it('keeps the draft when a follow-up asks only for another audience', async () => {
  const store = await start(CART_BRIEF)
  await vi.advanceTimersByTimeAsync(10_000)
  await settle(store.sendMessage('Send it to everyone'))
  await vi.advanceTimersByTimeAsync(3000)
  expect(store.campaign?.turns[1]).toMatchObject({ audience_change_refused: true, content: null })
  expect(store.draft?.id).toBe(1)
  expect(store.blockers).toEqual([])
})

it('does not approve the older draft after a changed brief fails', async () => {
  const store = await start(CART_BRIEF)
  await vi.advanceTimersByTimeAsync(10_000)
  await settle(store.regenerate('What will the weather be like tomorrow?'))
  await vi.advanceTimersByTimeAsync(3000)
  expect(store.campaign?.status).toBe('stopped')
  expect(await settle(store.approve())).toBe(false)
  expect(store.campaign?.status).toBe('stopped')
})

it('has a seeded draft that people over the limit block', async () => {
  const store = useCampaignStore()
  await settle(store.open(8))
  expect(store.blockers).toHaveLength(2)
  store.edit('sms', 'Short, 25% off')
  store.edit('email_subject', 'Short')
  await vi.advanceTimersByTimeAsync(2000)
  expect(store.blockers).toEqual([])
})

it('catches up after a lost connection', async () => {
  const store = await start(CART_BRIEF)
  client.setOnline(false)
  expect(store.connection).toBe('reconnecting')
  await vi.advanceTimersByTimeAsync(10_000)
  expect(store.campaign?.status).toBe('generating')
  client.setOnline(true)
  expect(store.connection).toBe('open')
  expect(store.campaign?.status).toBe('draft')
})
