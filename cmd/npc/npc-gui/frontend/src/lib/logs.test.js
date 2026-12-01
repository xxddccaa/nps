import { describe, expect, it } from 'vitest'
import { mergeLogs } from './logs.js'

const makeLog = (message, clientId = 'server|key', timestamp = '2026-12-01 10:00:00') => ({
  message, clientId, timestamp, type: 'info'
})

describe('log merging', () => {
  it('deduplicates by timestamp, message and client, ignoring type', () => {
    const original = makeLog('hello')
    const next = makeLog('next')
    expect(mergeLogs([original], [{ ...original, type: 'error' }, next, next])).toEqual({
      logs: [original, next], addedCount: 1
    })
  })

  it('keeps distinct timestamps and clients', () => {
    const original = makeLog('hello')
    const otherClient = makeLog('hello', 'other|key')
    const otherTime = makeLog('hello', 'server|key', '2026-12-01 10:00:01')
    expect(mergeLogs([original], [otherClient, otherTime]).addedCount).toBe(2)
  })

  it('does not clean up duplicates already present or reorder when nothing is added', () => {
    const original = makeLog('hello')
    const existing = [original, original]
    expect(mergeLogs(existing, [original])).toEqual({ logs: existing, addedCount: 0 })
    expect(mergeLogs(existing, []).logs).toBe(existing)
  })

  it('preserves delimiter collisions in the current identity format', () => {
    const original = makeLog('message|part', 'client', 'time')
    const collision = makeLog('part', 'client', 'time|message')
    expect(mergeLogs([original], [collision]).addedCount).toBe(0)
  })

  it('sorts only when new entries make the total divisible by ten', () => {
    const existing = Array.from({ length: 9 }, (unusedValue, index) => makeLog(String(9 - index)))
    const snapshot = [...existing]
    const result = mergeLogs(existing, [makeLog('0')])
    expect(result.logs.map(log => log.message)).toEqual(['0', '1', '2', '3', '4', '5', '6', '7', '8', '9'])
    expect(existing).toEqual(snapshot)
    expect(mergeLogs(existing, [makeLog('0'), makeLog('extra')]).logs).toEqual([...existing, makeLog('0'), makeLog('extra')])
  })

  it('sorts by client, timestamp, then message at the existing threshold', () => {
    const incoming = [makeLog('z', 'b'), makeLog('z', 'a', '2'), makeLog('z', 'a', '1'), makeLog('a', 'a', '1')]
    const existing = Array.from({ length: 6 }, (unusedValue, index) => makeLog(String(index), 'c'))
    expect(mergeLogs(existing, incoming).logs.slice(0, 4)).toEqual([incoming[3], incoming[2], incoming[1], incoming[0]])
  })

  it('retains the last ten thousand entries after merging', () => {
    const existing = Array.from({ length: 10000 }, (unusedValue, index) => makeLog(String(index)))
    const incoming = makeLog('new')
    const result = mergeLogs(existing, [incoming])
    expect(result.logs).toHaveLength(10000)
    expect(result.logs[0]).toBe(existing[1])
    expect(result.logs[9999]).toBe(incoming)
    expect(existing).toHaveLength(10000)
  })
})
