export const getClientId = (addr, key) => `${addr}|${key}`

export const parseShortcutCommand = (command) => {
  const input = command.trim()
  if (!input) return { input, error: '请输入快捷启动命令' }
  if (input.length <= 10 || input.includes('|')) {
    return { input, error: '快捷启动命令格式错误' }
  }
  return { input, error: '' }
}

export const validateManualShortcut = (form, clients) => {
  if (!form.addr || !form.addr.trim()) return '请输入连接地址'
  if (!form.key || !form.key.trim()) return '请输入密钥'
  const clientId = getClientId(form.addr.trim(), form.key.trim())
  if (clients.some(client => getClientId(client.addr, client.key) === clientId)) {
    return '该客户端已存在，不能重复添加'
  }
  return ''
}

export const shouldRestoreClientStates = (hasRestored, rememberClientState) =>
  !hasRestored && rememberClientState

export const shouldRestoreClient = (client, states) =>
  states[getClientId(client.addr, client.key)] === 'connected' && client.status !== 'connected'
