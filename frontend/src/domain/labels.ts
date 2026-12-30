import type { CampaignStatus, Comparison, Condition, ProblemKind } from '../api/types'

export function formatNumber(value: number): string {
  return value.toLocaleString('en-US')
}

export function plural(count: number, one: string, many: string): string {
  return `${formatNumber(count)} ${count === 1 ? one : many}`
}

function formatLira(amountMinor: number): string {
  const lira = amountMinor / 100
  return `${lira.toLocaleString('en-US', { minimumFractionDigits: lira % 1 ? 2 : 0 })} TL`
}

const COMPARISONS: Record<Comparison, string> = {
  at_least: 'at least ',
  at_most: 'at most ',
  exactly: 'exactly ',
}

export function conditionLabel(condition: Condition): string {
  switch (condition.type) {
    case 'city':
      return `Lives in ${new Intl.ListFormat('en', { type: 'disjunction' }).format(condition.cities)}`
    case 'added_to_cart':
      return `Added to cart in the last ${plural(condition.days, 'day', 'days')}`
    case 'purchased':
      return `Bought something in the last ${plural(condition.days, 'day', 'days')}`
    case 'not_purchased':
      return `Bought nothing in the last ${plural(condition.days, 'day', 'days')}`
    case 'purchase_count':
      return `Made ${COMPARISONS[condition.comparison]}${plural(condition.count, 'purchase', 'purchases')}`
    case 'total_spend':
      return `Spent ${COMPARISONS[condition.comparison]}${formatLira(condition.amount_minor)} in total`
  }
}

export const STATUS_LABELS: Record<CampaignStatus, string> = {
  generating: 'Writing the draft',
  retrying: 'Being retried',
  stopped: 'Needs your attention',
  draft: 'Draft to review',
  approved: 'Approved',
}

export const PROBLEM_TITLES: Record<ProblemKind, string> = {
  unsupported_brief: 'This is not a campaign brief',
  unsupported_condition: 'This audience cannot be selected',
  missing_audience: 'Who should get this campaign?',
  refused: 'The model declined this brief',
  invalid_answer: 'No usable answer after several tries',
  api_unavailable: 'The AI service cannot be reached',
  api_rejected: 'The AI service rejected the request',
}

const REASONS: Record<string, string> = {
  retries_exhausted: 'Provider error, all retries used',
  permanent_error: 'Rejected by the provider, such as an invalid number',
  outcome_unknown: 'Outcome unknown, the provider never confirmed',
  consent_withdrawn: 'Consent withdrawn',
  no_consent_record: 'No consent record',
}

export function reasonLabel(reason: string): string {
  return REASONS[reason] ?? reason.replaceAll('_', ' ')
}

/** Time left as m:ss, or null once it has passed. */
export function countdown(until: string, now: number): string | null {
  const seconds = Math.ceil((Date.parse(until) - now) / 1000)
  if (seconds <= 0) return null
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`
}
