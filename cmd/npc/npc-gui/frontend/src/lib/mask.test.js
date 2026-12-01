import { describe, expect, it } from 'vitest'
import { maskKey } from './mask.js'

describe('key masking', () => {
  it('hides short keys completely without revealing their length', () => {
    expect(maskKey('abc')).toBe(maskKey('abcdefghij'))
    expect(maskKey('abcdefghij')).not.toContain('a')
  })

  it('keeps only both ends of long keys', () => {
    const masked = maskKey('0123456789abcdef')
    expect(masked.startsWith('01')).toBe(true)
    expect(masked.endsWith('ef')).toBe(true)
    expect(masked).not.toContain('2345')
    expect(masked).not.toContain('89ab')
  })

  it('tolerates missing values', () => {
    expect(maskKey('')).toBe('')
    expect(maskKey(undefined)).toBe('')
    expect(maskKey(null)).toBe('')
  })
})
