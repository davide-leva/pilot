import { address, published } from './dockerData.js'

export const domainKey = (value) =>
  String(value || '')
    .trim()
    .toLowerCase()
    .replace(/\.$/, '')
export const names = { records: 'DNS', routes: 'Proxy', certs: 'Certificato' }
export const states = {
  ok: ['Sincronizzata', 'success'],
  missing: ['Mancante', 'danger'],
  changed: ['Modificata', 'warning'],
  conflict: ['Conflitto', 'danger'],
  orphan: ['Orfana', 'warning'],
  unknown: ['Da verificare', 'neutral'],
  expired: ['Scaduto', 'danger'],
  expiring: ['In scadenza', 'warning'],
  external: ['Esterna', 'neutral'],
}
export const serviceStates = {
  up: ['Online', 'success'],
  running: ['Container attivo', 'success'],
  unknown: ['Da verificare', 'neutral'],
  down: ['Offline', 'danger'],
  maintenance: ['Manutenzione', 'warning'],
  conflict: ['Conflitto', 'danger'],
  error: ['Errore', 'danger'],
  updating: ['Aggiornamento', 'info'],
  pending: ['In attesa', 'neutral'],
  ready: ['Pronto', 'info'],
  disabled: ['Disabilitato', 'neutral'],
}
export function serviceState(s) {
  return (
    serviceStates[
      s.enabled === false
        ? 'disabled'
        : s.maintenance
          ? 'maintenance'
          : s.status?.code
    ] || ['Non rilevato', 'neutral']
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
  return (
    certs?.find((c) => domainKey(c.domain) === name) ||
    certs?.find((c) => domainKey(c.domain) === wildcard)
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
      r.ttl === 1 ? 'TTL auto' : r.ttl + ' s',
    ].join(' · ')
  if (kind === 'routes')
    return [
      r.upstream,
      r.tls ? 'TLS' : 'HTTP',
      r.websocket ? 'WebSocket attivo' : 'WebSocket disattivato',
    ].join(' · ')
  return (
    r.domain +
    ' · ' +
    (validity(r) === 'unknown'
      ? 'Scadenza sconosciuta'
      : new Date(r.expires_at).toLocaleDateString('it'))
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
  function check(kind, expected, service) {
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
          ? 'Proxy di manutenzione'
          : dns && !expected.value
            ? 'Indirizzo di ingresso non disponibile'
            : describe(kind, expected),
      actual: describe(kind, found),
    })
  }
  function tls(r, service) {
    if (!r.tls) return
    const found = certificateFor(r.domain, data.certs)
    if (found) used.add(found)
    rows.push({
      kind: 'certs',
      name: r.domain,
      service,
      found,
      state: !data.certs ? 'unknown' : found ? validity(found) : 'missing',
      desired: 'Certificato TLS valido',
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
            ? 'Fuori gestione'
            : kind === 'certs'
              ? 'Verifica validità'
              : 'Nessuna associazione rilevata',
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
