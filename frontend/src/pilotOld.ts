import { parseDocument } from 'yaml'

// Keep numeric-looking passwords and tokens verbatim. Never show parser errors
// in the UI because YAML diagnostics can contain the original credentials.
function mapping(value: unknown): Record<string, unknown> {
  if (!value || typeof value !== 'object' || Array.isArray(value)) throw Error()
  return value as Record<string, unknown>
}
function read(text: string) {
  const doc = parseDocument(text, { schema: 'failsafe', prettyErrors: false })
  if (doc.errors.length || doc.warnings.length) throw Error()
  return mapping(doc.toJS({ maxAliasCount: 0 }))
}
function field(value: unknown) {
  if (typeof value !== 'string' || !value.trim()) throw Error()
  return value
}
function hostname(value: unknown) {
  const host = field(value).trim()
  if (!/^[a-z0-9._-]+$/i.test(host) && !/^\[?[\da-f:]+\]?$/i.test(host))
    throw Error()
  return host.includes(':') && !host.startsWith('[') ? '[' + host + ']' : host
}
export type Credentials = {
  cloudflare?: { zone: string; token: string }
  npm?: { url: string; proxyIP: string; email: string; password: string }
}
export function readProviders(text: string) {
  const config = read(text)
  const result: Credentials = {}
  if (config.dns && mapping(config.dns).type === 'cloudflare') {
    const dns = mapping(config.dns)
    result.cloudflare = { zone: field(dns.zone), token: field(dns.api_token) }
  }
  if (config.proxy && mapping(config.proxy).type === 'npm') {
    const proxy = mapping(config.proxy)
    const url = new URL(field(proxy.url))
    if (
      !['http:', 'https:'].includes(url.protocol) ||
      url.username ||
      url.password ||
      url.search ||
      url.hash
    )
      throw Error()
    const host = proxy.host ? hostname(proxy.host) : url.hostname
    if (['localhost', '127.0.0.1', '[::1]'].includes(url.hostname))
      url.hostname = host
    result.npm = {
      url: url.href.replace(/\/$/, ''),
      proxyIP: host.replace(/^\[|\]$/g, ''),
      email: field(proxy.identity),
      password: field(proxy.secret),
    }
  }
  if (!result.npm && !result.cloudflare) throw Error()
  return result
}
function flag(value: unknown) {
  if (value === undefined) return false
  const raw = field(value).toLowerCase()
  if (raw !== 'true' && raw !== 'false') throw Error()
  return raw === 'true'
}
function service(name: string, value: unknown) {
  const row = mapping(value)
  const origin = mapping(row.upstream)
  const scheme = field(origin.scheme).toLowerCase()
  const port = field(origin.port)
  if (
    !['http', 'https'].includes(scheme) ||
    !/^\d{1,5}$/.test(port) ||
    +port < 1 ||
    +port > 65535
  )
    throw Error()
  const upstream = scheme + '://' + hostname(origin.host) + ':' + Number(port)
  new URL(upstream)
  const domain = field(row.domain).trim().toLowerCase().replace(/\.$/, '')
  if (
    domain.length > 253 ||
    domain
      .split('.')
      .some((part) => !/^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/.test(part)) ||
    field(name).length > 120
  )
    throw Error()
  return {
    name,
    domain,
    upstream,
    tls: flag(row.tls),
    websocket: flag(row.websocket),
  }
}
export function readServices(text: string) {
  const entries = Object.entries(mapping(read(text).services))
  if (!entries.length || entries.length > 1000) throw Error()
  return entries.map(([name, value]) => {
    try {
      return { name, data: service(name, value) }
    } catch {
      return { name, data: null }
    }
  })
}
