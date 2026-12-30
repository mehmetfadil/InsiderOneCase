import type { CampaignStatus, Comparison, Condition, Problem, ProblemKind, Turn } from '../api/types'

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
  more_than: 'more than',
  at_least: 'at least',
  less_than: 'less than',
  at_most: 'at most',
  exactly: 'exactly',
}

/** Whether only people who bought something at least once can match. */
function requiresPurchase(condition: Condition): boolean {
  switch (condition.type) {
    case 'purchased':
      return true
    case 'purchase_count':
      return excludesZero(condition.comparison, condition.count)
    case 'total_spend':
      return excludesZero(condition.comparison, condition.amount_minor)
    default:
      return false
  }
}

function excludesZero(comparison: Comparison, value: number): boolean {
  return comparison === 'more_than' || (['at_least', 'exactly'].includes(comparison) && value > 0)
}

/** Says when an upper limit also matches people without any purchase, which is easy to miss. */
export function conditionLabels(conditions: Condition[]): string[] {
  const onlyBuyers = conditions.some(requiresPurchase)
  return conditions.map((condition) => {
    const label = conditionLabel(condition)
    const upperLimit =
      'comparison' in condition && ['less_than', 'at_most'].includes(condition.comparison)
    return upperLimit && !onlyBuyers
      ? `${label}, including people who never bought anything`
      : label
  })
}

function period({ days, year }: { days: number; year?: number }): string {
  return year ? `since 1 January ${year}` : `in the last ${plural(days, 'day', 'days')}`
}

function conditionLabel(condition: Condition): string {
  switch (condition.type) {
    case 'city':
      return `Lives in ${new Intl.ListFormat('en', { type: 'disjunction' }).format(condition.cities)}`
    case 'added_to_cart':
      return `Added to cart ${period(condition)}`
    case 'purchased':
      return `Bought something ${period(condition)}`
    case 'not_purchased':
      return `Bought nothing ${period(condition)}`
    case 'purchase_count':
      if (condition.comparison === 'exactly' && condition.count === 0) return 'Never bought anything'
      if (condition.comparison === 'at_least' && condition.count === 1) return 'Bought something before'
      return `Made ${
        condition.comparison === 'less_than' ? 'fewer than' : COMPARISONS[condition.comparison]
      } ${plural(condition.count, 'purchase', 'purchases')}`
    case 'total_spend':
      return `Spent ${COMPARISONS[condition.comparison]} ${formatLira(condition.amount_minor)} in total`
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
  unsupported_request: 'This cannot be done',
  not_understood: 'This was not understood',
  unsupported_currency: 'An amount is in another currency',
  unclear_amount: 'An amount is not clear',
  missing_audience: 'Who should get this campaign?',
  missing_period: 'A period is missing',
  missing_comparison: 'At least or exactly?',
  missing_currency: 'An amount has no currency',
  refused: 'The model declined this brief',
  invalid_answer: 'No usable answer after several tries',
  api_unavailable: 'The AI service cannot be reached',
  api_rejected: 'The AI service rejected the request',
}

/** Introduces the words of the marketer that a problem is about, in a brief or a follow-up. */
export function problemPrefix(kind: ProblemKind): string {
  return kind.startsWith('unsupported_') ? 'Not supported' : 'You wrote'
}

/** Whether it helps to list the conditions an audience can have. Not for a follow-up. */
export function isAboutConditions({ kind }: Problem, turn: Turn['kind']): boolean {
  return turn === 'brief' && (kind === 'unsupported_condition' || kind === 'not_understood')
}

const REASONS: Record<string, string> = {
  retries_exhausted: 'Provider error, all retries used',
  permanent_error: 'Rejected by the provider, such as an invalid number',
  outcome_unknown: 'Outcome unknown, the provider never confirmed',
  time_limit_reached: 'Not accepted within 30 minutes',
  invalid_message: 'The message could not be built',
  consent_withdrawn: 'Consent withdrawn',
  consent_withdrawn_outcome_unknown: 'Consent withdrawn, an earlier attempt may have arrived',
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
