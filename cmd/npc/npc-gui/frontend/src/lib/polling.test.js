import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createVisibilityPoller } from './polling.js'

const fakeDocument = () => {
  const listeners = new Set()
  return {
    visibilityState: 'visible',
    addEventListener: (type, listener) => type === 'visibilitychange' && listeners.add(listener),
    removeEventListener: (type, listener) => type === 'visibilitychange' && listeners.delete(listener),
    setVisibility(state) {
      this.visibilityState = state
      listeners.forEach(listener => listener())
    },
    listenerCount: () => listeners.size
  }
}

describe('visibility poller', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  it('polls on the interval while visible', () => {
    const doc = fakeDocument()
    const task = vi.fn()
    createVisibilityPoller({ task, intervalMs: 2000, doc }).start()
    vi.advanceTimersByTime(6000)
    expect(task).toHaveBeenCalledTimes(3)
  })

  it('stops polling while hidden and refreshes immediately when shown again', () => {
    const doc = fakeDocument()
    const task = vi.fn()
    createVisibilityPoller({ task, intervalMs: 2000, doc }).start()
    doc.setVisibility('hidden')
    vi.advanceTimersByTime(60000)
    expect(task).not.toHaveBeenCalled()
    doc.setVisibility('visible')
    expect(task).toHaveBeenCalledTimes(1)
    vi.advanceTimersByTime(2000)
    expect(task).toHaveBeenCalledTimes(2)
  })

  it('does not poll when started while hidden until it becomes visible', () => {
    const doc = fakeDocument()
    doc.visibilityState = 'hidden'
    const task = vi.fn()
    createVisibilityPoller({ task, intervalMs: 2000, doc }).start()
    vi.advanceTimersByTime(10000)
    expect(task).not.toHaveBeenCalled()
    doc.setVisibility('visible')
    expect(task).toHaveBeenCalledTimes(1)
  })

  it('does not stack timers across repeated visibility events', () => {
    const doc = fakeDocument()
    const task = vi.fn()
    createVisibilityPoller({ task, intervalMs: 1000, doc }).start()
    doc.setVisibility('visible')
    doc.setVisibility('visible')
    vi.advanceTimersByTime(3000)
    expect(task).toHaveBeenCalledTimes(3)
  })

  it('stop removes the timer and the listener, and survives a failing task', async () => {
    const doc = fakeDocument()
    const task = vi.fn().mockRejectedValue(new Error('backend down'))
    const poller = createVisibilityPoller({ task, intervalMs: 1000, doc })
    poller.start()
    vi.advanceTimersByTime(1000)
    await Promise.resolve()
    poller.stop()
    expect(doc.listenerCount()).toBe(0)
    vi.advanceTimersByTime(5000)
    expect(task).toHaveBeenCalledTimes(1)
    doc.setVisibility('visible')
    expect(task).toHaveBeenCalledTimes(1)
  })
})
