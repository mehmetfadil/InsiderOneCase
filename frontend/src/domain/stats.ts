import type { CampaignStats, ChannelStats, PerChannel } from '../api/types'

export interface Totals {
  targeted: number
  sent: number
  failed: number
  skipped: number
  waiting: number
}

const NOTHING: ChannelStats = {
  sent: 0,
  failed: 0,
  skipped: 0,
  failed_reasons: [],
  skipped_reasons: [],
}

/** `targeted` comes from composer and the results from tracking, which can lag behind. */
export function channelTotals(targeted: number, stats: ChannelStats = NOTHING): Totals {
  const { sent, failed, skipped } = stats
  const waiting = Math.max(0, targeted - sent - failed - skipped)
  return { targeted, sent, failed, skipped, waiting }
}

export function campaignTotals(recipients: PerChannel, stats?: CampaignStats): Totals {
  const sms = channelTotals(recipients.sms, stats?.channels.sms)
  const email = channelTotals(recipients.email, stats?.channels.email)
  return {
    targeted: sms.targeted + email.targeted,
    sent: sms.sent + email.sent,
    failed: sms.failed + email.failed,
    skipped: sms.skipped + email.skipped,
    waiting: sms.waiting + email.waiting,
  }
}
