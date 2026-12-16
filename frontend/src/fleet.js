import { serviceTarget, targets } from './operations.js'

export function inventory(hosts, services) {
  const links = new Map()
  for (const s of services) {
    const { container } = serviceTarget(s, hosts)
    if (container)
      links.set(container, [...(links.get(container) || []), s.name])
  }
  return hosts.flatMap((host) => {
    const eligible = new Set(targets(host, 'update'))
    return host.containers.map((c) => ({
      key: host.id + ':' + c.id,
      host,
      c,
      name: c.names?.[0]?.replace(/^\//, '') || c.id,
      services: links.get(c) || [],
      eligible: eligible.has(c) && host.stats?.reachable !== false,
    }))
  })
}

export function matchesLog(row, filters) {
  return (
    (!filters.host || String(row.host.id) === filters.host) &&
    (!filters.container || row.key === filters.container) &&
    (!filters.service || row.services.includes(filters.service)) &&
    (!filters.level || row.level === filters.level) &&
    [row.name, row.host.name, ...row.services, row.message].some((v) =>
      v.toLowerCase().includes(filters.query.trim().toLowerCase()),
    )
  )
}

export function demoLog(rows, i, time) {
  const row = rows[i % rows.length]
  const [level, message] = [
    ['info', 'GET /health · 200 OK'],
    ['info', 'Connessione al database stabilita'],
    ['warn', 'Risposta lenta dal server upstream'],
    ['info', 'Sincronizzazione completata'],
    ['info', 'GET /api/status · 200 OK'],
    ['error', 'Timeout durante la connessione al database'],
    ['info', 'Cache aggiornata'],
  ][i % 7]
  return { ...row, time, level, message }
}

// Each SSE data event contains one JSON log record.
export async function readLogs(stream, rows, append) {
  const sources = new Map(rows.map((r) => [r.key, r]))
  let pending = ''
  for await (const chunk of stream.pipeThrough(new TextDecoderStream())) {
    pending += chunk
    const frames = pending.split(/\r?\n\r?\n/)
    pending = frames.pop()
    if (pending.length > 1048576) throw Error('Evento log troppo grande')
    const batch = []
    for (const frame of frames) {
      const data = frame
        .split(/\r?\n/)
        .filter((l) => l.startsWith('data:'))
        .map((l) => l.slice(5))
        .join('\n')
      if (!data) continue
      const record = JSON.parse(data)
      const row = sources.get(record.host_id + ':' + record.container_id)
      const time = Date.parse(record.timestamp)
      if (!row || !Number.isFinite(time) || typeof record.message !== 'string')
        continue
      batch.push({
        ...row,
        time,
        level: String(record.level || 'info').toLowerCase(),
        message: record.message,
      })
    }
    if (batch.length) append(batch)
  }
}
