import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { JSDOM } from 'jsdom'
import { App as AppAPI } from '../bindings/npc-gui/index.js'
import App from './App.vue'
import { copyText } from './lib/clipboard.js'

vi.mock('./lib/clipboard.js', () => ({ copyText: vi.fn().mockResolvedValue(undefined) }))

vi.mock('../bindings/npc-gui/index.js', () => ({
  App: {
    GetShortcuts: vi.fn().mockResolvedValue([{ name: 'test', addr: 'server', key: 'secret', status: 'stopped', tls: false }]),
    GetGuiSettings: vi.fn().mockResolvedValue({ startupEnabled: false, rememberClientState: false, logDir: '/test/logs', themeMode: 'light' }),
    GetDefaultLogDir: vi.fn().mockResolvedValue('/default/logs'),
    GetConnectionLogs: vi.fn().mockResolvedValue([]),
    ClearConnectionLogs: vi.fn().mockResolvedValue(undefined),
    OpenLogDirectory: vi.fn().mockResolvedValue(undefined),
    TakeStoreNotice: vi.fn().mockResolvedValue(''),
    GetAppVersion: vi.fn().mockResolvedValue('test-version'),
    SaveGuiSettings: vi.fn().mockResolvedValue(undefined),
    CheckForUpdate: vi.fn().mockResolvedValue({ updateAvailable: false }),
    AddShortcutFromBase64: vi.fn().mockResolvedValue({ shortcut: { name: 'added', addr: 'added:8024', key: 'added-key', tls: true }, warning: '' }),
    AddShortcut: vi.fn().mockResolvedValue({ shortcut: { name: 'm', addr: 'm:1', key: 'k' }, warning: '' }),
    UpdateShortcut: vi.fn().mockResolvedValue({ shortcut: { name: 'e', addr: 'e:1', key: 'k' }, warning: '' }),
    ToggleClient: vi.fn().mockResolvedValue(undefined)
  }
}))

describe('App helper integration', () => {
  let wrapper
  let storageWindow
  let consoleLogSpy

  beforeEach(() => {
    vi.useFakeTimers()
    vi.clearAllMocks()
    consoleLogSpy = vi.spyOn(console, 'log').mockImplementation(() => {})
    storageWindow = new JSDOM('', { url: 'http://localhost' }).window
    vi.stubGlobal('localStorage', storageWindow.localStorage)
    vi.stubGlobal('matchMedia', vi.fn(() => ({
      matches: false,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn()
    })))
    localStorage.clear()
  })

  afterEach(() => {
    wrapper?.unmount()
    vi.clearAllTimers()
    vi.useRealTimers()
    localStorage.clear()
    storageWindow?.close()
    vi.unstubAllGlobals()
    consoleLogSpy?.mockRestore()
    document.documentElement.removeAttribute('data-theme')
  })

  it('renders backend settings and client identities', async () => {
    wrapper = mount(App)
    await flushPromises()
    expect(wrapper.vm.startupEnabled).toBe(false)
    expect(wrapper.vm.rememberClientState).toBe(false)
    expect(wrapper.vm.logDir).toBe('/test/logs')
    expect(wrapper.vm.themeMode).toBe('light')
    expect(wrapper.vm.getClientId('server', 'secret')).toBe('server|secret')
    expect(wrapper.text()).toContain('test')
    expect(AppAPI.ToggleClient).not.toHaveBeenCalled()
  })

  it('leaves restoring remembered clients to the backend', async () => {
    AppAPI.GetGuiSettings.mockResolvedValueOnce({ startupEnabled: true, rememberClientState: true, logDir: '/test/logs', themeMode: 'auto' })
    wrapper = mount(App)
    await flushPromises()
    expect(wrapper.vm.rememberClientState).toBe(true)
    expect(AppAPI.ToggleClient).not.toHaveBeenCalled()
  })

  it('saves both switches as chosen and shows the saved state', async () => {
    wrapper = mount(App)
    await flushPromises()
    wrapper.vm.startupEnabled = false
    wrapper.vm.rememberClientState = false
    await wrapper.vm.saveSettings()
    expect(AppAPI.SaveGuiSettings).toHaveBeenCalledWith({ startupEnabled: false, rememberClientState: false, logDir: '/test/logs', themeMode: 'light' })
    expect(wrapper.vm.message.text).toBe('设置已保存')
  })

  it('reloads the real settings and reports the reason when saving fails', async () => {
    wrapper = mount(App)
    await flushPromises()
    const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {})
    AppAPI.SaveGuiSettings.mockRejectedValueOnce(new Error('启用开机启动失败: 注册表被拒绝'))
    AppAPI.GetGuiSettings.mockResolvedValueOnce({ startupEnabled: false, rememberClientState: true, logDir: '/test/logs', themeMode: 'light' })
    wrapper.vm.startupEnabled = true
    await wrapper.vm.saveSettings()
    await flushPromises()
    expect(wrapper.vm.message.text).toBe('保存设置失败: 启用开机启动失败: 注册表被拒绝')
    expect(wrapper.vm.startupEnabled).toBe(false)
    errorSpy.mockRestore()
  })

  it('shows the one-time notice when the backend recovered a corrupt store', async () => {
    AppAPI.TakeStoreNotice.mockResolvedValueOnce('客户端配置文件已损坏，原文件已备份为 npc_data.json.corrupt-1')
    wrapper = mount(App)
    await flushPromises()
    expect(wrapper.vm.message).toEqual({ text: '客户端配置文件已损坏，原文件已备份为 npc_data.json.corrupt-1', type: 'error' })
    await vi.advanceTimersByTimeAsync(4000)
    expect(wrapper.vm.message).not.toBeNull()
  })

  it('reports a failing shortcut load once instead of every poll', async () => {
    const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {})
    AppAPI.GetShortcuts.mockRejectedValue(new Error('读取客户端配置文件失败: 拒绝访问'))
    wrapper = mount(App)
    await flushPromises()
    expect(wrapper.vm.message.text).toBe('加载客户端失败: 读取客户端配置文件失败: 拒绝访问')
    wrapper.vm.message = null
    await vi.advanceTimersByTimeAsync(2000)
    expect(wrapper.vm.message).toBeNull()
    errorSpy.mockRestore()
    AppAPI.GetShortcuts.mockResolvedValue([{ name: 'test', addr: 'server', key: 'secret', status: 'stopped', tls: false }])
  })

  it('masks the key on the card and copies the real key on demand', async () => {
    AppAPI.GetShortcuts.mockResolvedValueOnce([{ name: 'test', addr: 'server:8024', key: '0123456789abcdef', status: 'stopped', tls: false }])
    wrapper = mount(App)
    await flushPromises()
    const card = wrapper.find('.client-card')
    expect(card.text()).not.toContain('0123456789abcdef')
    expect(card.text()).not.toContain('23456789ab')
    expect(card.text()).toContain('01••••••••ef')
    await card.find('.btn-copy').trigger('click')
    await flushPromises()
    expect(copyText).toHaveBeenCalledWith('0123456789abcdef')
    expect(wrapper.vm.message).toEqual({ text: '密钥已复制', type: 'success' })
  })

  it('tells the user when copying fails', async () => {
    const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {})
    copyText.mockRejectedValueOnce(new Error('denied'))
    wrapper = mount(App)
    await flushPromises()
    await wrapper.vm.copyKey({ key: 'secret' })
    expect(wrapper.vm.message).toEqual({ text: '复制失败: denied', type: 'error' })
    errorSpy.mockRestore()
  })

  it('adds and connects a quick command, forwarding the trimmed text to the backend', async () => {
    wrapper = mount(App)
    await flushPromises()
    wrapper.vm.commandInput = '  nps:n|server:8024|k|true  '
    await wrapper.vm.addConnection()
    expect(AppAPI.AddShortcutFromBase64).toHaveBeenCalledWith('nps:n|server:8024|k|true')
    expect(AppAPI.ToggleClient).toHaveBeenCalledWith('added', 'added:8024', 'added-key', true, true)
    expect(wrapper.vm.commandInput).toBe('')
    expect(wrapper.vm.message).toEqual({ text: '已添加并连接', type: 'success' })
  })

  it('shows the backend error in Chinese and keeps the input when the command is rejected', async () => {
    const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {})
    AppAPI.AddShortcutFromBase64.mockRejectedValueOnce(new Error('快捷启动命令不是有效的 Base64'))
    wrapper = mount(App)
    await flushPromises()
    wrapper.vm.commandInput = 'garbage'
    await wrapper.vm.addConnection()
    expect(wrapper.vm.message).toEqual({ text: '快捷启动命令不是有效的 Base64', type: 'error' })
    expect(wrapper.vm.commandInput).toBe('garbage')
    expect(AppAPI.ToggleClient).not.toHaveBeenCalled()
    errorSpy.mockRestore()
  })

  it('does not call the backend for an empty command', async () => {
    wrapper = mount(App)
    await flushPromises()
    wrapper.vm.commandInput = '   '
    await wrapper.vm.addConnection()
    expect(AppAPI.AddShortcutFromBase64).not.toHaveBeenCalled()
    expect(wrapper.vm.message.text).toBe('请输入快捷启动命令')
  })

  it('warns when the key is already used with another address, but still adds and connects', async () => {
    AppAPI.AddShortcutFromBase64.mockResolvedValueOnce({
      shortcut: { name: 'b', addr: 'b:1', key: 'shared', tls: false },
      warning: '该密钥已被客户端“a”(a:1)使用'
    })
    wrapper = mount(App)
    await flushPromises()
    wrapper.vm.commandInput = 'nps:b|b:1|shared|false'
    await wrapper.vm.addConnection()
    expect(AppAPI.ToggleClient).toHaveBeenCalledWith('b', 'b:1', 'shared', false, true)
    expect(wrapper.vm.message.type).toBe('warning')
    expect(wrapper.vm.message.text).toContain('该密钥已被客户端“a”(a:1)使用')
  })

  it('reports an added but not started client when connecting fails', async () => {
    const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {})
    AppAPI.ToggleClient.mockRejectedValueOnce(new Error('boom'))
    wrapper = mount(App)
    await flushPromises()
    wrapper.vm.commandInput = 'nps:n|server:8024|k|false'
    await wrapper.vm.addConnection()
    expect(wrapper.vm.message).toEqual({ text: '已添加，但启动失败: boom', type: 'error' })
    errorSpy.mockRestore()
  })

  describe('manual add and edit dialog', () => {
    const fill = (vm, form) => { vm.manualForm = { name: '', addr: '', key: '', tls: false, ...form } }

    it('validates in the dialog without calling the backend', async () => {
      AppAPI.GetShortcuts.mockResolvedValueOnce([{ name: 'test', addr: 'server:8024', key: 'secret', status: 'stopped', tls: false }])
      wrapper = mount(App)
      await flushPromises()
      wrapper.vm.showManualAddDialog()
      for (const [form, error] of [
        [{ name: ' ', addr: 'h:1', key: 'k' }, '请填写名称'],
        [{ name: 'n', addr: 'h', key: 'k' }, '连接地址缺少端口，格式为 主机:端口'],
        [{ name: 'n', addr: 'h:99999', key: 'k' }, '端口必须是 1 到 65535 之间的数字'],
        [{ name: 'n', addr: 'h:1', key: ' ' }, '请填写密钥'],
        [{ name: 'n', addr: 'server:8024', key: 'secret' }, '该客户端已存在，不能重复添加']
      ]) {
        fill(wrapper.vm, form)
        await wrapper.vm.submitManualAdd()
        expect(wrapper.vm.manualFormError).toBe(error)
      }
      expect(AppAPI.AddShortcut).not.toHaveBeenCalled()
    })

    it('adds a trimmed entry', async () => {
      wrapper = mount(App)
      await flushPromises()
      wrapper.vm.showManualAddDialog()
      fill(wrapper.vm, { name: ' n ', addr: ' h:1 ', key: ' k ', tls: true })
      await wrapper.vm.submitManualAdd()
      expect(AppAPI.AddShortcut).toHaveBeenCalledWith(JSON.stringify({ name: 'n', addr: 'h:1', key: 'k', tls: true }))
      expect(wrapper.vm.showManualDialog).toBe(false)
      expect(wrapper.vm.message).toEqual({ text: '客户端已添加', type: 'success' })
    })

    it('keeps the dialog open and shows the backend reason when adding fails', async () => {
      const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {})
      AppAPI.AddShortcut.mockRejectedValueOnce(new Error('该客户端已被添加'))
      wrapper = mount(App)
      await flushPromises()
      wrapper.vm.showManualAddDialog()
      fill(wrapper.vm, { name: 'n', addr: 'h:1', key: 'k' })
      await wrapper.vm.submitManualAdd()
      expect(wrapper.vm.showManualDialog).toBe(true)
      expect(wrapper.vm.manualFormError).toBe('添加失败: 该客户端已被添加')
      errorSpy.mockRestore()
    })

    it('keeps the log filter on a client whose address was edited', async () => {
      wrapper = mount(App)
      await flushPromises()
      wrapper.vm.selectedClientId = 'server|secret'
      wrapper.vm.showEditDialog({ name: 'test', addr: 'server', key: 'secret', tls: false })
      fill(wrapper.vm, { name: 'test', addr: 'server:9000', key: 'secret' })
      await wrapper.vm.submitManualAdd()
      expect(wrapper.vm.selectedClientId).toBe('server:9000|secret')
      wrapper.vm.selectedClientId = 'unrelated|k'
      wrapper.vm.showEditDialog({ name: 'test', addr: 'server', key: 'secret', tls: false })
      fill(wrapper.vm, { name: 'test', addr: 'server:9001', key: 'secret' })
      await wrapper.vm.submitManualAdd()
      expect(wrapper.vm.selectedClientId).toBe('unrelated|k')
    })

    it('edits an existing client in place through UpdateShortcut', async () => {
      wrapper = mount(App)
      await flushPromises()
      wrapper.vm.showEditDialog({ name: 'test', addr: 'server', key: 'secret', tls: false })
      expect(wrapper.vm.manualForm).toEqual({ name: 'test', addr: 'server', key: 'secret', tls: false })
      expect(wrapper.vm.editingTarget).toEqual({ addr: 'server', key: 'secret' })
      // Wrong host:port is rejected before the call, and the entry may keep its own identity.
      fill(wrapper.vm, { name: 'renamed', addr: 'server', key: 'secret' })
      await wrapper.vm.submitManualAdd()
      expect(wrapper.vm.manualFormError).toBe('连接地址缺少端口，格式为 主机:端口')
      fill(wrapper.vm, { name: 'renamed', addr: 'server:8024', key: 'secret', tls: true })
      await wrapper.vm.submitManualAdd()
      expect(AppAPI.UpdateShortcut).toHaveBeenCalledWith('server', 'secret', JSON.stringify({ name: 'renamed', addr: 'server:8024', key: 'secret', tls: true }))
      expect(AppAPI.AddShortcut).not.toHaveBeenCalled()
      expect(wrapper.vm.editingTarget).toBeNull()
      expect(wrapper.vm.message).toEqual({ text: '已保存', type: 'success' })
    })
  })

  describe('log page', () => {
    const entry = (message, seq, extra = {}) => ({ message, seq, clientId: 'server|secret', timestamp: '2026-12-01 10:00:00', type: 'info', ...extra })

    const openLogs = async () => {
      wrapper = mount(App)
      await flushPromises()
      wrapper.vm.activeView = 'logs'
      await flushPromises()
    }

    it('shows repeated identical lines and keeps them in time order', async () => {
      AppAPI.GetConnectionLogs.mockResolvedValue([
        entry('连接服务器失败，将自动重连', 3, { timestamp: '2026-12-01 10:00:03' }),
        entry('连接服务器失败，将自动重连', 1),
        entry('连接服务器失败，将自动重连', 2)
      ])
      await openLogs()
      const rows = wrapper.findAll('.log-item')
      expect(rows).toHaveLength(3)
      expect(wrapper.vm.allLogs.map(log => log.seq)).toEqual([1, 2, 3])
      AppAPI.GetConnectionLogs.mockResolvedValue([])
    })

    it('filters by search text and offers to copy only what is shown', async () => {
      AppAPI.GetConnectionLogs.mockResolvedValue([entry('alpha line', 1), entry('beta line', 2), entry('boom', 3, { type: 'error' })])
      await openLogs()
      wrapper.vm.logQuery = 'LINE'
      await flushPromises()
      expect(wrapper.findAll('.log-item')).toHaveLength(2)
      await wrapper.vm.copyAllLogs()
      expect(copyText).toHaveBeenCalledWith('2026-12-01 10:00:00 [info] test: alpha line\n2026-12-01 10:00:00 [info] test: beta line')
      expect(wrapper.vm.message.text).toBe('已复制 2 条日志')
      wrapper.vm.logQuery = 'nothing matches'
      await flushPromises()
      expect(wrapper.text()).toContain('没有匹配的日志')
      AppAPI.GetConnectionLogs.mockResolvedValue([])
    })

    it('never puts the client id or key on the clipboard', async () => {
      AppAPI.GetConnectionLogs.mockResolvedValue([entry('hello', 1)])
      await openLogs()
      await wrapper.vm.copyAllLogs()
      expect(copyText.mock.calls.at(-1)[0]).not.toContain('secret')
      AppAPI.GetConnectionLogs.mockResolvedValue([])
    })

    it('opens the log directory and reports a failure', async () => {
      const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {})
      await openLogs()
      await wrapper.vm.openLogDirectory()
      expect(AppAPI.OpenLogDirectory).toHaveBeenCalledTimes(1)
      AppAPI.OpenLogDirectory.mockRejectedValueOnce(new Error('打开日志目录失败: no file manager'))
      await wrapper.vm.openLogDirectory()
      expect(wrapper.vm.message).toEqual({ text: '打开日志目录失败: no file manager', type: 'error' })
      errorSpy.mockRestore()
    })

    it('clears one client without dropping the others from view', async () => {
      AppAPI.GetShortcuts.mockResolvedValue([
        { name: 'test', addr: 'server', key: 'secret', status: 'stopped', tls: false },
        { name: 'two', addr: 'other', key: 'k2', status: 'stopped', tls: false }
      ])
      AppAPI.GetConnectionLogs.mockImplementation(async (id) => [entry(`log of ${id}`, 1, { clientId: id })])
      await openLogs()
      expect(wrapper.vm.allLogs).toHaveLength(2)
      wrapper.vm.selectedClientId = 'server|secret'
      const cleared = wrapper.vm.clearLogs()
      await flushPromises()
      wrapper.vm.confirmOk()
      await cleared
      expect(AppAPI.ClearConnectionLogs).toHaveBeenCalledTimes(1)
      expect(AppAPI.ClearConnectionLogs).toHaveBeenCalledWith('server|secret')
      expect(wrapper.vm.allLogs.map(log => log.clientId)).toEqual(['other|k2'])
      AppAPI.GetConnectionLogs.mockReset()
      AppAPI.GetConnectionLogs.mockResolvedValue([])
      AppAPI.GetShortcuts.mockResolvedValue([{ name: 'test', addr: 'server', key: 'secret', status: 'stopped', tls: false }])
    })
  })

  describe('client polling', () => {
    let visibility
    const setVisibility = (state) => {
      visibility = state
      document.dispatchEvent(new Event('visibilitychange'))
    }

    beforeEach(() => {
      visibility = 'visible'
      Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => visibility })
    })

    afterEach(() => {
      delete document.visibilityState
    })

    it('polls every two seconds, pauses while hidden and refreshes when shown', async () => {
      wrapper = mount(App)
      await flushPromises()
      const base = AppAPI.GetShortcuts.mock.calls.length
      await vi.advanceTimersByTimeAsync(4000)
      expect(AppAPI.GetShortcuts.mock.calls.length).toBe(base + 2)

      setVisibility('hidden')
      await vi.advanceTimersByTimeAsync(60000)
      expect(AppAPI.GetShortcuts.mock.calls.length).toBe(base + 2)

      setVisibility('visible')
      await flushPromises()
      expect(AppAPI.GetShortcuts.mock.calls.length).toBe(base + 3)
    })

    it('stops polling after unmount', async () => {
      wrapper = mount(App)
      await flushPromises()
      wrapper.unmount()
      wrapper = null
      const after = AppAPI.GetShortcuts.mock.calls.length
      await vi.advanceTimersByTimeAsync(10000)
      expect(AppAPI.GetShortcuts.mock.calls.length).toBe(after)
    })
  })
})
