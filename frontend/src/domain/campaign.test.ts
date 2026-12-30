import { describe, expect, it } from 'vitest'

import type { Campaign } from '../api/types'
import { campaign, content, followUp, turn } from '../testing/builders'
import { applyDelta, canCancel, currentDraft, currentSegment, isNewer } from './campaign'

describe('currentDraft', () => {
  it('is the newest complete draft', () => {
    expect(currentDraft(campaign({ turns: [turn(), followUp()] }))?.id).toBe(2)
  })

  it('stays the earlier draft when a follow-up changed no text or failed', () => {
    const refused = followUp({ content: null, checks: null, audience_change_refused: true })
    expect(currentDraft(campaign({ turns: [turn(), refused] }))?.id).toBe(1)
    const stopped = followUp({ status: 'stopped', content: null, checks: null })
    expect(currentDraft(campaign({ turns: [turn(), stopped] }))?.id).toBe(1)
  })

  it('never falls back to a draft from before a new brief', () => {
    const stopped = turn({ id: 2, status: 'stopped', content: null, checks: null })
    expect(currentDraft(campaign({ turns: [turn(), stopped] }))).toBeNull()
  })
})

it('can cancel only a follow-up in progress', () => {
  const working = { status: 'generating', content: null, checks: null } as const
  const change = (turns: Campaign['turns']) => campaign({ status: 'generating', turns })
  expect(canCancel(change([turn(), followUp(working)]))).toBe(true)
  expect(canCancel(change([turn(working)]))).toBe(false)
  expect(canCancel(change([turn(), turn({ id: 2, ...working })]))).toBe(false)
  expect(canCancel(campaign({ turns: [turn(), followUp()] }))).toBe(false)
})

it('keeps the audience of the brief after a follow-up', () => {
  expect(currentSegment(campaign({ turns: [turn(), followUp()] }))?.matched).toBe(10)
})

describe('isNewer', () => {
  it('ignores an answer or event that arrives late', () => {
    expect(isNewer(campaign({ version: 3 }), campaign({ version: 2 }), 'stream')).toBe(false)
    expect(isNewer(campaign({ version: 3 }), campaign({ version: 2 }), 'answer')).toBe(false)
  })

  it('takes the same version only from the stream, which has the partial text', () => {
    expect(isNewer(campaign(), campaign(), 'stream')).toBe(true)
    expect(isNewer(campaign(), campaign(), 'answer')).toBe(false)
  })
})

describe('applyDelta', () => {
  const delta = { campaign_id: 7, version: 3, turn_id: 1, field: 'sms', text: 'Hi' } as const

  function streaming() {
    return campaign({
      status: 'generating',
      turns: [turn({ status: 'generating', content: null, checks: null })],
    })
  }

  it('appends text and creates the content on the first piece', () => {
    const target = streaming()
    applyDelta(target, delta)
    applyDelta(target, { ...delta, text: ' there' })
    expect(target.turns[0]?.content).toEqual(
      content({ sms: 'Hi there', email_subject: '', email_body: '' }),
    )
  })

  it('drops text of another version, campaign or finished turn', () => {
    const target = streaming()
    applyDelta(target, { ...delta, version: 2 })
    applyDelta(target, { ...delta, campaign_id: 8 })
    expect(target.turns[0]?.content).toBeNull()

    const finished = campaign()
    applyDelta(finished, delta)
    expect(finished).toEqual(campaign())
  })
})
