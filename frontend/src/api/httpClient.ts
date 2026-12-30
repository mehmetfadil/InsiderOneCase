import { ApiError, type ApiClient } from './client'
import { openEventStream } from './eventStream'
import type { Campaign, CampaignStats, CampaignSummary, ContentDelta, ErrorBody } from './types'

const CAMPAIGNS = '/api/campaigns'
const TIMEOUT_MS = 15_000

async function request(method: string, path: string, body?: unknown): Promise<Campaign> {
  let response: Response
  try {
    response = await fetch(path, {
      method,
      headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
      signal: AbortSignal.timeout(TIMEOUT_MS),
    })
  } catch {
    throw unreachable()
  }
  // A proxy in front of a stopped service answers with something other than JSON.
  const answer = (await response.json().catch(() => null)) as Campaign | Partial<ErrorBody> | null
  if (answer === null) throw unreachable()
  if (!response.ok) {
    const { code, error } = answer as Partial<ErrorBody>
    throw new ApiError(code ?? 'internal', error ?? 'The campaign service reported an error.')
  }
  return answer as Campaign
}

function unreachable() {
  return new ApiError('unreachable', 'The campaign service cannot be reached.')
}

export function createHttpClient(): ApiClient {
  return {
    getCampaign: (id) => request('GET', `${CAMPAIGNS}/${id}`),
    createCampaign: (brief) => request('POST', CAMPAIGNS, { brief }),
    sendMessage: (id, version, message) =>
      request('POST', `${CAMPAIGNS}/${id}/messages`, { version, message }),
    regenerate: (id, version, brief) =>
      request('POST', `${CAMPAIGNS}/${id}/regenerate`, { version, brief }),
    retry: (id) => request('POST', `${CAMPAIGNS}/${id}/retry`),
    cancel: (id, version) => request('POST', `${CAMPAIGNS}/${id}/cancel`, { version }),
    saveContent: (id, version, texts) =>
      request('PUT', `${CAMPAIGNS}/${id}/content`, { version, ...texts }),
    approve: (id, version) => request('POST', `${CAMPAIGNS}/${id}/approve`, { version }),

    watchCampaigns: (campaignId, handlers) =>
      openEventStream(
        campaignId === null
          ? `${CAMPAIGNS}/events`
          : `${CAMPAIGNS}/events?campaign_id=${campaignId}`,
        {
          campaigns: (data: { campaigns: CampaignSummary[] }) =>
            handlers.onCampaigns(data.campaigns),
          summary: (data: CampaignSummary) => handlers.onSummary(data),
          campaign: (data: Campaign) => handlers.onCampaign(data),
          content_delta: (data: ContentDelta) => handlers.onContentDelta(data),
        },
        handlers.onConnection,
      ),
    watchStats: (handlers) =>
      openEventStream(
        '/api/tracking/events',
        { stats: (data: { campaigns: CampaignStats[] }) => handlers.onStats(data.campaigns) },
        handlers.onConnection,
      ),
  }
}
