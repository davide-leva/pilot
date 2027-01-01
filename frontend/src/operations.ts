import { resourceProvider } from './providers.ts'
import { tr, locale } from './i18n.ts'
import { address, published } from './dockerData.ts'

export const domainKey = (value) =>
  String(value || '')
    .trim()
    .toLowerCase()
    .replace(/\.$/, '')
export const names = {
  records: 'DNS',
  routes: 'Proxy',
  certs: tr('Certificate'),
}
export const states = {
  ok: [tr('Synchronized [feminine]'), 'success'],
  missing: [tr('Missing'), 'danger'],
  changed: [tr('Modified [feminine]'), 'warning'],
  conflict: [tr('Conflict'), 'danger'],
  orphan: [tr('Orphan'), 'warning'],
  unknown: [tr('Unknown'), 'neutral'],
  expired: [tr('Expired'), 'danger'],
  expiring: [tr('Expiring soon'), 'warning'],
  external: [tr('External'), 'neutral'],
} as const
export const serviceStates = {
  up: ['Online', 'success'],
  degraded: [tr('Degraded'), 'warning'],
  running: [tr('Active container'), 'success'],
  unknown: [tr('Unknown'), 'neutral'],
  down: ['Offline', 'danger'],
  maintenance: [tr('Maintenance'), 'warning'],
  conflict: [tr('Conflict'), 'danger'],
  error: [tr('Error'), 'danger'],
  updating: [tr('Update'), 'info'],
  pending: [tr('Pending'), 'neutral'],
  ready: [tr('Ready'), 'info'],
  disabled: [tr('Disabled [permission]'), 'neutral'],
}
export function serviceState(s) {
  return (
    serviceStates[
      s.enabled === false
        ? 'disabled'
        : s.maintenance
          ? 'maintenance'
          : s.status?.code
    ] || [tr('Not detected'), 'neutral']
  )
}
export function serviceTarget(service, hosts = []) {
  if (service.docker_env_id === null) return {}
  let ip
  try {
    ip = new URL(service.upstream).hostname.replace(/^\[|\]$/g, '')
  } catch {}
  const host = service.docker_env_id
    ? hosts.find((h) => h.id === service.docker_env_id)
    : ip && hosts.find((h) => address(h) === ip)
  const candidates = host?.containers?.filter((c) =>
    service.docker_container_id
      ? c.id.startsWith(service.docker_container_id)
      : published(host, c, [service]).some((p) => p.links?.length),
  )
  return {
    host,
    container: candidates?.length === 1 ? candidates[0] : undefined,
  }
}
export function certificateFor(domain, certs) {
  const name = domainKey(domain),
    labels = name.split('.')
  const wildcard = labels.length > 2 ? '*.' + labels.slice(1).join('.') : null
  const candidates = [name, wildcard]
    .filter(Boolean)
    .flatMap(
      (target) => certs?.filter((c) => domainKey(c.domain) === target) ?? [],
    )
  return (
    candidates.find((c) => Date.parse(c.expires_at) > Date.now()) ??
    candidates[0]
  )
}
export function validity(cert, now = Date.now()) {
  const expires = Date.parse(cert?.expires_at)
  return !Number.isFinite(expires) || expires <= 0
    ? 'unknown'
    : expires <= now
      ? 'expired'
      : expires - now <= 30 * 86400000
        ? 'expiring'
        : 'ok'
}
function urlKey(url) {
  try {
    return new URL(url).href
  } catch {
    return url
  }
}
export function describe(kind, r) {
  if (!r) return '—'
  if (kind === 'records')
    return [
      r.record_type,
      r.value,
      r.ttl === 1 ? tr('Automatic TTL') : r.ttl + ' s',
    ].join(' · ')
  if (kind === 'routes')
    return [
      r.upstream,
      r.tls ? 'TLS' : 'HTTP',
      r.websocket ? tr('WebSocket active') : tr('WebSocket disabled'),
    ].join(' · ')
  return (
    r.domain +
    ' · ' +
    (validity(r) === 'unknown'
      ? tr('Expiry unknown')
      : new Date(r.expires_at).toLocaleDateString(locale))
  )
}
export const needsReview = (r) => !['ok', 'external'].includes(r.state)
export function audit(data) {
  const rows = [],
    used = new Set()
  const actual = {
    records: data.records
      ?.filter((r) => !r.pending)
      .map((r) => r.observed || r),
    routes: data.routes?.filter((r) => !r.pending).map((r) => r.observed || r),
  }
  function check(kind, expected, service?: import('./inventory').Service) {
    const dns = kind === 'records',
      name = domainKey(dns ? expected.name : expected.domain)
    const matches =
      actual[kind]?.filter(
        (r) =>
          domainKey(dns ? r.name : r.domain) === name &&
          (!dns || !service || ['A', 'AAAA', 'CNAME'].includes(r.record_type)),
      ) || []
    const owned = matches.filter(
      (r) => r.type === expected.type && !used.has(r),
    )
    const found =
      owned.find(
        (r) =>
          dns &&
          r.value === expected.value &&
          r.record_type === expected.record_type,
      ) ||
      owned.find(
        (r) => !dns || service || r.record_type === expected.record_type,
      ) ||
      matches.find(
        (r) =>
          r.type !== expected.type &&
          (!dns || service || r.record_type === expected.record_type),
      )
    let state = 'ok'
    if (!actual[kind]) state = 'unknown'
    else if (!found) state = 'missing'
    else if (found.type !== expected.type) state = 'conflict'
    else if (service?.maintenance && !dns) state = 'unknown'
    else if (dns && !expected.value) state = 'unknown'
    else if (
      dns
        ? found.value !== expected.value ||
          found.record_type !== expected.record_type ||
          found.ttl !== expected.ttl
        : urlKey(found.upstream) !== urlKey(expected.upstream) ||
          !!found.tls !== !!expected.tls ||
          !!found.websocket !== !!expected.websocket
    )
      state = 'changed'
    if (found) used.add(found)
    rows.push({
      kind,
      name,
      service,
      state,
      found,
      expected,
      desired:
        service?.maintenance && !dns
          ? tr('Maintenance Proxy')
          : dns && !expected.value
            ? tr('Input address not available')
            : describe(kind, expected),
      actual: describe(kind, found),
    })
  }
  function tls(r, service?: import('./inventory').Service) {
    if (!r.tls) return
    const route = actual.routes?.find(
      (item) => domainKey(item.domain) === domainKey(r.domain),
    )
    const found = certificateFor(
      r.domain,
      route?.certificate_id
        ? data.certs?.filter(
            (item) => item.key?.split('/')[0] === String(route.certificate_id),
          )
        : data.certs,
    )
    if (found) used.add(found)
    rows.push({
      kind: 'certs',
      name: r.domain,
      service,
      found,
      state: !data.certs ? 'unknown' : found ? validity(found) : 'missing',
      desired: tr('Valid TLS certificate'),
      actual: describe('certs', found),
    })
  }
  for (const s of data.services || []) {
    if (s.enabled === false) continue
    check(
      'records',
      {
        name: s.domain,
        type: 'managed',
        record_type: data.ingress?.includes(':') ? 'AAAA' : 'A',
        value: data.ingress,
        ttl: 300,
      },
      s,
    )
    check('routes', { ...s, type: 'managed' }, s)
    tls(s, s)
  }
  for (const kind of ['records', 'routes']) {
    for (const r of data[kind] || []) {
      if (r.type !== 'static' || !r.id || r.enabled === false) continue
      check(kind, r)
      if (kind === 'routes') tls(r)
    }
  }
  for (const kind of Object.keys(names)) {
    for (const r of (kind === 'certs' ? data.certs : actual[kind]) || []) {
      if (used.has(r)) continue
      if (r.enabled === false) continue
      const state =
        r.type === 'external'
          ? 'external'
          : kind === 'certs'
            ? validity(r)
            : !data.services || r.comment === 'pilot:ddns'
              ? 'unknown'
              : 'orphan'
      rows.push({
        kind,
        name: r.domain || r.name,
        found: r,
        state,
        actual: describe(kind, r),
        desired:
          state === 'external'
            ? tr('Out of management')
            : kind === 'certs'
              ? tr('Verify validity')
              : tr('No Associations detected'),
      })
    }
  }
  return rows
}

export function groupStacks(rows) {
  const groups = new Map()
  for (const c of rows) {
    const name = c.labels?.['com.docker.compose.project']
    if (!name) continue
    if (!groups.has(name)) groups.set(name, { name, containers: [] })
    groups.get(name).containers.push(c)
  }
  return [...groups.values()].sort((a, b) => a.name.localeCompare(b.name))
}
export function targets(stack, action) {
  return stack.containers.filter((c) =>
    action === 'start'
      ? ['created', 'exited'].includes(c.state)
      : action === 'update'
        ? c.state === 'running' &&
          c.image_update?.available &&
          !c.image_update.stale
        : ['stop', 'restart'].includes(action) && c.state === 'running',
  )
}

// Compare the service against its own DNS target and NPM's assigned certificate.
// A compatible certificate elsewhere on the panel is not proof of installation.
export function serviceDependencies(service, data, proxyIP) {
  const dns = data.providers?.filter((p) => p.kind !== 'npm' && p.domain_scope !== false)
  if (dns?.length > 1) {
    const groups = dns.map((provider) => serviceDependencies(service, {
      ...data,
      providers: [provider, ...data.providers.filter((p) => p.kind === 'npm')],
      records: data.records?.filter((r) => r.provider === provider.kind),
    }, proxyIP))
    return [
      ...groups.flatMap((rows) => rows.filter((r) => r.kind === 'records')),
      ...groups[0].filter((r) => r.kind !== 'records'),
    ]
  }
  const match = (kind, field) => {
    const all = data[kind]?.filter(
      (r) =>
        (kind !== 'records' || !r.provider || dns?.some((p) => p.kind === r.provider)) &&
        domainKey(r[field]) === domainKey(service.domain) &&
        (kind !== 'records' || ['A', 'AAAA', 'CNAME'].includes(r.record_type)),
    )
    return all?.find((r) => r.service_id === service.id) || all?.[0]
  }
  const route = match('routes', 'domain')
  const record = match('records', 'name')
  const certs = data.certs?.filter(
    (cert) =>
      route?.tls &&
      route.certificate_id &&
      cert.key?.split('/')[0] === String(route.certificate_id),
  )
  const inputs = {
    services: [service],
    ingress: service.dns_target || proxyIP,
    certs,
  }
  for (const [kind, item] of [
    ['records', record],
    ['routes', route],
  ]) {
    if (data[kind]) inputs[kind] = item ? [{ ...item, type: 'managed' }] : []
  }
  const rows = audit(inputs).filter((r) => r.service)
  for (const row of rows) {
    const provider = resourceProvider(row.kind, data.providers)
    if (row.kind === 'records') row.provider = dns?.[0]?.kind
    const item =
      row.kind === 'records' ? record : row.kind === 'routes' ? route : null
    if (row.kind === 'routes' && service.maintenance) {
      row.desired = service.maintenance_managed
        ? tr('Maintenance page')
        : service.upstream
      if (service.maintenance_page === 'on')
        row.actual = tr('Active maintenance page')
    }
    if (item?.service_id != null && item.service_id !== service.id)
      row.state = 'conflict'
    else if (item?.enabled === false || item?.proxied) row.state = 'changed'
    else if (item && item.service_id == null && row.state === 'ok')
      row.state = 'external'
    if (
      (row.kind === 'records' && !dns?.length) ||
      data.providers?.find((p) => p.kind === provider)?.status !== 'ready' ||
      (row.kind === 'certs' &&
        (!data.routes || (route?.tls && !route.certificate_id)))
    )
      row.state = 'unknown'
  }
  return rows
}
