import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { campaign } from '../testing/builders'
import { createHttpClient } from './httpClient'

const fetchMock = vi.fn()

beforeEach(() => vi.stubGlobal('fetch', fetchMock))
afterEach(() => vi.unstubAllGlobals())

it('sends the version with an approval and returns the campaign', async () => {
  fetchMock.mockResolvedValue(Response.json(campaign({ version: 4 })))
  await expect(createHttpClient().approve(7, 3)).resolves.toMatchObject({ version: 4 })
  expect(fetchMock).toHaveBeenCalledWith(
    '/api/campaigns/7/approve',
    expect.objectContaining({ method: 'POST', body: '{"version":3}' }),
  )
})

it('sends the version with a cancellation', async () => {
  fetchMock.mockResolvedValue(Response.json(campaign({ version: 4 })))
  await createHttpClient().cancel(7, 3)
  expect(fetchMock).toHaveBeenCalledWith(
    '/api/campaigns/7/cancel',
    expect.objectContaining({ method: 'POST', body: '{"version":3}' }),
  )
})

it('passes on the error of the service', async () => {
  const body = { error: 'Too long for 2 people', code: 'approval_blocked' }
  fetchMock.mockResolvedValue(Response.json(body, { status: 422 }))
  await expect(createHttpClient().approve(7, 3)).rejects.toMatchObject({
    code: 'approval_blocked',
    message: 'Too long for 2 people',
  })
})

it('reports a dead service, also behind a proxy that answers with HTML', async () => {
  fetchMock.mockRejectedValueOnce(new TypeError('failed'))
  await expect(createHttpClient().getCampaign(7)).rejects.toMatchObject({ code: 'unreachable' })
  fetchMock.mockResolvedValueOnce(new Response('<h1>502</h1>', { status: 502 }))
  await expect(createHttpClient().getCampaign(7)).rejects.toMatchObject({ code: 'unreachable' })
})
