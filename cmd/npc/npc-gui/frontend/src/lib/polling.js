// Polls only while the page is visible. Hiding the window to the tray keeps the process alive, and a
// 2-second backend round trip for a window nobody can see is wasted work.
export const createVisibilityPoller = ({ task, intervalMs, doc = document }) => {
  let timer = null
  let active = false

  const isHidden = () => doc.visibilityState === 'hidden'
  const tick = () => {
    Promise.resolve(task()).catch(() => {})
  }
  const schedule = () => {
    if (timer === null) timer = setInterval(tick, intervalMs)
  }
  const halt = () => {
    if (timer !== null) {
      clearInterval(timer)
      timer = null
    }
  }
  const onVisibilityChange = () => {
    if (!active) return
    if (isHidden()) {
      halt()
    } else if (timer === null) {
      // What was on screen before the window was hidden is stale by now.
      tick()
      schedule()
    }
  }

  return {
    start() {
      if (active) return
      active = true
      doc.addEventListener('visibilitychange', onVisibilityChange)
      if (!isHidden()) schedule()
    },
    stop() {
      active = false
      doc.removeEventListener('visibilitychange', onVisibilityChange)
      halt()
    }
  }
}
