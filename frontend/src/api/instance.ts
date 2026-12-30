import type { ApiClient } from './client'

let client: ApiClient | undefined

/** Called once at startup, and in tests. */
export function setApi(value: ApiClient): void {
  client = value
}

export function api(): ApiClient {
  if (!client) throw new Error('setApi was not called')
  return client
}
