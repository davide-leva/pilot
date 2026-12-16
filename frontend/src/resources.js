export const origins = {
  managed: 'Gestite',
  static: 'Statiche',
  external: 'Esterne',
}
export function normalize(row) {
  const type = row.type === 'unmanaged' ? 'external' : row.type
  return { ...row, type: Object.hasOwn(origins, type) ? type : 'external' }
}
export function merge(kind, observed, configured) {
  const key = (r) =>
    kind === 'records'
      ? JSON.stringify([r.name.toLowerCase(), r.record_type, r.value])
      : r.domain.toLowerCase()
  const pending = new Map(
    configured.map((r) => [r.id, { ...r, type: 'static', pending: true }]),
  )
  const rows = observed.map(normalize).map((r) => {
    if (r.type !== 'static') return r
    const match = [...pending.values()].find((c) => key(c) === key(r))
    if (!match) return r
    pending.delete(match.id)
    return { ...r, ...match, observed: r, pending: false }
  })
  return [...rows, ...pending.values()]
}
export function certificates(rows, routes) {
  // Pilot may use one wildcard for both service and static routes.
  const owners = new Map()
  for (const route of routes) {
    if (!route.tls || route.enabled === false || route.type === 'external')
      continue
    const domain = route.domain.toLowerCase().replace(/\.$/, '')
    const parts = domain.split('.')
    const names = [domain]
    if (parts.length >= 3) names.push('*.' + parts.slice(-2).join('.'))
    for (const name of names) {
      if (owners.get(name) !== 'managed') owners.set(name, route.type)
    }
  }
  return rows.map(normalize).map((c) => {
    const owner = owners.get(c.domain.toLowerCase().replace(/\.$/, ''))
    return c.type === 'managed' && owner === 'static'
      ? { ...c, type: 'static' }
      : c
  })
}
export function editable(kind, row) {
  return (
    ['records', 'routes'].includes(kind) &&
    row.type === 'static' &&
    Number.isSafeInteger(row.id)
  )
}
