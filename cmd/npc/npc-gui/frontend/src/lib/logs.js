const getLogKey = (log) => `${log.timestamp}|${log.message}|${log.clientId}`

export const mergeLogs = (existingLogs, incomingLogs) => {
  const existingKeys = new Set(existingLogs.map(getLogKey))
  const addedLogs = []
  incomingLogs.forEach(log => {
    const logKey = getLogKey(log)
    if (!existingKeys.has(logKey)) {
      addedLogs.push(log)
      existingKeys.add(logKey)
    }
  })

  let logs = existingLogs
  if (addedLogs.length > 0) {
    logs = existingLogs.concat(addedLogs)
    if (logs.length % 10 === 0) {
      logs.sort((firstLog, secondLog) => {
        if (firstLog.clientId !== secondLog.clientId) {
          return firstLog.clientId.localeCompare(secondLog.clientId)
        }
        if (firstLog.timestamp !== secondLog.timestamp) {
          return firstLog.timestamp.localeCompare(secondLog.timestamp)
        }
        return firstLog.message.localeCompare(secondLog.message)
      })
    }
  }
  if (logs.length > 10000) logs = logs.slice(logs.length - 10000)
  return { logs, addedCount: addedLogs.length }
}
