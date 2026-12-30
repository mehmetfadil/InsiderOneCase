import { expect, it } from 'vitest'

import { campaignTotals, channelTotals } from './stats'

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
