import { audit, serviceTarget } from './operations.js'
import { merge, editable, normalize } from './resources.js'
import {
  initial,
  demoHosts,
  demoNetwork,
  demoInterfaces,
  demoHistory,
  demoInspect,
} from './demo.js'
import { managementKey, bindingId, sharedNetworks } from './management.js'
export const standalone =
  typeof location !== 'undefined' && location.protocol === 'file:'
export const lab = import.meta.env?.VITE_PILOT_LAB === '1'
export const demo =
  !lab &&
  (standalone ||
    (typeof window === 'undefined'
      ? __DEMO__
      : (sessionStorage.getItem('pilot.mode') ||
          (__DEMO__ ? 'demo' : 'real')) === 'demo'))

export async function endSession() {
  if (!sessionStorage.getItem('pilot.session')) return
  const pending = request('logout', 'POST')
  sessionStorage.removeItem('pilot.session')
  await pending
}

export async function switchMode() {
  if (!demo) await endSession().catch(() => {})
  sessionStorage.setItem('pilot.mode', demo ? 'real' : 'demo')
  location.hash = '/dashboard'
  location.reload()
}

export const session = () => request('session', 'GET', undefined, 'session')

const storage = 'pilot.demo.v1'
function example() {
  const data = JSON.parse(localStorage.getItem(storage)) || initial()
  // Keep locally edited DNS and proxy records when upgrading the old demo.
  if (data.docker) {
    const { services } = initial()
    data.services = services
    data.routes = data.routes.map(
      (route) =>
        services.find(
          (s) => s.domain === route.domain && route.type === 'managed',
        ) || route,
    )
    delete data.docker
  }
  return data
}
async function request(
  path,
  method = 'GET',
  body,
  expectList = true,
  revision,
  chatView,
) {
  const token = demo ? null : sessionStorage.getItem('pilot.session')
  const response = await fetch('/api/' + path, {
    method,
    keepalive: Boolean(chatView && body?.revoke),
    headers: {
      ...(chatView && { 'X-Pilot-Chat': chatView }),
      ...(token && { Authorization: 'Bearer ' + token }),
      ...(revision && { 'If-Match': revision }),
      ...(body && { 'Content-Type': 'application/json' }),
    },
    body: JSON.stringify(body),
    signal: AbortSignal.timeout(
      path === 'logout' ? 3000 : method === 'POST' ? 65000 : 20000,
    ),
  })
  if (response.status === 401 && path !== 'login' && path !== 'logout') {
    sessionStorage.removeItem('pilot.session')
    window.dispatchEvent(new Event('expired'))
    throw Error('Sessione scaduta')
  }
  const data = await response.json().catch(() => null)
  if (!response.ok && response.status >= 500 && !data)
    throw Error('Server Pilot non raggiungibile. Riprova tra poco.')
  if (!response.ok)
    throw Error(
      data?.error?.message ||
        data?.message ||
        (response.status === 401
          ? 'Credenziali non valide'
          : 'Errore Pilot (' + response.status + ')'),
    )
  if (
    expectList === 'recovery' &&
    Array.isArray(data?.rules) &&
    Array.isArray(data?.targets) &&
    Array.isArray(data?.runs)
  )
    return data
  if (expectList === 'monitor' && Array.isArray(data?.rules)) return data
  if (expectList === 'gitStatus') {
    if (typeof data?.ssh !== 'boolean' || typeof data?.https !== 'boolean')
      throw Error('Stato Gitea non disponibile')
    return data
  }
  if (
    expectList === 'setup' &&
    (typeof data?.initial === 'boolean' || Number.isInteger(data?.step))
  )
    return data
  if (expectList === 'session') {
    if (!data?.username || !Date.parse(data.expires_at))
      throw Error('Sessione non valida')
    return data
  }
  if (method === 'GET' && (expectList ? !Array.isArray(data) : !data?.Id))
    throw Error(
      'API Pilot non raggiungibile. Verifica la configurazione di /api.',
    )
  return data
}
export async function login(credentials) {
  const { token } = (await request('login', 'POST', credentials)) || {}
  if (!token) throw Error('Accesso non riuscito')
  sessionStorage.setItem('pilot.session', token)
}
export async function list(kind) {
  if (kind === 'interfaces')
    return demo ? demoInterfaces() : request('agents/metrics')
  if (kind === 'network') return demo ? demoNetwork() : request('network/nodes')
  if (kind === 'activities')
    return demo ? example().events || [] : request('activities')
  if (kind === 'ingress')
    return demo
      ? '203.0.113.42'
      : (await request('config')).find((e) => e.key === 'PILOT_INGRESS_ADDRESS')
          ?.value
  if (kind === 'docker')
    return demo ? localHosts(example()) : request('docker-envs')
  if (demo && kind === 'services') {
    const data = example(),
      hosts = localHosts(data)
    return data.services.map((s) => {
      const { container } = serviceTarget(s, hosts)
      const code = s.maintenance
        ? 'maintenance'
        : container && container.state !== 'running'
          ? 'down'
          : !data.routes.some(
                (r) => r.domain === s.domain && r.upstream === s.upstream,
              ) ||
              !data.records.some((r) => r.name === s.domain) ||
              (s.tls && !data.certs.some((r) => r.domain === s.domain))
            ? 'down'
            : 'up'
      return { ...s, status: { code } }
    })
  }
  if (demo) return example()[kind]
  if (kind === 'certs') return (await request(kind)).map(normalize)
  if (kind === 'services') return request(kind)
  const [provider, statics] = await Promise.all([
    request(kind),
    request('static-' + kind),
  ])
  return merge(kind, provider, statics)
}
export async function change(kind, row, values) {
  if (
    !['records', 'routes'].includes(kind) ||
    (row && !editable(kind, row)) ||
    (!row && !values)
  )
    throw Error('Operazione non consentita')
  if (!demo)
    return request(
      'static-' + kind + (row ? '/' + row.id : ''),
      !row ? 'POST' : values ? 'PUT' : 'DELETE',
      values,
    )
  const data = structuredClone(example())
  const rows = data[kind]
  const same = (r) =>
    kind === 'records'
      ? r.name === values.name &&
        r.record_type === values.record_type &&
        r.value === values.value
      : r.domain === values.domain
  if (values && rows.some((r) => r.id !== row?.id && same(r)))
    throw Error('Risorsa già presente')
  if (row) data[kind] = rows.filter((r) => r.id !== row.id)
  if (values)
    data[kind].unshift({
      id: row?.id ?? Date.now(),
      type: 'static',
      enabled: true,
      ...values,
    })
  if (kind === 'routes') {
    const old = data.certs.find(
      (c) => c.type === 'static' && c.domain === row?.domain,
    )
    if (old) data.certs = data.certs.filter((c) => c !== old)
    if (
      values?.tls &&
      values.enabled !== false &&
      !data.certs.some((c) => c.domain === values.domain)
    )
      data.certs.unshift(
        old?.domain === values.domain
          ? old
          : {
              domain: values.domain,
              type: 'static',
              expires_at: new Date(Date.now() + 90 * 86400000).toISOString(),
            },
      )
  }
  localStorage.setItem(storage, JSON.stringify(data))
}

export async function containers(host) {
  if (!demo && host.stats?.reachable === false) return []
  return demo
    ? host.containers
    : request('docker-envs/' + host.id + '/containers')
}

export async function createService(values) {
  if (!demo) return request('services', 'POST', values)
  const data = example()
  if (
    data.routes.some(
      (r) => r.domain.toLowerCase() === values.domain.toLowerCase(),
    )
  )
    throw Error('Dominio già presente')
  const row = { ...values, id: Date.now(), enabled: true, type: 'managed' }
  data.services.unshift(row)
  data.routes.unshift(row)
  data.records.unshift({
    id: row.id,
    name: row.domain,
    record_type: 'A',
    value: '203.0.113.42',
    ttl: 300,
    type: 'managed',
  })
  if (row.tls && !data.certs.some((c) => c.domain === row.domain))
    data.certs.unshift({
      domain: row.domain,
      type: 'managed',
      expires_at: new Date(Date.now() + 90 * 86400000).toISOString(),
    })
  localStorage.setItem(storage, JSON.stringify(data))
}

export async function hostHistory(id) {
  if (!/^\d+$/.test(id)) return []
  return demo
    ? demoHistory(id)
    : request('network/nodes/' + id + '/metrics/history')
}

export async function inspectContainer(host, container) {
  const raw = demo
    ? demoInspect(host, container)
    : await request(
        'docker-envs/' +
          host.id +
          '/containers/' +
          encodeURIComponent(container.id),
        'GET',
        undefined,
        false,
      )
  if (!raw.Id?.startsWith(container.id))
    throw Error('Il container è cambiato. Aggiorna la pagina.')
  return {
    id: raw.Id,
    created: raw.Created,
    started: raw.State?.StartedAt,
    finished: raw.State?.FinishedAt,
    exitCode: raw.State?.ExitCode,
    health: raw.State?.Health?.Status,
    state: raw.State?.Status,
    restarts: raw.RestartCount,
    policy: raw.HostConfig?.RestartPolicy?.Name,
    hostname: raw.Config?.Hostname,
    image: raw.Config?.Image,
    mode: raw.HostConfig?.NetworkMode,
    networks: Object.entries(raw.NetworkSettings?.Networks || {}).map(
      ([name, net]) => ({
        name,
        ip: net?.IPAddress || net?.GlobalIPv6Address,
        gateway: net?.Gateway || net?.IPv6Gateway,
      }),
    ),
    mounts: (raw.Mounts || []).map((m) => ({
      type: m.Type,
      source: m.Name || m.Source,
      destination: m.Destination,
      writable: m.RW,
    })),
  }
}

function localHosts(data) {
  const hosts = demoHosts()
  const bindings =
    JSON.parse(localStorage.getItem(managementKey))?.bindings || {}
  for (const host of hosts) {
    for (const c of host.containers) {
      for (const port of c.ports)
        if (port.app) port.app = bindings[bindingId(host, c, port)] ?? port.app
      const override = data.overrides?.[host.id + ':' + c.id]
      if (!override) continue
      if (override.state) c.state = override.state
      if (override.updated) {
        const version = c.image_update?.latest_version
        if (version) c.image = c.image.replace(/:[^:]+$/, ':' + version)
        c.image_update = { available: false, current_version: version }
      }
      if (c.state !== 'running') delete c.stats
    }
  }
  return hosts
}
function persistEvent(data, title) {
  data.events = [
    { id: crypto.randomUUID(), title, started_at: new Date().toISOString() },
    ...(data.events || []),
  ].slice(0, 40)
  localStorage.setItem(storage, JSON.stringify(data))
}
export async function containerAction(host, c, action) {
  if (!['start', 'stop', 'restart', 'update'].includes(action))
    throw Error('Azione non valida')
  if (!demo) {
    const result = await request(
      'docker-envs/' +
        host.id +
        '/containers/' +
        encodeURIComponent(c.id) +
        '/' +
        action,
      'POST',
      {},
    )
    if (action === 'update' ? result?.status !== 'updating' : !result?.id)
      throw Error('Esito non confermato da Pilot')
    return result
  }
  const data = example()
  data.overrides ??= {}
  const key = host.id + ':' + c.id
  const group = sharedNetworks(host).find(
    (g) => g.owner === c || g.members.includes(c),
  )
  if (group) {
    const stateOf = (member) =>
      data.overrides[host.id + ':' + member.id]?.state || member.state
    if (c === group.owner && action === 'stop') {
      for (const member of group.members) {
        if (stateOf(member) === 'running') {
          const override = (data.overrides[host.id + ':' + member.id] ??= {})
          override.state = 'exited'
          override.suspended = true
        }
      }
    } else if (c === group.owner && action === 'start') {
      for (const member of group.members) {
        const override = data.overrides[host.id + ':' + member.id]
        if (override?.suspended) {
          override.state = 'running'
          delete override.suspended
        }
      }
    } else if (
      c !== group.owner &&
      action !== 'stop' &&
      (!group.owner || stateOf(group.owner) !== 'running')
    ) {
      throw Error(
        'Rete condivisa non disponibile. Avvia prima ' + group.ref + '.',
      )
    }
  }
  const changes = (data.overrides[key] ??= {})
  if (action === 'update') changes.updated = true
  else changes.state = action === 'stop' ? 'exited' : 'running'
  persistEvent(
    data,
    host.name +
      ' · ' +
      c.names[0].slice(1) +
      ' · ' +
      {
        start: 'Avviato',
        stop: 'Arrestato',
        restart: 'Riavviato',
        update: 'Aggiornato',
      }[action],
  )
}

export async function setMaintenance(service, enabled) {
  if (!demo) {
    const result = await request(
      'services/' + service.id + '/maintenance',
      'PATCH',
      { enabled },
    )
    if (result?.maintenance !== enabled)
      throw Error('Modifica non confermata da Pilot')
    return result
  }
  const data = example()
  const target = data.services.find((s) => s.id === service.id)
  target.maintenance = enabled
  persistEvent(
    data,
    service.name + ' · Manutenzione ' + (enabled ? 'attivata' : 'terminata'),
  )
}

export async function reconcile() {
  if (!demo) {
    const result = await request('reconcile', 'POST', {})
    if (result?.status !== 'queued')
      throw Error('Accodamento non confermato da Pilot')
    return
  }
  const data = example()
  const plan = audit({ ...data, ingress: '203.0.113.42' })
  if (plan.some((row) => row.state === 'conflict'))
    throw Error('Risolvi i conflitti prima di procedere.')
  for (const row of plan) {
    if (
      !['changed', 'missing', 'expired', 'orphan'].includes(row.state) ||
      row.found?.type === 'external'
    )
      continue
    const list = data[row.kind]
    if (row.state === 'orphan') {
      list.splice(list.indexOf(row.found), 1)
      continue
    }
    const target = row.found || { provider_id: crypto.randomUUID() }
    if (row.kind === 'certs')
      Object.assign(target, {
        domain: row.name,
        type: row.service ? 'managed' : 'static',
        expires_at: new Date(Date.now() + 90 * 86400000).toISOString(),
      })
    else Object.assign(target, row.expected)
    if (!row.found) list.push(target)
  }
  persistEvent(data, 'Riconciliazione completata')
}

export async function overview(page, serviceId) {
  const keys = [
    'services',
    'records',
    'routes',
    'certs',
    'ingress',
    ...(page === 'dashboard'
      ? ['docker', 'activities']
      : page === 'services'
        ? ['docker']
        : []),
  ]
  const data = {},
    errors = {}
  await Promise.all(
    keys.map(async (key) => {
      try {
        data[key] = await list(key)
      } catch (error) {
        errors[key] = error.message
      }
    }),
  )
  const service = data.services?.find((s) => String(s.id) === serviceId)
  const target = service && serviceTarget(service, data.docker).host
  if (data.docker)
    await Promise.all(
      data.docker
        .filter((host) => page === 'dashboard' || host === target)
        .map(async (host) => {
          try {
            host.containers = await containers(host)
          } catch (error) {
            errors['Docker · ' + host.name] = error.message
          }
        }),
    )
  return { data, errors }
}

export async function logStream(signal, host, source, tail, service) {
  const query = new URLSearchParams({ tail })
  if (host) query.set('host_id', host)
  if (source) query.set('container_id', source)
  if (service) query.set('compose', service)
  const token = demo ? null : sessionStorage.getItem('pilot.session')
  const response = await fetch('/api/logs/stream?' + query, {
    headers: {
      Accept: 'text/event-stream',
      ...(token && { Authorization: 'Bearer ' + token }),
    },
    signal,
  })
  if (response.status === 401) window.dispatchEvent(new Event('expired'))
  if (
    !response.ok ||
    !response.headers.get('content-type')?.includes('text/event-stream') ||
    !response.body
  )
    throw Error('Flusso dei log non disponibile. Verifica il server Pilot.')
  return {
    body: response.body,
    archive: response.headers.get('X-Pilot-Archive') === 'true',
  }
}

export async function askAssistant(message, history, context) {
  const data = await request('assistant/messages', 'POST', {
    message,
    history,
    context,
  })
  if (typeof data?.answer !== 'string' || !data.answer.trim())
    throw Error('Risposta non disponibile')
  return data.answer
}

export const agents = () => request('agents')
export const inviteAgent = () => request('agents/invitations', 'POST', {})

export const operations = () => request('operations')
export const prepareDocker = (host_id, action, target) =>
  request('operations', 'POST', {
    host_id,
    action: 'docker.' + action,
    ...target,
  })
export const prepareCheck = (host_id) =>
  request('operations', 'POST', { host_id, action: 'host.inventory.check' })
export const decidePlan = ({ id, version }, cancel = false) =>
  request(
    'operations/' + encodeURIComponent(id) + (cancel ? '/cancel' : '/confirm'),
    'POST',
    { version },
  )

export const secretList = () => request('secrets')
export const secretTargets = () => request('secrets/targets')
export function changeSecret(action, item, fields = {}) {
  if (action === 'create') return request('secrets', 'POST', fields)
  return request(
    'secrets/' + encodeURIComponent(item.id) + '/' + action,
    'POST',
    { ...fields, revision: item.revision },
  )
}

export const scanImages = () => request('docker-envs/scan', 'POST', {})

export const catalogResources = (kind) => request('resources/' + kind)
export const providerList = () => request('providers')
export const syncProvider = (kind) =>
  request('providers/' + kind + '/sync', 'POST', {})
export const configureProvider = (provider, values) =>
  request(
    'providers/' + provider.kind,
    values ? 'PUT' : 'DELETE',
    values,
    true,
    provider.revision,
  )
export const saveService = (id, values) =>
  id
    ? request('services/' + id, values ? 'PUT' : 'DELETE', values)
    : createService(values)

export const labGit = () => request('lab/gitea', 'GET', undefined, 'gitStatus')
export const projectList = () => request('projects')
export const monitorSnapshot = () =>
  request('monitor', 'GET', undefined, 'monitor')
export const monitorChange = (data) => request('monitor', 'PUT', data)
export const comparison = () => request('reconcile')
export const editExpected = (kind, previous, revision, value, tls, extra) =>
  request('reconcile/static', 'PUT', {
    ...extra,
    tls,
    kind,
    previous,
    key: previous.key,
    revision,
    value,
  })

const reconcilePath = (service) =>
  service ? 'services/' + service + '/reconcile/' : 'reconcile/'
export const planProvider = (kind, key, revision, service) =>
  request(reconcilePath(service) + 'plan', 'POST', { kind, key, revision })
export const confirmProvider = (id, service) =>
  request(reconcilePath(service) + 'confirm', 'POST', { id })

export const createProject = (fields) => request('projects', 'POST', fields)
export const editProject = (name, fields) =>
  request('projects/' + encodeURIComponent(name), 'PUT', fields)
export const verifyInjection = (name, plan) =>
  request('projects/' + encodeURIComponent(name) + '/injection', 'POST', plan)
export const deployProject = (name, body) =>
  request('projects/' + encodeURIComponent(name) + '/deploy', 'POST', body)

export const chatList = () => request('assistant/conversations')
export const chatHistory = (id) =>
  request('assistant/conversations/' + encodeURIComponent(id))
export const sendChat = (message, conversation_id, mode, view) =>
  request(
    'assistant/messages',
    'POST',
    { message, conversation_id, mode },
    true,
    undefined,
    view,
  )
export const reviews = () => request('operations/reviews')
export const rejectReview = (id) =>
  request(
    'operations/reviews/' + encodeURIComponent(id) + '/cancel',
    'POST',
    {},
  )
export const consoleAccess = (id, body, view) =>
  request(
    'assistant/conversations/' + encodeURIComponent(id) + '/console',
    body ? 'POST' : 'GET',
    body,
    true,
    undefined,
    view,
  )

export async function planStream(id, signal) {
  const response = await fetch(
    '/api/assistant/conversations/' + encodeURIComponent(id) + '/plans',
    {
      headers: {
        Accept: 'text/event-stream',
        Authorization: 'Bearer ' + sessionStorage.getItem('pilot.session'),
      },
      signal,
    },
  )
  if (response.status === 401) window.dispatchEvent(new Event('expired'))
  if (
    !response.ok ||
    !response.headers.get('content-type')?.includes('text/event-stream')
  )
    throw Error('Stato del piano non disponibile')
  return response.body
}
export const changeResource = (body) =>
  request('reconcile/resources/' + (body.id ? 'confirm' : 'plan'), 'POST', body)
export const recoverySnapshot = () =>
  request('operations/recovery', 'GET', undefined, 'recovery')
export const recoveryChange = (data) =>
  request('operations/recovery', 'POST', data)

export const readSetup = (auth) =>
  request(auth ? 'setup' : 'setup/status', 'GET', undefined, 'setup')
export const writeSetup = (action, body) =>
  request('setup' + (action ? '/' + action : ''), 'POST', body)
export const publishService = (id, plan = '') =>
  request('services/' + id + '/publish', 'POST', { plan })
