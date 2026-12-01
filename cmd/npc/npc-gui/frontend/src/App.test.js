import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { JSDOM } from 'jsdom'
import { App as AppAPI } from '../bindings/npc-gui/index.js'
import App from './App.vue'

vi.mock('../bindings/npc-gui/index.js', () => ({
  App: {
    GetShortcuts: vi.fn().mockResolvedValue([{ name: 'test', addr: 'server', key: 'secret', status: 'stopped', tls: false }]),
    GetGuiSettings: vi.fn().mockResolvedValue({ startupEnabled: false, rememberClientState: false, logDir: '/test/logs', themeMode: 'light' }),
    GetDefaultLogDir: vi.fn().mockResolvedValue('/default/logs'),
    TakeStoreNotice: vi.fn().mockResolvedValue(''),
    GetAppVersion: vi.fn().mockResolvedValue('test-version'),
    SaveGuiSettings: vi.fn().mockResolvedValue(undefined),
    CheckForUpdate: vi.fn().mockResolvedValue({ updateAvailable: false }),
    AddShortcutFromBase64: vi.fn().mockResolvedValue(undefined),
    AddShortcut: vi.fn().mockResolvedValue(undefined),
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

  it('forwards trimmed commands using the existing length-only screening', async () => {
    wrapper = mount(App)
    await flushPromises()
    wrapper.vm.commandInput = '  not base64!  '
    await wrapper.vm.addConnection()
    expect(AppAPI.AddShortcutFromBase64).toHaveBeenCalledWith('not base64!')
    expect(wrapper.vm.commandInput).toBe('')
    expect(wrapper.vm.message.text).toBe('连接已添加')
  })

  it('rejects delimiter commands before calling the backend', async () => {
    wrapper = mount(App)
    await flushPromises()
    wrapper.vm.commandInput = 'server:8024|secret'
    await wrapper.vm.addConnection()
    expect(AppAPI.AddShortcutFromBase64).not.toHaveBeenCalled()
    expect(wrapper.vm.message.text).toBe('快捷启动命令格式错误')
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
