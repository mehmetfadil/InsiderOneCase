/**
 * The contract between the browser and the backend. JSON uses these names as they are.
 *
 * composer: campaigns, drafts and approval. tracking: delivery results.
 * The browser combines the two; the services never call each other.
 */

export type Channel = 'sms' | 'email'

/**
 * `draft` means that a complete draft can be reviewed. `stopped` needs the marketer to act.
 * A follow-up that fails for good or is cancelled leaves `draft`, because the draft before it is still valid. A
 * brief that fails for good, changed or not, leaves `stopped`.
 */
export type CampaignStatus = 'generating' | 'retrying' | 'stopped' | 'draft' | 'approved'

/** Messages per channel. Someone who gets both the SMS and the email counts in both. */
export type PerChannel = Record<Channel, number>

export interface CampaignSummary {
  id: number
  /** The start of the brief. */
  title: string
  status: CampaignStatus
  created_at: string
  /** Null until the audience is known. */
  recipients: PerChannel | null
  /** Set while the status is `retrying`. */
  next_attempt_at: string | null
}

/** The `campaigns` event, always the first one on a connection. */
export interface CampaignList {
  campaigns: CampaignSummary[]
  /** No API key is set, so composer writes the drafts with its mock LLM. */
  mock_ai: boolean
}

export interface Campaign {
  id: number
  title: string
  status: CampaignStatus
  created_at: string
  approved_at: string | null
  /** +1 with every saved change. Streamed text does not change it. */
  version: number
  /** Everything the marketer asked for and what came back, oldest first. */
  turns: Turn[]
}

export interface Turn {
  id: number
  /** `brief` produces an audience and messages, `follow_up` only new messages. */
  kind: 'brief' | 'follow_up'
  /** What the marketer wrote. */
  message: string
  /**
   * `cancelled` is final and only for a follow-up. Its `content`, `checks`, `retry` and `problem`
   * are null, and an answer that still arrives for it is ignored.
   */
  status: 'generating' | 'retrying' | 'stopped' | 'ready' | 'cancelled'
  /** Null for a follow-up, and for a brief until its audience is validated. */
  segment: Segment | null
  /** Parts of the message that were not used, as reported by the model. */
  ignored_parts: string[]
  /** A follow-up asked for another audience, which was left unchanged. */
  audience_change_refused: boolean
  /** Partial while `generating`. Null in a `ready` follow-up that changed no text. */
  content: Content | null
  /** Null until the content is complete and validated. */
  checks: ContentChecks | null
  retry: RetryInfo | null
  problem: Problem | null
}

export interface Segment {
  /** True only if the brief clearly says everyone. `conditions` is then empty. */
  everyone: boolean
  /** All of them must be true. */
  conditions: Condition[]
  /** People who match, and how many of them agreed to each channel. */
  matched: number
  recipients: PerChannel
}

/** `more_than` and `less_than` exclude the value itself. */
export type Comparison = 'more_than' | 'at_least' | 'less_than' | 'at_most' | 'exactly'

export type Condition =
  | { type: 'city'; cities: string[] }
  // With a year, the period starts on 1 January of it instead of days ago.
  | { type: 'added_to_cart'; days: number; year?: number }
  | { type: 'purchased'; days: number; year?: number }
  | { type: 'not_purchased'; days: number; year?: number }
  | { type: 'purchase_count'; comparison: Comparison; count: number }
  /** In kuruş, like `purchases.amount_minor`. */
  | { type: 'total_spend'; comparison: Comparison; amount_minor: number }

export interface MessageTexts {
  sms: string
  email_subject: string
  email_body: string
}

export type TextField = keyof MessageTexts

export interface Content extends MessageTexts {
  /** The marketer changed a text by hand. */
  edited: boolean
}

export interface Recipient {
  user_id: number
  first_name: string
  last_name: string
  city: string
}

export interface LengthCheck {
  /** Whoever gets the longest text. Null if nobody gets it. */
  longest: Recipient | null
  /** Everyone whose filled-in text is over the limit and who agreed to the channel. */
  over_limit: Recipient[]
}

export interface ChangedValue {
  channel: Channel
  /** The value in the brief, or null if the text has one that the brief does not. */
  brief_value: string | null
  /** The value in the text, or null if the text lost it. */
  text_value: string | null
}

export interface ContentChecks {
  sms: LengthCheck
  email_subject: LengthCheck
  /** Only a warning: does not block approval. */
  changed_values: ChangedValue[]
}

export interface RetryInfo {
  /** Why the last attempt failed. Never contains the rejected text. */
  reason: string
  /** Number of the coming retry, starting at 1. */
  attempt: number
  max_attempts: number
  next_attempt_at: string
}

export type ProblemKind =
  | 'unsupported_brief'
  | 'unsupported_condition'
  /** Only one channel, another channel, or a sending time. Also for a follow-up. */
  | 'unsupported_request'
  /** A part of the audience or of a follow-up, or a whole follow-up, was not understood. The marketer writes it differently. */
  | 'not_understood'
  /** An amount in another currency than Turkish lira. */
  | 'unsupported_currency'
  /** An amount can be read in two ways, as "1234 500 TL" or "0,500 TL", or is in words. Also for a follow-up. */
  | 'unclear_amount'
  /** A cart or purchase condition without a period. */
  | 'missing_period'
  /** "3 purchases" could mean at least or exactly 3. */
  | 'missing_comparison'
  /** An amount in the audience without a currency. */
  | 'missing_currency'
  | 'missing_audience'
  | 'refused'
  | 'invalid_answer'
  | 'api_unavailable'
  | 'api_rejected'

export interface Problem {
  kind: ProblemKind
  /** One sentence for the marketer. */
  message: string
  /** The parts of the text the problem is about, in the words of the marketer. Can be empty. */
  conditions: string[]
  can_retry: boolean
}

export interface ContentDelta {
  campaign_id: number
  /** The campaign version this text belongs to. */
  version: number
  turn_id: number
  field: TextField
  /** To append. Never contains a part of a masking token. */
  text: string
}

export interface ReasonCount {
  /** A code such as `outcome_unknown`; see `reasonLabel`. */
  reason: string
  count: number
}

export interface ChannelStats {
  sent: number
  failed: number
  skipped: number
  failed_reasons: ReasonCount[]
  skipped_reasons: ReasonCount[]
}

export interface CampaignStats {
  campaign_id: number
  channels: Record<Channel, ChannelStats>
}

export type ErrorCode =
  | 'invalid_request'
  | 'not_found'
  /** The campaign changed since the version in the request. */
  | 'stale_version'
  /** Approved campaigns cannot be changed. */
  | 'locked'
  /**
   * Someone is over a limit, or a text is empty or has an unknown variable. The saved campaign
   * can have new counts and checks.
   */
  | 'approval_blocked'
  /**
   * Approving would send more messages on a channel than the campaign showed. The new counts are
   * saved, `error` names the old and the new ones, and the marketer has to approve again.
   */
  | 'audience_grew'
  | 'internal'
  /** Made by the client: no usable answer arrived. */
  | 'unreachable'

export interface ErrorBody {
  error: string
  code: ErrorCode
}
