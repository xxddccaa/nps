import { describe, expect, it } from 'vitest'
import { filterLogs, formatLogsForCopy, logKey, mergeLogs } from './logs.js'

const makeLog = (message, { clientId = 'server|key', timestamp = '2026-12-01 10:00:00', seq = 1, type = 'info' } = {}) => ({
  message, clientId, timestamp, type, seq
})

describe('log merging', () => {
  it('deduplicates by client and sequence, ignoring text, time and type', () => {
    const original = makeLog('hello')
    const next = makeLog('next', { seq: 2 })
    const merged = mergeLogs([original], [{ ...original, type: 'error', message: 'edited' }, next, next])
    expect(merged.addedCount).toBe(1)
    expect(merged.logs).toEqual([original, next])
  })

  it('keeps repeated identical lines from the same second', () => {
    const lines = [1, 2, 3].map(seq => makeLog('连接服务器失败，将自动重连', { seq }))
    expect(mergeLogs([], lines)).toEqual({ logs: lines, addedCount: 3 })
    expect(mergeLogs(lines, lines).addedCount).toBe(0)
  })

  it('treats the same sequence of different clients as different lines', () => {
    const merged = mergeLogs([makeLog('a', { clientId: 'one|k' })], [makeLog('a', { clientId: 'two|k' })])
    expect(merged.addedCount).toBe(1)
  })

  it('is not fooled by delimiters inside the client id', () => {
    const merged = mergeLogs([makeLog('x', { clientId: 'a|b', seq: 1 })], [makeLog('x', { clientId: 'a', seq: 1 }), makeLog('x', { clientId: 'a|b|1', seq: 1 })])
    expect(merged.addedCount).toBe(2)
  })

  it('does not reorder or copy when nothing is added', () => {
    const existing = [makeLog('b', { seq: 2 }), makeLog('a', { seq: 1 })]
    const result = mergeLogs(existing, [makeLog('a', { seq: 1 })])
    expect(result.logs).toBe(existing)
    expect(result.addedCount).toBe(0)
    expect(mergeLogs(existing, []).logs).toBe(existing)
  })

  it('orders everything by time after every merge, whatever the arrival order', () => {
    const late = makeLog('late', { clientId: 'a', timestamp: '2026-12-01 10:00:09', seq: 9 })
    const early = makeLog('early', { clientId: 'b', timestamp: '2026-12-01 10:00:01', seq: 1 })
    const middle = makeLog('middle', { clientId: 'a', timestamp: '2026-12-01 10:00:05', seq: 5 })
    const first = mergeLogs([], [late, early])
    expect(first.logs.map(log => log.message)).toEqual(['early', 'late'])
    const second = mergeLogs(first.logs, [middle])
    expect(second.logs.map(log => log.message)).toEqual(['early', 'middle', 'late'])
    const third = mergeLogs(second.logs, [makeLog('x', { clientId: 'c', timestamp: '2026-12-01 10:00:07', seq: 1 })])
    expect(third.logs.map(log => log.message)).toEqual(['early', 'middle', 'x', 'late'])
  })

  it('orders lines of one client and second by sequence', () => {
    const lines = [3, 1, 2].map(seq => makeLog(`line ${seq}`, { seq }))
    expect(mergeLogs([], lines).logs.map(log => log.message)).toEqual(['line 1', 'line 2', 'line 3'])
  })

  it('breaks ties between clients deterministically', () => {
    const a = makeLog('a', { clientId: 'a|k', seq: 7 })
    const b = makeLog('b', { clientId: 'b|k', seq: 3 })
    expect(mergeLogs([], [b, a]).logs).toEqual(mergeLogs([], [a, b]).logs)
  })

  it('does not mutate its inputs', () => {
    const existing = [makeLog('b', { seq: 2, timestamp: '2026-12-01 10:00:02' })]
    const snapshot = [...existing]
    const incoming = [makeLog('a', { seq: 1, timestamp: '2026-12-01 10:00:01' })]
    mergeLogs(existing, incoming)
    expect(existing).toEqual(snapshot)
    expect(incoming).toHaveLength(1)
  })

  it('retains the newest ten thousand entries by time', () => {
    const existing = Array.from({ length: 10000 }, (unused, index) =>
      makeLog(String(index), { seq: index + 1, timestamp: `2026-12-01 10:${String(Math.floor(index / 60) % 60).padStart(2, '0')}:${String(index % 60).padStart(2, '0')}` }))
    const incoming = makeLog('newest', { seq: 20000, timestamp: '2026-12-01 23:59:59' })
    const old = makeLog('ancient', { seq: 20001, timestamp: '2020-01-01 00:00:00' })
    const result = mergeLogs(existing, [incoming, old])
    expect(result.logs).toHaveLength(10000)
    expect(result.logs.at(-1)).toBe(incoming)
    expect(result.logs.some(log => log.message === 'ancient')).toBe(false)
    expect(existing).toHaveLength(10000)
  })
})

describe('log keys', () => {
  it('is unique per client and sequence', () => {
    expect(logKey(makeLog('x', { clientId: 'a|b', seq: 1 }))).not.toBe(logKey(makeLog('x', { clientId: 'a', seq: 1 })))
    expect(logKey(makeLog('x', { seq: 1 }))).toBe(logKey(makeLog('y', { seq: 1 })))
  })
})

describe('log filtering', () => {
  const logs = [
    makeLog('连接服务器 Failed', { clientId: 'one|k', seq: 1 }),
    makeLog('客户端连接成功', { clientId: 'one|k', seq: 2, type: 'success' }),
    makeLog('dial tcp: refused', { clientId: 'two|k', seq: 1, type: 'error' })
  ]

  it('returns the same array when no filter is set', () => {
    expect(filterLogs(logs, { clientId: '', query: '' })).toBe(logs)
    expect(filterLogs(logs, { clientId: '', query: '   ' })).toBe(logs)
  })

  it('filters by client', () => {
    expect(filterLogs(logs, { clientId: 'two|k', query: '' }).map(log => log.seq)).toEqual([1])
    expect(filterLogs(logs, { clientId: 'two|k', query: '' })[0].message).toBe('dial tcp: refused')
  })

  it('searches messages without regard to case or surrounding space', () => {
    expect(filterLogs(logs, { clientId: '', query: ' failed ' })).toEqual([logs[0]])
    expect(filterLogs(logs, { clientId: '', query: '成功' })).toEqual([logs[1]])
  })

  it('treats the query as plain text, not a pattern', () => {
    expect(filterLogs(logs, { clientId: '', query: '.*' })).toEqual([])
    expect(filterLogs(logs, { clientId: '', query: 'tcp: ref' })).toEqual([logs[2]])
  })

  it('matches the level name and the timestamp as well', () => {
    expect(filterLogs(logs, { clientId: '', query: 'error' })).toEqual([logs[2]])
    expect(filterLogs(logs, { clientId: '', query: '10:00:00' })).toEqual(logs)
  })

  it('combines client and query', () => {
    expect(filterLogs(logs, { clientId: 'one|k', query: 'tcp' })).toEqual([])
  })
})

describe('copying logs', () => {
  const clients = [{ name: '办公室', addr: 'srv:8024', key: 'secret-key-1' }]

  it('writes one line per entry with time, level and the client name', () => {
    const text = formatLogsForCopy([
      makeLog('hello', { clientId: 'srv:8024|secret-key-1', seq: 1 }),
      makeLog('boom', { clientId: 'srv:8024|secret-key-1', seq: 2, type: 'error' })
    ], clients)
    expect(text).toBe('2026-12-01 10:00:00 [info] 办公室: hello\n2026-12-01 10:00:00 [error] 办公室: boom')
  })

  it('never writes the client id, which contains the key', () => {
    const text = formatLogsForCopy([makeLog('x', { clientId: 'srv:8024|secret-key-1' }), makeLog('y', { clientId: 'gone:1|other-secret' })], clients)
    expect(text).not.toContain('secret-key-1')
    expect(text).not.toContain('other-secret')
    expect(text).toContain('gone:1')
  })

  it('returns an empty string for no entries', () => {
    expect(formatLogsForCopy([], clients)).toBe('')
  })
})
