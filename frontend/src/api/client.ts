import type {
  Campaign,
  CampaignList,
  CampaignStats,
  CampaignSummary,
  ContentDelta,
  ErrorCode,
  MessageTexts,
} from './types'

export type Connection = 'connecting' | 'open' | 'reconnecting'

export type Unsubscribe = () => void

export interface CampaignHandlers {
  onConnection(connection: Connection): void
  /** The whole list. Sent first on every connection. */
  onCampaigns(list: CampaignList): void
  /** One new or changed list entry. */
  onSummary(summary: CampaignSummary): void
  /** The watched campaign, partial text included. Sent after the list and on every change. */
  onCampaign(campaign: Campaign): void
  onContentDelta(delta: ContentDelta): void
}

export interface StatsHandlers {
  onConnection(connection: Connection): void
  /** Every approved campaign on connection, then only those that changed. */
  onStats(stats: CampaignStats[]): void
}

/** All access to the backend. Every request rejects with an `ApiError`. */
export interface ApiClient {
  getCampaign(id: number): Promise<Campaign>
  createCampaign(brief: string): Promise<Campaign>
  /** Asks for other texts. The audience never changes. */
  sendMessage(id: number, version: number, message: string): Promise<Campaign>
  /** Starts again from a brief, which may differ from the last one. */
  regenerate(id: number, version: number, brief: string): Promise<Campaign>
  /** Starts the next attempt now: skips a wait, or tries again after an error. */
  retry(id: number): Promise<Campaign>
  /**
   * Cancels the follow-up that is being generated or retried. The campaign goes back to `draft`
   * with the draft before it. A brief has no such draft and cannot be cancelled.
   */
  cancel(id: number, version: number): Promise<Campaign>
  saveContent(id: number, version: number, texts: MessageTexts): Promise<Campaign>
  /**
   * Approving again returns the approved campaign and sends nothing twice. Fails once with
   * `audience_grew` if there would be more messages than `version` showed.
   */
  approve(id: number, version: number): Promise<Campaign>

  /** Watches the list and, if given, one campaign. */
  watchCampaigns(campaignId: number | null, handlers: CampaignHandlers): Unsubscribe
  watchStats(handlers: StatsHandlers): Unsubscribe
}

export class ApiError extends Error {
  constructor(
    readonly code: ErrorCode,
    message: string,
  ) {
    super(message)
  }
}
