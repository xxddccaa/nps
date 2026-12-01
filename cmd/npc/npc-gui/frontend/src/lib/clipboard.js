import { Clipboard } from '@wailsio/runtime'

// The Wails clipboard works without a user-gesture/focus requirement, which navigator.clipboard
// imposes inside WebView2; the browser API stays as the fallback for plain-browser debugging.
export const copyText = async (text) => {
  try {
    await Clipboard.SetText(text)
    return
  } catch (error) {
    if (!navigator.clipboard || typeof navigator.clipboard.writeText !== 'function') throw error
  }
  await navigator.clipboard.writeText(text)
}
