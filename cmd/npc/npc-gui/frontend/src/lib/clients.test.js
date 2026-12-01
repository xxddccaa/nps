import { describe, expect, it } from 'vitest'
import {
  getClientId,
  parseShortcutCommand,
  shouldRestoreClient,
  shouldRestoreClientStates,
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
    ['0123456789', '快捷启动命令格式错误'],
    ['server:8024|secret', '快捷启动命令格式错误'],
    ['01234567890', ''],
    ['not base64!', '']
  ])('retains current validation for %j', (command, error) => {
    expect(parseShortcutCommand(command)).toEqual({ input: command.trim(), error })
  })

  it('trims surrounding whitespace before forwarding', () => {
    expect(parseShortcutCommand('  01234567890\n')).toEqual({ input: '01234567890', error: '' })
  })
})

describe('manual shortcut validation', () => {
  const client = { addr: 'server:8024', key: 'secret' }

  it('checks the address before the key', () => {
    expect(validateManualShortcut({ addr: ' ', key: '' }, [])).toBe('请输入连接地址')
    expect(validateManualShortcut({ addr: client.addr, key: ' ' }, [])).toBe('请输入密钥')
  })

  it('trims the submitted identity but not stored identities', () => {
    const form = { addr: ' server:8024 ', key: ' secret ' }
    expect(validateManualShortcut(form, [client])).toBe('该客户端已存在，不能重复添加')
    expect(validateManualShortcut(form, [form])).toBe('')
  })

  it('does not require a display name', () => {
    expect(validateManualShortcut({ ...client, name: '' }, [])).toBe('')
  })
})

describe('client state restoration', () => {
  it.each([
    [false, false, false],
    [false, true, true],
    [true, false, false],
    [true, true, false]
  ])('restores once only when remembering is enabled', (hasRestored, remember, expected) => {
    expect(shouldRestoreClientStates(hasRestored, remember)).toBe(expected)
  })

  it.each([
    ['stopped', 'connected', true],
    ['connecting', 'connected', true],
    ['connected', 'connected', false],
    ['stopped', 'connecting', false],
    ['stopped', undefined, false]
  ])('retains restoration decisions for %s and %s', (status, savedStatus, expected) => {
    const client = { addr: 'server', key: 'secret', status }
    expect(shouldRestoreClient(client, { 'server|secret': savedStatus })).toBe(expected)
  })
})
