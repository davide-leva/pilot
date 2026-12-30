import { tr, locale } from './i18n.ts'
export function address(host) {
  if (host.ipAddr) return host.ipAddr
  try {
    return new URL(host.url).hostname.replace(/^\[|\]$/g, '')
  } catch {
    return ''
  }
}

function binding(port) {
  return ['::', '0.0.0.0', ''].includes(port.ip) ? null : port.ip
}
export function endpoint(host, port) {
  const ip = binding(port) || address(host)
  const secure = port.private_port === 443 || port.public_port === 443
  return ip
    ? `http${secure ? 's' : ''}://${ip.includes(':') ? '[' + ip + ']' : ip}:${port.public_port}`
    : ''
}

export function published(host, container, services) {
  const result = new Map()
  for (const port of container.ports || []) {
    if (!port.published || !port.public_port) continue
    const protocol = port.type.toLowerCase()
    const label =
      (binding(port)
        ? (port.ip.includes(':') ? '[' + port.ip + ']' : port.ip) + ':'
        : '') +
      String(port.public_port) +
      (protocol === 'tcp' ? '' : '/' + protocol)
    if (result.has(label)) continue
    const links =
      protocol !== 'tcp'
        ? []
        : services?.filter((service) => {
            if (service.docker_env_id === null) return false
            let url
            try {
              url = new URL(service.upstream)
            } catch {
              return false
            }
            if (
              Number(url.port || (url.protocol === 'https:' ? 443 : 80)) !==
              port.public_port
            )
              return false
            if (service.docker_env_id && service.docker_env_id !== host.id)
              return false
            if (service.docker_container_id)
              return (
                service.docker_env_id === host.id &&
                (port.app || container.id).startsWith(
                  service.docker_container_id,
                )
              )
            return (
              url.hostname.replace(/^\[|\]$/g, '') ===
              (binding(port) || address(host))
            )
          })
    result.set(label, { ...port, label, links })
  }
  return [...result.values()]
}

export function percent(n) {
  return Number.isFinite(n)
    ? n.toLocaleString(locale, { maximumFractionDigits: 1 }) + '%'
    : '—'
}
export function bytes(n) {
  if (!Number.isFinite(n)) return '—'
  const unit = Math.min(4, Math.floor(Math.log2(Math.max(1, n)) / 10))
  return (
    (n / 1024 ** unit).toLocaleString(locale, { maximumFractionDigits: 1 }) +
    ' ' +
    ['B', 'KiB', 'MiB', 'GiB', 'TiB'][unit]
  )
}
export function containerRow(host, c, services) {
  const ports = published(host, c, services)
  const project = c.labels?.['com.docker.compose.project']
  const state =
    {
      running: tr('Active'),
      exited: tr('Exited'),
      paused: tr('Paused'),
      created: tr('Created'),
      restarting: tr('Restarting'),
      dead: tr('Error'),
      removing: tr('Removal'),
    }[c.state] ||
    c.state ||
    '—'
  return {
    id: c.id,
    name: c.names?.[0]?.replace(/^\//, '') || c.id,
    image: c.image,
    environment: host.name,
    stack: project || '—',
    ports,
    published: ports.map((p) => p.label).join(', ') || '—',
    cpu: c.stats?.cpu_usage,
    ram: c.stats?.ram_usage,
    usage:
      percent(c.stats?.cpu_usage) +
      ' CPU · ' +
      bytes(c.stats?.ram_usage) +
      ' RAM',
    state,
    rawState: c.state,
    status: c.status,
  }
}
