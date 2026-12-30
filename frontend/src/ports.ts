import { published } from './dockerData.ts'

export function occupiedPorts(protocol, network, inventories, services) {
  const ports = new Map()
  function get(number) {
    if (!ports.has(number))
      ports.set(number, { addresses: new Set(), bindings: [] })
    return ports.get(number)
  }
  for (const listener of network?.listeners || []) {
    if (
      listener.protocol === protocol &&
      listener.port > 0 &&
      listener.port <= 65535
    )
      get(listener.port).addresses.add(listener.ip)
  }
  for (const { env, rows } of inventories) {
    for (const container of rows || []) {
      for (const port of published(env, container, services)) {
        if (port.type.toLowerCase() !== protocol) continue
        const labels = container.labels || {}
        get(port.public_port).bindings.push({
          env: env.id,
          id: container.id,
          name:
            container.names?.[0]?.replace(/^\//, '') ||
            container.id.slice(0, 12),
          compose: [
            labels['com.docker.compose.project'],
            labels['com.docker.compose.service'],
          ]
            .filter(Boolean)
            .join(' / '),
          port,
        })
      }
    }
  }
  return ports
}

export function portRows(ports, available, filter, search) {
  const query = search.trim().toLowerCase()
  const range = query.match(/^(\d+)(?:\s*[-–]\s*(\d+))?$/)
  const start = range ? Math.max(1, Number(range[1])) : 1
  const end = range ? Math.min(65535, Number(range[2] || range[1])) : 65535
  const rows = []
  let next = start
  function gap(last) {
    if (!available || filter === 'used' || (query && !range) || last < next)
      return
    if (last - next >= 3) rows.push({ first: next, last })
    else
      for (let first = next; first <= last; first++)
        rows.push({ first, last: first })
  }
  for (const first of [...ports.keys()].sort((a, b) => a - b)) {
    if (first < start || first > end) continue
    gap(first - 1)
    next = first + 1
    if (filter === 'free') continue
    const info = ports.get(first)
    if (
      query &&
      !range &&
      !info.bindings.some(({ name, compose, port }) =>
        [name, compose, ...port.links.map((s) => s.name)].some((value) =>
          value?.toLowerCase().includes(query),
        ),
      )
    )
      continue
    rows.push({ first, last: first, info })
  }
  gap(end)
  return rows
}
