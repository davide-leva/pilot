import { tr } from './i18n.ts'
import { serviceTarget, targets } from './operations.ts'

// Only the latest inventory can authorize an update. Cached checks are display-only.
export function imageCheck(container, now = Date.now()) {
  const update = container.image_update
  if (!update?.latest_version && container.last_image_update)
    return {
      ...container.last_image_update,
      problem: update?.problem,
      stale: true,
    }
  if (update?.checked_at && now - Date.parse(update.checked_at) >= 900000)
    return {
      ...update,
      stale: true,
    }
  return update || {}
}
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
      eligible:
        eligible.has(c) &&
        host.stats?.reachable !== false &&
        host.can_scan !== false &&
        !host.readFailed &&
        !imageCheck(c).stale &&
        !c.image_update?.problem,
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
// Each SSE data event contains one JSON log record.
type LogSource = { key: string; name: string; host: { name: string } }
export async function readLogs(
  stream,
  rows: LogSource[],
  append,
  notify: (
    event: { expired?: boolean; warning?: string },
    row?: LogSource,
  ) => void = () => {},
) {
  const sources = new Map(rows.map((r) => [r.key, r]))
  let pending = ''
  for await (const chunk of stream.pipeThrough(new TextDecoderStream())) {
    pending += chunk
    const frames = pending.split(/\r?\n\r?\n/)
    pending = frames.pop()
    if (pending.length > 1048576) throw Error(tr('Log event too big'))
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
    const host = {
      id: node.host_id,
      name: node.hostname,
    }
    const env = hosts.find((h) => h.hostNodeId === host.id)
    return [
      {
        key: host.id + ':host',
        name: 'Journal',
        host,
        services: [],
      },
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
    throw Error(tr('Plan not accepted'))
  status(tr('Queued'))
  for (;;) {
    await wait()
    const job = (await list()).find((item) => item.id === plan.id)
    if (!job) throw Error(tr('Outcome unavailable. Check Activity.'))
    if (job.state === 'completed' && job.verified_at) return
    if (!['queued', 'running', 'retrying', 'verified'].includes(job.state))
      throw Error(job.message || tr('Update not verified'))
    status(job.dispatched_at ? tr('Update in progress') : tr('Queued'))
  }
}
