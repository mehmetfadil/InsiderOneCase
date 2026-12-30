import type {
  Campaign,
  CampaignSummary,
  ContentDelta,
  MessageTexts,
  Segment,
  Turn,
} from '../api/types'

export function lastTurn(campaign: Campaign): Turn | undefined {
  return campaign.turns.at(-1)
}

/** The latest brief. Follow-ups only change texts, so its audience is the current one. */
export function currentBrief(campaign: Campaign): Turn | undefined {
  return campaign.turns.findLast((turn) => turn.kind === 'brief')
}

export function currentSegment(campaign: Campaign): Segment | null {
  return currentBrief(campaign)?.segment ?? null
}

/**
 * The newest complete draft, the only one that can be edited and approved. A follow-up that
 * changed no text keeps the draft before it; a new brief replaces every earlier draft.
 */
export function currentDraft(campaign: Campaign): Turn | null {
  for (const turn of campaign.turns.toReversed()) {
    if (turn.status === 'ready' && turn.content && turn.checks) return turn
    if (turn.kind === 'brief') return null
  }
  return null
}

export function isWorking(campaign: Campaign): boolean {
  return campaign.status === 'generating' || campaign.status === 'retrying'
}

/** Whether a follow-up is in progress. Only that can be cancelled: a brief has no earlier draft. */
export function canCancel(campaign: Campaign): boolean {
  return isWorking(campaign) && lastTurn(campaign)?.kind === 'follow_up'
}

export function textsOf(texts: MessageTexts): MessageTexts {
  return { sms: texts.sms, email_subject: texts.email_subject, email_body: texts.email_body }
}

export function sameTexts(a: MessageTexts, b: MessageTexts): boolean {
  return (
    a.sms === b.sms && a.email_subject === b.email_subject && a.email_body === b.email_body
  )
}

/**
 * Whether a campaign from an answer or the stream replaces the one on screen. Both arrive over
 * separate connections, so an older one can come last. At the same version, only the stream is
 * sure to have all the text streamed so far.
 */
export function isNewer(
  current: Campaign | null,
  next: Campaign,
  source: 'answer' | 'stream',
): boolean {
  if (current?.id !== next.id) return true
  return source === 'stream' ? next.version >= current.version : next.version > current.version
}

/** Adds streamed text. Text that belongs to another version is dropped. */
export function applyDelta(campaign: Campaign, delta: ContentDelta): void {
  if (delta.campaign_id !== campaign.id || delta.version !== campaign.version) return
  const turn = campaign.turns.find(({ id }) => id === delta.turn_id)
  if (turn?.status !== 'generating') return
  turn.content ??= { sms: '', email_subject: '', email_body: '', edited: false }
  turn.content[delta.field] += delta.text
}

/** Newest first. The creation time never changes, so later updates keep the order. */
export function newestFirst(summaries: CampaignSummary[]): CampaignSummary[] {
  return summaries.toSorted(
    (a, b) => Date.parse(b.created_at) - Date.parse(a.created_at) || b.id - a.id,
  )
}

/** Replaces the entry of the same campaign, or adds it. */
export function mergeSummary(
  summaries: CampaignSummary[],
  summary: CampaignSummary,
): CampaignSummary[] {
  return newestFirst([...summaries.filter(({ id }) => id !== summary.id), summary])
}
