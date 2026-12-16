import ipaddr from 'ipaddr.js'
import { groupStacks } from './operations.js'

export const managementKey = 'pilot.demo.management.v1'
export const bindingId = (host, owner, p) =>
  [host.id, owner.id, p.ip, p.public_port, p.type].join('/')
export function stackList(hosts) {
  return hosts.flatMap((host) =>
    groupStacks(host.containers).map((stack) => ({
      ...stack,
      host,
      id: host.id + '/' + stack.name,
      label: host.name + ' / ' + stack.name,
    })),
  )
}

export function sharedNetworks(host) {
  const groups = new Map()
  for (const c of host.containers) {
    const match = /^(service|container):(.+)$/.exec(c.network_mode)
    if (!match) continue
    const [, mode, ref] = match
    const owners = host.containers.filter((o) =>
      mode === 'service'
        ? o.labels?.['com.docker.compose.project'] ===
            c.labels?.['com.docker.compose.project'] &&
          o.labels?.['com.docker.compose.service'] === ref
        : o.id.startsWith(ref) || o.names?.includes('/' + ref),
    )
    const owner = owners.length === 1 ? owners[0] : null
    const key = owner?.id || c.id
    if (!groups.has(key)) groups.set(key, { host, owner, ref, members: [] })
    groups.get(key).members.push(c)
  }
  return [...groups.values()]
}
export function dependencies(stack) {
  return sharedNetworks(stack.host).filter(
    (g) =>
      stack.containers.includes(g.owner) ||
      g.members.some((c) => stack.containers.includes(c)),
  )
}
export function checkSource(s) {
  let url
  try {
    url = new URL(s.repo)
  } catch {}
  if (
    !url ||
    url.protocol !== 'https:' ||
    url.password ||
    url.username ||
    url.search ||
    url.hash ||
    url.pathname === '/'
  )
    return 'Usa un URL HTTPS del repository senza credenziali o parametri.'
  if (
    !/^[\w./-]+$/.test(s.branch) ||
    s.branch.includes('..') ||
    !/^([\w.-]+\/)*[\w.-]+\.ya?ml$/.test(s.path) ||
    s.path.split('/').includes('..')
  )
    return 'Verifica il ramo e il percorso relativo del file Compose.'
  if (!/^[0-9a-f]{7,40}$/i.test(s.revision))
    return 'Inserisci un hash Git da 7 a 40 caratteri esadecimali.'
}
export const isStream = (r) => ['TCP', 'UDP'].includes(r.kind)
export function overlaps(a, b) {
  if (
    a.host !== b.host ||
    a.kind !== b.kind ||
    Number(a.port) !== Number(b.port)
  )
    return false
  const x = ipaddr.process(a.ip),
    y = ipaddr.process(b.ip)
  if (x.kind() !== y.kind())
    return [a, b].some((r) => r.ip === '::' && !r.v6only)
  return (
    x.range() === 'unspecified' ||
    y.range() === 'unspecified' ||
    x.toString() === y.toString()
  )
}
const validPort = (v) => /^\d+$/.test(v) && +v > 0 && +v <= 65535
const domain = (v) =>
  v.length <= 253 &&
  v
    .split('.')
    .every((part) => /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/i.test(part))
export function checkRule(r, rules, listeners, interfaces) {
  const others = rules.filter((x) => x.id !== r.id)
  if (!r.name.trim()) return 'Indica il nome del servizio.'
  if (isStream(r)) {
    if (!interfaces.some((n) => n.host === r.host && r.ip === n.ip))
      return 'Seleziona un indirizzo assegnato all’host.'
    if (
      !validPort(r.port) ||
      !validPort(r.toPort) ||
      !(ipaddr.isValid(r.target) || domain(r.target))
    )
      return 'Verifica indirizzo e porte (1–65535).'
    const conflict = [...listeners, ...others.filter(isStream)].find((x) =>
      overlaps(r, x),
    )
    if (conflict)
      return (
        'Porta occupata da ' +
        conflict.name +
        ' su ' +
        conflict.ip +
        ':' +
        conflict.port +
        '. Nessuna modifica applicata.'
      )
    if (r.target === r.ip && +r.port === +r.toPort)
      return 'Lo stream tornerebbe alla porta di ingresso.'
    return
  }
  if (!domain(r.domain) || !/^\/(?!\/)[^\s?#]*$/.test(r.path))
    return 'Verifica dominio e percorso HTTP.'
  if (
    others.some(
      (x) => !isStream(x) && x.domain === r.domain && x.path === r.path,
    )
  )
    return 'Esiste già una regola per questo dominio e percorso.'
  let u
  try {
    u = new URL(r.target)
  } catch {}
  if (
    !u ||
    !['https:', 'http:'].includes(u.protocol) ||
    u.username ||
    u.password
  )
    return 'Usa un URL HTTP o HTTPS senza credenziali.'
  if (r.kind === 'Redirect') {
    const seen = new Set([r.id])
    for (;;) {
      const next = matchRoute([...others, r], u)
      if (next?.kind !== 'Redirect') break
      if (seen.has(next.id)) return 'Il redirect creerebbe un ciclo.'
      seen.add(next.id)
      u = new URL(next.target)
    }
  }
  if (
    r.kind === 'Proxy' &&
    r.headers &&
    r.headers
      .split('\n')
      .some(
        (line) =>
          !/^[-\w]+:\s*\S/.test(line) ||
          /^(authorization|cookie|set-cookie|proxy-authorization):/i.test(line),
      )
  )
    return 'Usa un header per riga (Nome: valore), senza credenziali.'
}

const encode = (bytes) => btoa(String.fromCharCode(...new Uint8Array(bytes)))
const decode = (s) => Uint8Array.from(atob(s), (x) => x.charCodeAt(0))
const utf8 = new TextEncoder()
export const salt = () => encode(crypto.getRandomValues(new Uint8Array(16)))
export async function derive(password, salt) {
  const material = await crypto.subtle.importKey(
    'raw',
    utf8.encode(password),
    'PBKDF2',
    false,
    ['deriveKey'],
  )
  return crypto.subtle.deriveKey(
    { name: 'PBKDF2', hash: 'SHA-256', salt: decode(salt), iterations: 600000 },
    material,
    { name: 'AES-GCM', length: 256 },
    false,
    ['encrypt', 'decrypt'],
  )
}
export async function seal(key, value, id) {
  const iv = crypto.getRandomValues(new Uint8Array(12))
  return {
    iv: encode(iv),
    data: encode(
      await crypto.subtle.encrypt(
        { name: 'AES-GCM', iv, additionalData: utf8.encode(id) },
        key,
        utf8.encode(value),
      ),
    ),
  }
}
export async function unseal(key, item, id) {
  return new TextDecoder().decode(
    await crypto.subtle.decrypt(
      { name: 'AES-GCM', iv: decode(item.iv), additionalData: utf8.encode(id) },
      key,
      decode(item.data),
    ),
  )
}

function matchRoute(rules, url) {
  return rules
    .filter(
      (r) =>
        !isStream(r) &&
        r.domain === url.hostname &&
        url.pathname.startsWith(r.path),
    )
    .sort((a, b) => b.path.length - a.path.length)[0]
}
export function previewRoute(rules, input) {
  let url
  try {
    url = new URL(input)
  } catch {}
  if (
    !url ||
    !['https:', 'http:'].includes(url.protocol) ||
    url.username ||
    url.password
  )
    return 'Inserisci un URL HTTP o HTTPS senza credenziali.'
  const r = matchRoute(rules, url)
  if (!r) return 'Nessuna regola corrispondente.'
  const target = new URL(r.target)
  if (r.kind === 'Proxy') {
    const path = r.rewrite
      ? r.rewrite.replace(/\/$/, '') +
        '/' +
        url.pathname.slice(r.path.length).replace(/^\//, '')
      : url.pathname
    target.pathname = target.pathname.replace(/\/$/, '') + path
  }
  if (r.kind === 'Proxy' || r.query)
    url.searchParams.forEach((v, k) => target.searchParams.append(k, v))
  return [r.name, r.path, r.status || 'Proxy', target.href].join(' · ')
}
