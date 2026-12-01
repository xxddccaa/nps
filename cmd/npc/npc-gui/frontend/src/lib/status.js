const LABELS = {
  connected: '已连接',
  connecting: '连接中',
  auth_failed: '认证失败',
  network_failed: '网络失败',
  stopped: '已停止'
}

const BADGE_CLASSES = {
  connected: 'badge-success',
  connecting: 'badge-warning',
  network_failed: 'badge-warning',
  auth_failed: 'badge-danger'
}

export const getStatusLabel = (status) => LABELS[status] || LABELS.stopped

export const statusBadgeClass = (status) => BADGE_CLASSES[status] || 'badge-muted'

// A client in any state but "stopped" still owns a run on the backend, so the switch stays on and
// flipping it stops that run.
export const isClientActive = (status) => status !== 'stopped'
