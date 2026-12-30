import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { openEventStream } from './eventStream'

class FakeEventSource {
  static all: FakeEventSource[] = []
  onopen?: () => void
  onerror?: () => void
  closed = false
  listeners: Record<string, (event: { data: string }) => void> = {}

  constructor(readonly url: string) {
    FakeEventSource.all.push(this)
  }
  addEventListener(name: string, listener: (event: { data: string }) => void) {
    this.listeners[name] = listener
  }
  close() {
    this.closed = true
  }
}

const latest = () => FakeEventSource.all.at(-1)!

beforeEach(() => {
  vi.useFakeTimers()
  FakeEventSource.all = []
  vi.stubGlobal('EventSource', FakeEventSource)
})
afterEach(() => vi.unstubAllGlobals())

it('reconnects with growing waits and reports the connection', () => {
  const onConnection = vi.fn()
  const received = vi.fn()
  const stop = openEventStream('/events', { stats: received }, onConnection)

  latest().onopen?.()
  latest().listeners.stats?.({ data: '{"a":1}' })
  expect(received).toHaveBeenCalledWith({ a: 1 })

  latest().onerror?.()
  expect(onConnection).toHaveBeenLastCalledWith('reconnecting')
  vi.advanceTimersByTime(1000)
  expect(FakeEventSource.all).toHaveLength(2)

  latest().onerror?.()
  vi.advanceTimersByTime(1000)
  expect(FakeEventSource.all).toHaveLength(2)
  vi.advanceTimersByTime(1000)
  expect(FakeEventSource.all).toHaveLength(3)

  stop()
  expect(latest().closed).toBe(true)
  vi.advanceTimersByTime(60_000)
  expect(FakeEventSource.all).toHaveLength(3)
})
