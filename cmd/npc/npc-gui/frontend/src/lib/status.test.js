import { describe, expect, it } from 'vitest'
import { getStatusLabel, isClientActive, statusBadgeClass } from './status.js'

describe('client status presentation', () => {
  it.each([
    ['connected', '已连接', 'badge-success'],
    ['connecting', '连接中', 'badge-warning'],
    ['network_failed', '网络失败', 'badge-warning'],
    ['auth_failed', '认证失败', 'badge-danger'],
    ['stopped', '已停止', 'badge-muted']
  ])('shows %s as %s', (status, label, badge) => {
    expect(getStatusLabel(status)).toBe(label)
    expect(statusBadgeClass(status)).toBe(badge)
  })

  it('treats missing or unknown status as stopped', () => {
    expect(getStatusLabel(undefined)).toBe('已停止')
    expect(statusBadgeClass('weird')).toBe('badge-muted')
  })

  it('keeps failed clients switched on until the user stops them', () => {
    expect(isClientActive('stopped')).toBe(false)
    for (const status of ['connected', 'connecting', 'auth_failed', 'network_failed']) {
      expect(isClientActive(status)).toBe(true)
    }
  })
})
