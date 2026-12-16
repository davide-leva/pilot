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
export async function readLogs(stream, rows, append, notify = () => {}) {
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
      if (record.expired || record.warning) {
        notify(record, row)
        continue
      }
      const time = Date.parse(record.timestamp)
      if (!row || !Number.isFinite(time) || typeof record.message !== 'string')
        continue
      batch.push({
        ...row,
        id: record.id,
        time,
        level: String(record.level || 'info').toLowerCase(),
        message: record.message,
      })
    }
    if (batch.length) append(batch)
  }
}

// Agent host IDs and Docker environment IDs belong to different tables.
export function logSources(nodes, hosts, services = []) {
  return nodes.flatMap((node) => {
    const host = { id: node.host_id, name: node.hostname }
    const env = hosts.find((h) => h.hostNodeId === host.id)
    return [
      { key: host.id + ':host', name: 'Journal', host, services: [] },
      ...(env?.containers || []).map((c) => {
        const stack = c.labels?.['com.docker.compose.project']
        const service = c.labels?.['com.docker.compose.service']
        return {
          host,
          env: env.id,
          c,
          name: c.names?.[0]?.replace(/^\//, '') || c.id.slice(0, 12),
          key: host.id + ':' + c.id,
          services: [
            ...(stack && service ? [stack + ' / ' + service] : []),
            ...services
              .filter(
                (s) =>
                  s.docker_env_id === env.id && s.docker_container_id === c.id,
              )
              .map((s) => 'Pilot · ' + s.name + ' · ' + s.domain),
          ],
        }
      }),
    ]
  })
}
export function mergeLogs(old, batch) {
  const seen = new Set()
  return [...batch]
    .reverse()
    .concat(old)
    .filter((row) => {
      const key = row.key + ':' + row.id
      if (!row.id) return true
      if (seen.has(key)) return false
      seen.add(key)
      return true
    })
    .sort((a, b) => b.time - a.time)
    .slice(0, 500)
}

export function shortVersion(value) {
  return value?.startsWith('sha256:') ? value.slice(7, 19) : value
}

export async function followUpdate(
  plan,
  decide,
  list,
  status,
  wait = () => new Promise((resolve) => setTimeout(resolve, 1500)),
) {
  const receipt = await decide(plan)
  if (!['queued', 'running', 'completed'].includes(receipt.state))
    throw Error('Piano non accettato')
  status('In coda')
  for (;;) {
    await wait()
    const job = (await list()).find((item) => item.id === plan.id)
    if (!job) throw Error('Esito non disponibile. Controlla Piani e job.')
    if (job.state === 'completed' && job.verified_at) return
    if (!['queued', 'running', 'retrying', 'verified'].includes(job.state))
      throw Error(job.message || 'Aggiornamento non verificato')
    status(job.dispatched_at ? 'Aggiornamento in corso' : 'In coda')
  }
}
