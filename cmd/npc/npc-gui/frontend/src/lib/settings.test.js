import { describe, expect, it } from 'vitest'
import { normalizeSettings } from './settings.js'

describe('settings normalization', () => {
  it('uses defaults for absent or incorrectly typed fields', () => {
    const defaults = { startupEnabled: true, rememberClientState: true, logDir: '', themeMode: 'auto' }
    expect(normalizeSettings({})).toEqual(defaults)
    expect(normalizeSettings({ startupEnabled: 0, rememberClientState: 'false', logDir: 42, themeMode: 'system' })).toEqual(defaults)
  })

  it.each(['auto', 'light', 'dark'])('preserves explicit false values and the %s theme', (themeMode) => {
    const settings = { startupEnabled: false, rememberClientState: false, logDir: '/custom/logs', themeMode }
    expect(normalizeSettings(settings)).toEqual(settings)
  })

  it('preserves whitespace paths and does not mutate input', () => {
    const settings = Object.freeze({ logDir: '   ', themeMode: 'DARK' })
    expect(normalizeSettings(settings)).toEqual({ startupEnabled: true, rememberClientState: true, logDir: '   ', themeMode: 'auto' })
  })

  it('retains failure for null settings so the caller can fall back', () => {
    expect(() => normalizeSettings(null)).toThrow(TypeError)
  })
})
