export const getClientId = (addr, key) => `${addr}|${key}`

// Decoding and field checks live in the backend, which also accepts the plain "nps:" form that
// contains "|"; only an empty box is rejected here.
export const parseShortcutCommand = (command) => {
  const input = command.trim()
  if (!input) return { input, error: '请输入快捷启动命令' }
  return { input, error: '' }
}

const HOST_LABEL = /^[\p{L}\p{N}_]([\p{L}\p{N}_-]*[\p{L}\p{N}_])?$/u

// Mirrors the backend rules so the dialog can answer before a round trip; the backend stays
// authoritative.
export const validateAddress = (value) => {
  const addr = (value || '').trim()
  if (!addr) return '请填写连接地址，格式为 主机:端口'
  if (/[\s|]/.test(addr)) return '连接地址不能包含空白字符或竖线'
  const match = /^(?:\[([0-9a-fA-F:.]+)\]|([^:[\]]+)):([^:]*)$/.exec(addr)
  if (!match) {
    return addr.includes(':')
      ? '连接地址格式不正确，格式为 主机:端口（IPv6 需写成 [地址]:端口）'
      : '连接地址缺少端口，格式为 主机:端口'
  }
  const [, ipv6, host, port] = match
  if (!/^\d+$/.test(port) || Number(port) < 1 || Number(port) > 65535) return '端口必须是 1 到 65535 之间的数字'
  if (!ipv6 && (host.length > 253 || !host.split('.').every(label => label.length <= 63 && HOST_LABEL.test(label)))) {
    return '主机必须是有效的域名或 IP 地址'
  }
  return ''
}

// `editing` is the {addr, key} of the entry being edited, which must not collide with itself.
export const validateManualShortcut = (form, clients, editing = null) => {
  if (!form.name || !form.name.trim()) return '请填写名称'
  const addressError = validateAddress(form.addr)
  if (addressError) return addressError
  if (!form.key || !form.key.trim()) return '请填写密钥'
  if (/[\s|]/.test(form.key.trim())) return '密钥不能包含空白字符或竖线'
  const clientId = getClientId(form.addr.trim(), form.key.trim())
  const taken = clients.some(client =>
    getClientId(client.addr, client.key) === clientId &&
    !(editing && client.addr === editing.addr && client.key === editing.key))
  return taken ? '该客户端已存在，不能重复添加' : ''
}
