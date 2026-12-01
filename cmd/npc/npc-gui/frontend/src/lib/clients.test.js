import { describe, expect, it } from 'vitest'
import {
  getClientId,
  parseShortcutCommand,
  validateAddress,
  validateManualShortcut
} from './clients.js'

describe('client identity', () => {
  it('preserves whitespace and delimiter-based identity', () => {
    expect(getClientId(' server ', ' key ')).toBe(' server | key ')
    expect(getClientId('server|part', 'key')).toBe(getClientId('server', 'part|key'))
  })
})

describe('shortcut command screening', () => {
  it.each([
    ['', '请输入快捷启动命令'],
    ['   ', '请输入快捷启动命令'],
    ['nps:n|server:8024|secret|false', ''],
    ['server:8024|secret', ''],
    ['not base64!', '']
  ])('only rejects an empty box and leaves decoding to the backend: %j', (command, error) => {
    expect(parseShortcutCommand(command)).toEqual({ input: command.trim(), error })
  })

  it('trims surrounding whitespace before forwarding', () => {
    expect(parseShortcutCommand('  01234567890\n')).toEqual({ input: '01234567890', error: '' })
  })
})

describe('address validation', () => {
  it.each(['127.0.0.1:8024', 'example.com:1', 'my_host-1.example:65535', '[::1]:8024', '[2001:db8::1]:443', ' host:80 ', '服务器.中国:8024'])('accepts %s', (addr) => {
    expect(validateAddress(addr)).toBe('')
  })

  it.each([
    ['', '请填写连接地址，格式为 主机:端口'],
    ['host', '连接地址缺少端口，格式为 主机:端口'],
    ['host:', '端口必须是 1 到 65535 之间的数字'],
    ['host:0', '端口必须是 1 到 65535 之间的数字'],
    ['host:65536', '端口必须是 1 到 65535 之间的数字'],
    ['host:80a', '端口必须是 1 到 65535 之间的数字'],
    [':8024', '连接地址格式不正确，格式为 主机:端口（IPv6 需写成 [地址]:端口）'],
    ['::1:8024', '连接地址格式不正确，格式为 主机:端口（IPv6 需写成 [地址]:端口）'],
    ['ho st:80', '连接地址不能包含空白字符或竖线'],
    ['host:80|x', '连接地址不能包含空白字符或竖线'],
    ['http://host:80', '连接地址格式不正确，格式为 主机:端口（IPv6 需写成 [地址]:端口）'],
    ['-bad.example:80', '主机必须是有效的域名或 IP 地址'],
    ['bad..example:80', '主机必须是有效的域名或 IP 地址']
  ])('rejects %j', (addr, message) => {
    expect(validateAddress(addr)).toBe(message)
  })
})

describe('manual shortcut validation', () => {
  const client = { name: 'n', addr: 'server:8024', key: 'secret' }

  it('checks name, address and key in form order', () => {
    expect(validateManualShortcut({ name: ' ', addr: '', key: '' }, [])).toBe('请填写名称')
    expect(validateManualShortcut({ name: 'n', addr: ' ', key: '' }, [])).toBe('请填写连接地址，格式为 主机:端口')
    expect(validateManualShortcut({ name: 'n', addr: client.addr, key: ' ' }, [])).toBe('请填写密钥')
    expect(validateManualShortcut({ name: 'n', addr: client.addr, key: 'a|b' }, [])).toBe('密钥不能包含空白字符或竖线')
  })

  it('trims the submitted identity but not stored identities', () => {
    const form = { name: 'x', addr: ' server:8024 ', key: ' secret ' }
    expect(validateManualShortcut(form, [client])).toBe('该客户端已存在，不能重复添加')
    expect(validateManualShortcut(form, [{ ...form }])).toBe('')
  })

  it('lets an edited entry keep its own identity but not take another one', () => {
    const other = { name: 'o', addr: 'other:1', key: 'k2' }
    const editing = { addr: client.addr, key: client.key }
    expect(validateManualShortcut({ ...client, name: 'renamed' }, [client, other], editing)).toBe('')
    expect(validateManualShortcut({ name: 'n', addr: 'other:1', key: 'k2' }, [client, other], editing)).toBe('该客户端已存在，不能重复添加')
  })
})
