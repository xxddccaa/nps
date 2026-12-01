export const MAX_LOGS = 10000

// The backend sequence is unique per client, so identity never depends on text or on the
// one-second timestamp. A client id contains "|", hence the NUL separator.
export const logKey = (log) => `${log.clientId}\u0000${log.seq}`

const compareLogs = (first, second) => {
  if (first.timestamp !== second.timestamp) return first.timestamp < second.timestamp ? -1 : 1
  if (first.clientId !== second.clientId) return first.clientId < second.clientId ? -1 : 1
  return first.seq - second.seq
}

const isSorted = (logs) => {
  for (let index = 1; index < logs.length; index++) {
    if (compareLogs(logs[index - 1], logs[index]) > 0) return false
  }
  return true
}

// Returns the same array when nothing is new so the caller can skip a re-render.
export const mergeLogs = (existingLogs, incomingLogs) => {
  const known = new Set(existingLogs.map(logKey))
  const addedLogs = []
  for (const log of incomingLogs) {
    const key = logKey(log)
    if (!known.has(key)) {
      known.add(key)
      addedLogs.push(log)
    }
  }
  if (addedLogs.length === 0) return { logs: existingLogs, addedCount: 0 }

  let logs = existingLogs.concat(addedLogs)
  if (!isSorted(logs)) logs.sort(compareLogs)
  if (logs.length > MAX_LOGS) logs = logs.slice(logs.length - MAX_LOGS)
  return { logs, addedCount: addedLogs.length }
}

// The query is matched as plain lower-cased text so that characters like "." or "(" in a log line
// can be searched for without escaping.
export const filterLogs = (logs, { clientId, query }) => {
  const needle = (query || '').trim().toLowerCase()
  if (!clientId && !needle) return logs
  return logs.filter(log => {
    if (clientId && log.clientId !== clientId) return false
    if (!needle) return true
    return log.message.toLowerCase().includes(needle) ||
      log.type.toLowerCase().includes(needle) ||
      log.timestamp.includes(needle)
  })
}

// Entries are labelled with the client name: the client id embeds the vkey and must not reach the
// clipboard.
export const formatLogsForCopy = (logs, clients) => {
  const names = new Map(clients.map(client => [`${client.addr}|${client.key}`, client.name || client.addr]))
  return logs.map(log => {
    const label = names.get(log.clientId) || log.clientId.split('|')[0]
    return `${log.timestamp} [${log.type}] ${label}: ${log.message}`
  }).join('\n')
}
