import { afterEach, describe, expect, it, vi } from 'vitest'

vi.mock('@wailsio/runtime', () => ({ Clipboard: { SetText: vi.fn() } }))

const load = async () => ({
  runtime: (await import('@wailsio/runtime')).Clipboard,
  copyText: (await import('./clipboard.js')).copyText
})

describe('copyText', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.clearAllMocks()
  })

  it('uses the Wails clipboard first', async () => {
    const { runtime, copyText } = await load()
    runtime.SetText.mockResolvedValue(undefined)
    const write = vi.fn()
    vi.stubGlobal('navigator', { clipboard: { writeText: write } })
    await copyText('secret')
    expect(runtime.SetText).toHaveBeenCalledWith('secret')
    expect(write).not.toHaveBeenCalled()
  })

  it('falls back to the browser clipboard when the runtime call fails', async () => {
    const { runtime, copyText } = await load()
    runtime.SetText.mockRejectedValue(new Error('no runtime'))
    const write = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', { clipboard: { writeText: write } })
    await copyText('secret')
    expect(write).toHaveBeenCalledWith('secret')
  })

  it('reports the original failure when nothing can copy', async () => {
    const { runtime, copyText } = await load()
    runtime.SetText.mockRejectedValue(new Error('no runtime'))
    vi.stubGlobal('navigator', {})
    await expect(copyText('secret')).rejects.toThrow('no runtime')
  })
})
