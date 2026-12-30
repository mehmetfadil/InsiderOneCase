import { expect, it } from 'vitest'

import { summary } from '../testing/builders'
import { allTotals, campaignTotals, channelTotals, summaryTotals } from './stats'

const results = { sent: 5, failed: 1, skipped: 2, failed_reasons: [], skipped_reasons: [] }

it('counts what has no result yet as waiting', () => {
  expect(channelTotals(10, results).waiting).toBe(2)
  expect(channelTotals(10).waiting).toBe(10)
})

it('never shows a negative number of waiting messages', () => {
  expect(channelTotals(3, results).waiting).toBe(0)
})

it('adds up both channels', () => {
  const stats = { campaign_id: 1, channels: { sms: results, email: results } }
  expect(campaignTotals({ sms: 10, email: 8 }, stats)).toEqual({
    targeted: 18,
    sent: 10,
    failed: 2,
    skipped: 4,
    waiting: 2,
  })
})

it('adds up the approved campaigns in the list and leaves out the others', () => {
  const channels = { sms: results, email: results }
  const byCampaign = {
    1: { campaign_id: 1, channels },
    2: { campaign_id: 2, channels },
    3: { campaign_id: 3, channels },
  }
  const approved = { status: 'approved', recipients: { sms: 10, email: 8 } } as const
  const list = [
    summary({ id: 1, ...approved }),
    summary({ id: 2, ...approved }),
    summary({ id: 3, status: 'draft' }),
    // Approved, but without results so far.
    summary({ id: 4, status: 'approved', recipients: { sms: 3, email: 0 } }),
  ]
  const total = { targeted: 39, sent: 20, failed: 4, skipped: 8, waiting: 7 }
  expect(allTotals(list, byCampaign)).toEqual(total)

  const shown = list.flatMap((item) => summaryTotals(item, byCampaign) ?? [])
  expect(shown).toHaveLength(3)
  expect(shown.reduce((sum, { sent }) => sum + sent, 0)).toBe(total.sent)
})

it('has nothing to add up without an approved campaign', () => {
  expect(allTotals([summary()], {}).targeted).toBe(0)
})
