export const normalizeSettings = (settings) => ({
  startupEnabled: typeof settings.startupEnabled === 'boolean' ? settings.startupEnabled : true,
  rememberClientState: typeof settings.rememberClientState === 'boolean' ? settings.rememberClientState : true,
  logDir: typeof settings.logDir === 'string' && settings.logDir ? settings.logDir : '',
  themeMode: typeof settings.themeMode === 'string' && ['auto', 'light', 'dark'].includes(settings.themeMode)
    ? settings.themeMode
    : 'auto'
})
