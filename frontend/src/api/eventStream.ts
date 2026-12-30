import type { Connection, Unsubscribe } from './client'

const RETRY_DELAYS_MS = [1000, 2000, 5000, 10000]

/**
 * Keeps a server-sent event stream open and reconnects with growing waits.
 *
 * EventSource gives up on an HTTP error such as a proxy's 502, so reconnecting is done here.
 * The stream closes while the page is hidden, because browsers allow only 6 HTTP/1.1
 * connections per origin across all tabs. The server starts every connection with the full
 * state, so nothing is lost.
 */
export function openEventStream(
  url: string,
  listeners: Record<string, (data: never) => void>,
  onConnection: (connection: Connection) => void,
): Unsubscribe {
  let source: EventSource | null = null
  let timer: ReturnType<typeof setTimeout> | undefined
  let failures = 0

  function connect() {
    disconnect()
    source = new EventSource(url)
    source.onopen = () => {
      failures = 0
      onConnection('open')
    }
    source.onerror = () => {
      disconnect()
      onConnection('reconnecting')
      const delay = RETRY_DELAYS_MS[Math.min(failures, RETRY_DELAYS_MS.length - 1)]
      failures += 1
      timer = setTimeout(connect, delay)
    }
    for (const [name, listener] of Object.entries(listeners)) {
      source.addEventListener(name, (event) => listener(JSON.parse(event.data) as never))
    }
  }

  function disconnect() {
    clearTimeout(timer)
    source?.close()
    source = null
  }

  function onVisibilityChange() {
    if (document.hidden) disconnect()
    else connect()
  }

  document.addEventListener('visibilitychange', onVisibilityChange)
  if (!document.hidden) connect()

  return () => {
    document.removeEventListener('visibilitychange', onVisibilityChange)
    disconnect()
  }
}
