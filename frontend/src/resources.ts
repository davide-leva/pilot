import { tr } from './i18n.ts'
export const proxyTabs = {
  routes: tr('Record Proxy'),
  locations: tr('Paths'),
  redirects: 'Redirect',
  streams: 'Stream TCP/UDP',
}

export const resourceGroup = (kind) =>
  Object.hasOwn(proxyTabs, kind) ? 'routes' : kind

export const origins = {
  managed: tr('Managed [plural]'),
  static: tr('Static [plural]'),
  external: tr('External [plural]'),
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
  const pending = new Map<
    number,
    { id: number; type: string; pending: boolean }
  >(configured.map((r) => [r.id, { ...r, type: 'static', pending: true }]))
  const rows = observed.map(normalize).map((r) => {
    if (r.type !== 'static') return r
    const match = [...pending.values()].find((c) => key(c) === key(r))
    if (!match) return r
    pending.delete(match.id)
    return { ...r, ...match, observed: r, pending: false }
  })
  return [...rows, ...pending.values()]
}
export function certificates(rows, _routes?: object[]) {
  // A certificate can serve multiple routes without changing ownership.
  return rows.map(normalize)
}
export function editable(kind, row) {
  return (
    ['records', 'routes'].includes(kind) &&
    row.type === 'static' &&
    Number.isSafeInteger(row.id)
  )
}
