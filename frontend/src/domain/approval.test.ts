import { describe, expect, it } from 'vitest'

import { campaign, content, followUp, longName, turn } from '../testing/builders'
import { approvalBlockers } from './approval'

const blockedDraft = turn({
  checks: {
    sms: { longest: longName, over_limit: [longName] },
    email_subject: { longest: longName, over_limit: [] },
    changed_values: [{ channel: 'sms', brief_value: '30%', text_value: '25%' }],
  },
})

describe('approvalBlockers', () => {
  it('allows a complete, saved draft, also with a changed value', () => {
    const changed = turn({ checks: { ...blockedDraft.checks!, sms: turn().checks!.sms } })
    expect(approvalBlockers(campaign({ turns: [changed] }), content(), false)).toEqual([])
  })

  it('blocks while one person is over the limit, until the text is short enough and saved', () => {
    const target = campaign({ turns: [blockedDraft] })
    const long = content({ sms: `{{first_name}}${'x'.repeat(150)}` })
    expect(approvalBlockers(target, long, false)).toEqual([
      'The SMS is over 160 characters for 1 person. Shorten it.',
    ])
    expect(approvalBlockers(target, content(), true)).toEqual(['Checking your changes…'])
  })

  it('blocks an unknown variable and an empty text', () => {
    const texts = content({ sms: '{{indirim_1}}', email_body: ' ' })
    expect(approvalBlockers(campaign(), texts, false)).toHaveLength(2)
  })

  it('blocks a subject with a line break, but not a body', () => {
    const texts = content({ email_subject: 'a\nb', email_body: 'a\nb' })
    expect(approvalBlockers(campaign(), texts, false)).toEqual([
      'The email subject has a line break. Remove it.',
    ])
  })

  it('blocks while a follow-up is written or retried, although an older draft is complete', () => {
    for (const status of ['generating', 'retrying'] as const) {
      const working = campaign({
        status,
        turns: [turn(), followUp({ status, content: null, checks: null })],
      })
      expect(approvalBlockers(working, content(), false)).toEqual([
        'New messages are being written.',
      ])
    }
  })

  it('blocks an approved campaign and one nobody can receive', () => {
    expect(approvalBlockers(campaign({ status: 'approved' }), content(), false)).toHaveLength(1)
    const nobody = turn()
    nobody.segment!.recipients = { sms: 0, email: 0 }
    expect(approvalBlockers(campaign({ turns: [nobody] }), content(), false)).toHaveLength(1)
  })
})
