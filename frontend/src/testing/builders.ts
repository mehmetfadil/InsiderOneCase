import type { Campaign, CampaignSummary, Content, Recipient, Turn } from '../api/types'

export const ali: Recipient = { user_id: 1, first_name: 'Ali', last_name: 'Ak', city: 'İzmir' }
export const longName: Recipient = {
  user_id: 2,
  first_name: 'Abdurrahman Gazi',
  last_name: 'Hacıibrahimoğlu',
  city: 'İstanbul',
}

export function content(change: Partial<Content> = {}): Content {
  return {
    sms: 'Hi {{first_name}}, 30% off today',
    email_subject: '30% off',
    email_body: 'Hello',
    edited: false,
    ...change,
  }
}

export function turn(change: Partial<Turn> = {}): Turn {
  return {
    id: 1,
    kind: 'brief',
    message: 'A brief',
    status: 'ready',
    segment: {
      everyone: false,
      conditions: [{ type: 'city', cities: ['İstanbul'] }],
      matched: 10,
      recipients: { sms: 6, email: 8 },
    },
    ignored_parts: [],
    audience_change_refused: false,
    content: content(),
    checks: {
      sms: { longest: longName, over_limit: [] },
      email_subject: { longest: longName, over_limit: [] },
      changed_values: [],
    },
    retry: null,
    problem: null,
    ...change,
  }
}

export function followUp(change: Partial<Turn> = {}): Turn {
  return turn({ id: 2, kind: 'follow_up', message: 'Shorter', segment: null, ...change })
}

export function campaign(change: Partial<Campaign> = {}): Campaign {
  return {
    id: 7,
    title: 'A brief',
    status: 'draft',
    created_at: '2026-12-30T09:00:00Z',
    approved_at: null,
    version: 3,
    turns: [turn()],
    ...change,
  }
}

export function summary(change: Partial<CampaignSummary> = {}): CampaignSummary {
  return {
    id: 7,
    title: 'A brief',
    status: 'draft',
    created_at: '2026-12-30T09:00:00Z',
    recipients: { sms: 6, email: 8 },
    next_attempt_at: null,
    ...change,
  }
}
