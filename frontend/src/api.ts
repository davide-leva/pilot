import type { Inventory } from './inventory'
import { timelineEntry } from './activity.ts'
import { language, serverText, tr } from './i18n.ts'
import { serviceTarget } from './operations.ts'
import { merge, editable, normalize } from './resources.ts'
export const chatPermissionsKey = 'pilot.ai.permissions'
export const workspaceKey = 'pilot.files.workspace'
export async function endSession() {
  sessionStorage.removeItem(chatPermissionsKey)
  sessionStorage.removeItem(workspaceKey)
  if (!sessionStorage.getItem('pilot.session')) return
  const pending = request('logout', 'POST')
  sessionStorage.removeItem('pilot.session')
  await pending
}
export const session = () => request('session', 'GET', undefined, 'session')
async function request(
  path: string,
  method: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE' = 'GET',
  body?: object,
  expectList:
    | boolean
    | 'registrationToken'
    | 'session'
    | 'zip'
    | 'recovery'
    | 'topology'
    | 'router'
    | 'guest'
    | 'dashboard'
    | 'monitor'
    | 'repositories'
    | 'setup' = true,
  revision?: string,
  chatView?: string,
) {
  const token = sessionStorage.getItem('pilot.session')
  const response = await fetch('/api/' + path, {
    method,
    ...(path === 'repositories/pipeline' && {
      redirect: 'error',
    }),
    keepalive: Boolean(
      chatView &&
        body &&
        (('revoke' in body && body.revoke) ||
          ('detach' in body && body.detach)),
    ),
    headers: {
      ...(path.startsWith('assistant/') && { 'X-Pilot-Language': language }),
      ...(chatView && {
        'X-Pilot-Chat': chatView,
      }),
      ...(token && {
        Authorization: 'Bearer ' + token,
      }),
      ...(revision && {
        'If-Match': revision,
      }),
      ...(body && {
        'Content-Type': 'application/json',
      }),
    },
    body: JSON.stringify(body),
    signal: AbortSignal.timeout(
      method === 'POST' && path.startsWith('pve/') && path.endsWith('/power')
        ? 670000
        : (method === 'POST' &&
              (path === 'services' ||
                path.endsWith('/publish') ||
                path === 'reconcile/resources/confirm')) ||
            (method === 'PUT' && path.startsWith('services/'))
          ? 255000
          : path === 'files/zip'
            ? 1805000
            : path === 'files'
              ? 615000
              : path === 'logout'
                ? 3000
                : method === 'POST' ||
                    (['PUT', 'DELETE'].includes(method) &&
                      path.startsWith('services/'))
                  ? 65000
                  : 20000,
    ),
  })
  if (
    response.status === 401 &&
    path !== 'login' &&
    path !== 'login/otp' &&
    path !== 'logout'
  ) {
    sessionStorage.removeItem(chatPermissionsKey)
    sessionStorage.removeItem(workspaceKey)
    sessionStorage.removeItem('pilot.session')
    window.dispatchEvent(new Event('expired'))
    throw Error(tr('Session expired'))
  }
  if (expectList === 'zip' && response.ok) {
    if (response.headers.get('content-type') !== 'application/zip')
      throw Error(tr('Archive not available. Update the Pilot server.'))
    return response
  }
  const data = await response.json().catch(() => null)
  if (!response.ok && response.status >= 500 && !data)
    throw Error(tr('Pilot server not reachable. Try again soon.'))
  if (path === 'login/otp' && response.status === 410)
    throw Object.assign(
      Error(
        serverText(data?.message) || tr('Verification expired. Sign in again.'),
      ),
      {
        expired: true,
      },
    )
  if (!response.ok)
    throw Error(
      serverText(data?.error?.message) ||
        serverText(data?.message) ||
        (response.status === 401
          ? tr('Invalid credentials')
          : tr('Pilot error (') + response.status + ')'),
    )
  if (
    expectList === 'recovery' &&
    Array.isArray(data?.rules) &&
    Array.isArray(data?.targets) &&
    Array.isArray(data?.runs)
  )
    return data
  if (
    expectList === 'topology' &&
    Array.isArray(data?.devices) &&
    Array.isArray(data.links) &&
    data.positions
  )
    return data
  if (expectList === 'topology')
    throw Error(tr('Topology not available. Update the page.'))
  if (expectList === 'router' && data && Object.hasOwn(data, 'router'))
    return data
  if (expectList === 'guest' && data?.impact) return data
  if (expectList === 'dashboard') {
    if (Array.isArray(data?.cards) && data.settings) return data
    throw Error(tr('Overview Preferences not available.'))
  }
  if (expectList === 'monitor' && Array.isArray(data?.rules)) return data
  if (expectList === 'repositories' && Array.isArray(data?.items)) return data
  if (
    expectList === 'setup' &&
    (typeof data?.initial === 'boolean' || Number.isInteger(data?.step))
  )
    return data
  if (expectList === 'registrationToken') {
    if (!/^[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$/.test(data?.code))
      throw Error(tr('Not valid invitation'))
    return data.code
  }
  if (expectList === 'session') {
    if (!data?.username || !Date.parse(data.expires_at))
      throw Error(tr('invalid session'))
    return data
  }
  if (method === 'GET' && (expectList ? !Array.isArray(data) : !data?.Id))
    throw Error(tr('Pilot API not reachable. Check the configuration of /api.'))
  return data
}
export async function login(
  credentials:
    | { username: string; password: string }
    | { challenge: string; otp: string },
): Promise<string | undefined> {
  const path =
    'challenge' in credentials && credentials.challenge ? 'login/otp' : 'login'
  const { token, challenge } = (await request(path, 'POST', credentials)) || {}
  if (challenge && path === 'login') return challenge
  if (!token) throw Error(tr('Sign-in failed'))
  sessionStorage.removeItem(chatPermissionsKey)
  sessionStorage.removeItem(workspaceKey)
  sessionStorage.setItem('pilot.session', token)
}
export async function list(kind: string) {
  if (kind === 'topology') return networkTopology()
  if (kind === 'gateway') return routerStatus()
  if (kind === 'interfaces') return request('agents/metrics')
  if (kind === 'network') return request('network/nodes')
  if (kind === 'activities')
    return (await request('activities')).map(timelineEntry)
  if (kind === 'ingress')
    return (await request('config')).find(
      (e) => e.key === 'PILOT_INGRESS_ADDRESS',
    )?.value
  if (kind === 'docker') return request('docker-envs')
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
    throw Error(tr('Non-allowed operation'))
  return request(
    'static-' + kind + (row ? '/' + row.id : ''),
    !row ? 'POST' : values ? 'PUT' : 'DELETE',
    values,
  )
}
export async function containers(host, { includeOffline = false } = {}) {
  if (!includeOffline && host.stats?.reachable === false) return []
  return request('docker-envs/' + host.id + '/containers')
}
export const importOldService = (values: object) =>
  request('services/import', 'POST', values)
export async function createService(values) {
  return request('services', 'POST', values)
}
export async function hostHistory(
  id: number | string,
): Promise<import('./metrics').Snapshot[]> {
  if (!/^\d+$/.test(String(id))) return []
  return request('network/nodes/' + id + '/metrics/history')
}
export async function inspectContainer(host, container) {
  const raw = await request(
    'docker-envs/' +
      host.id +
      '/containers/' +
      encodeURIComponent(container.id),
    'GET',
    undefined,
    false,
  )
  if (!raw.Id?.startsWith(container.id))
    throw Error(tr('The container has changed. Refresh the page.'))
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
    networks: Object.entries<Record<string, string>>(
      raw.NetworkSettings?.Networks || {},
    ).map(([name, net]) => ({
      name,
      ip: net?.IPAddress || net?.GlobalIPv6Address,
      gateway: net?.Gateway || net?.IPv6Gateway,
    })),
    mounts: (raw.Mounts || []).map((m) => ({
      type: m.Type,
      source: m.Name || m.Source,
      destination: m.Destination,
      writable: m.RW,
    })),
  }
}
export async function containerAction(host, c, action) {
  if (!['start', 'stop', 'restart', 'update'].includes(action))
    throw Error(tr('Action not valid'))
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
    throw Error(tr('Outcome not confirmed by Pilot'))
  return result
}
export async function setMaintenance(service, enabled) {
  const result = await request(
    'services/' + service.id + '/maintenance',
    'PATCH',
    {
      enabled,
    },
  )
  if (result?.maintenance !== enabled)
    throw Error(tr('Edit not confirmed by Pilot'))
  return result
}
export async function reconcile() {
  const result = await request('reconcile', 'POST', {})
  if (result?.status !== 'queued')
    throw Error(tr('Accodation not confirmed by Pilot'))
  return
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
  const data: Inventory = {},
    errors: Record<string, string> = {}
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
  return {
    data,
    errors,
  }
}
export async function logStream(signal, host, source, tail, service) {
  const query = new URLSearchParams({
    tail,
  })
  if (host) query.set('host_id', host)
  if (source) query.set('container_id', source)
  if (service) query.set('compose', service)
  const token = sessionStorage.getItem('pilot.session')
  const response = await fetch('/api/logs/stream?' + query, {
    headers: {
      Accept: 'text/event-stream',
      ...(token && {
        Authorization: 'Bearer ' + token,
      }),
    },
    signal,
  })
  if (response.status === 401) window.dispatchEvent(new Event('expired'))
  if (
    !response.ok ||
    !response.headers.get('content-type')?.includes('text/event-stream') ||
    !response.body
  )
    throw Error(tr('Log flow not available. Check the Pilot server.'))
  return {
    body: response.body,
    archive: response.headers.get('X-Pilot-Archive') === 'true',
  }
}
export const agents = () => request('agents')
export const updateAgent = (id, repo) =>
  request('agents/' + encodeURIComponent(id) + '/update', 'POST', {
    repo,
  })
export const removeAgent = (id) =>
  request('agents/' + encodeURIComponent(id), 'DELETE')
export const inviteAgent = () => request('agents/invitations', 'POST', {})
export const operations = () => request('operations')
export const activityHistory = () => request('operations/history')
export const prepareDocker = (host_id, action, target) =>
  request('operations', 'POST', {
    host_id,
    action: 'docker.' + action,
    ...target,
  })
export const prepareCheck = (host_id) =>
  request('operations', 'POST', {
    host_id,
    action: 'host.inventory.check',
  })
export const decidePlan = ({ id, version }, cancel = false) =>
  request(
    'operations/' + encodeURIComponent(id) + (cancel ? '/cancel' : '/confirm'),
    'POST',
    {
      version,
    },
  )
export const secretList = () => request('secrets')
export const secretTargets = () => request('secrets/targets')
export function changeSecret(action, item, fields = {}) {
  if (action === 'create') return request('secrets', 'POST', fields)
  return request(
    'secrets/' + encodeURIComponent(item.id) + '/' + action,
    'POST',
    {
      ...fields,
      revision: item.revision,
    },
  )
}
export const scanImages = () => request('docker-envs/scan', 'POST', {})
export const catalogResources = (kind, cached = false) =>
  request('resources/' + kind + (cached ? '?cached=true' : ''))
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
export const inspectRepository = (fields) =>
  request('repositories/inspect', 'POST', fields)
export const repositoryList = () =>
  request('repositories', 'GET', undefined, 'repositories')
export const projectList = () => request('projects')
export const saveHealth = ({ id, health_revision }, health_config) =>
  request('services/' + id + '/health', 'PUT', {
    health_revision,
    health_config,
  })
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
export const planProvider = (
  kind: string,
  key: string,
  revision: string,
  service?: number,
) =>
  request(reconcilePath(service) + 'plan', 'POST', {
    kind,
    key,
    revision,
  })
export const confirmProvider = (id: string, service?: number) =>
  request(reconcilePath(service) + 'confirm', 'POST', {
    id,
  })
export const registerProjectHook = (name) =>
  request('projects/' + encodeURIComponent(name) + '/webhook', 'POST', {})
export const checkProjectBuild = (name) =>
  request('projects/' + encodeURIComponent(name) + '/check-build', 'POST', {})
export const createProject = (fields) => request('projects', 'POST', fields)
export const unlinkProject = (project) =>
  request(
    'projects/' + encodeURIComponent(project.id),
    'DELETE',
    undefined,
    false,
    project.scope,
  )
export const editProject = (name, fields) =>
  request('projects/' + encodeURIComponent(name), 'PUT', fields)
export const verifyInjection = (name, plan) =>
  request('projects/' + encodeURIComponent(name) + '/injection', 'POST', plan)
export const deployProject = (name, body) =>
  request('projects/' + encodeURIComponent(name) + '/deploy', 'POST', body)
export const chatList = () => request('assistant/conversations')
export const chatHistory = (id) =>
  request('assistant/conversations/' + encodeURIComponent(id))
export const chatTask = (id, stop = false) =>
  request(
    'assistant/tasks/' + encodeURIComponent(id) + (stop ? '/stop' : ''),
    'POST',
    {},
  )
// Each event replaces the preview, including after a reconnect.
export async function streamChatTask(id, update, signal) {
  const response = await fetch(
    '/api/assistant/tasks/' + encodeURIComponent(id),
    {
      method: 'POST',
      headers: {
        Accept: 'text/event-stream',
        Authorization: 'Bearer ' + sessionStorage.getItem('pilot.session'),
        'Content-Type': 'application/json',
      },
      body: '{}',
      signal,
    },
  )
  if (response.status === 401) window.dispatchEvent(new Event('expired'))
  if (
    !response.ok ||
    !response.headers.get('content-type')?.includes('text/event-stream')
  ) {
    if (
      response.ok &&
      response.headers.get('content-type')?.includes('application/json')
    )
      return response.json()
    return chatTask(id)
  }
  const reader = response.body.pipeThrough(new TextDecoderStream()).getReader()
  let buffer = ''
  try {
    while (true) {
      const { value, done } = await reader.read()
      if (done) throw new TypeError(tr('Interrupted flow'))
      const lines = (buffer + value).split('\n')
      buffer = lines.pop()
      for (const line of lines) {
        if (!line.startsWith('data:')) continue
        const status = JSON.parse(line.slice(5))
        if (status.done) return status
        update(status)
      }
    }
  } finally {
    await reader.cancel().catch(() => {})
  }
}
export const chatMentions = (query, kind) =>
  request('assistant/mentions', 'POST', {
    query,
    kind,
  })
export const chatTools = (mode, conversation_id, view) =>
  request(
    'assistant/tools',
    'POST',
    {
      mode,
      conversation_id,
    },
    true,
    undefined,
    view,
  )
export const sendChat = (message, conversation_id, mode, view) =>
  request(
    'assistant/messages',
    'POST',
    {
      message,
      conversation_id,
      mode,
      async: true,
    },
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
        'X-Pilot-Language': language,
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
    throw Error(tr('Plan status not available'))
  return response.body
}
export const adoptResource = (kind, { key, revision }) =>
  request('resources/' + kind + '/adopt', 'POST', {
    key,
    revision,
  })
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
  request('services/' + id + '/publish', 'POST', {
    plan,
  })
export const routerStatus = (force = false) =>
  request('network/router', force ? 'POST' : 'GET', undefined, 'router')
export const changeRouter = (data) =>
  request('network/router/change', 'POST', data)
export const organizationList = () => request('repositories/organizations')
export const previewPipeline = (fields) =>
  request('repositories/pipeline/preview', 'POST', fields)
export const publishPipeline = (fields) =>
  request('repositories/pipeline', 'POST', fields)
export async function dashboardLayout(next?: object) {
  return request('dashboard/layout', next ? 'PUT' : 'GET', next, 'dashboard')
}
export async function networkTopology(next?: object) {
  return request('network/topology', next ? 'PUT' : 'GET', next, 'topology')
}
export const notifications = (through) =>
  request(
    'notifications',
    through ? 'PUT' : 'GET',
    through
      ? {
          through,
        }
      : undefined,
  )
export const volumeMounts = async (host) =>
  request('docker-envs/' + host.id + '/volumes')
export async function volumeAction(host, body) {
  return request('docker-envs/' + host.id + '/volumes', 'POST', body)
}
export const hostFiles = (body) => request('files', 'POST', body)
export const workspaceZIP = (files) =>
  request(
    'files/zip',
    'POST',
    {
      files,
    },
    'zip',
  )

export const pveSources = () => request('pve')
export const savePVE = (source, config) =>
  source.id
    ? request('pve/' + source.id, 'PUT', config, false, source.revision)
    : request('pve', 'POST', config)
export const syncPVE = (id) => request('pve/' + id + '/sync', 'POST')
export const removePVE = (source) =>
  request('pve/' + source.id, 'DELETE', undefined, false, source.revision)
export const archiveChat = (id, archived) =>
  request('assistant/conversations/' + encodeURIComponent(id), 'PUT', {
    archived,
  })
export const deleteChat = (id) =>
  request('assistant/conversations/' + encodeURIComponent(id), 'DELETE')

export const configurePVEPower = (source, enabled) =>
  request(
    'pve/' + source.id + '/power',
    enabled ? 'PUT' : 'DELETE',
    enabled ? { enabled: true } : undefined,
    false,
    source.revision,
  )
export const guestPVE = (source, vm, period) =>
  request(
    'pve/' + source.id + '/guests/' + vm.vmid + '?window=' + period,
    'GET',
    undefined,
    'guest',
    source.revision,
  )
export const runPVEPower = (source, vm, action, options) =>
  request(
    'pve/' + source.id + '/power',
    'POST',
    {
      ...options,
      action,
      type: vm.type,
      vmid: vm.vmid,
      name: vm.name || '',
      node: vm.node,
      checked_at: source.checked_at,
      confirm: true,
    },
    false,
    source.revision,
  )

export const registrationToken = (rotate = false): Promise<string> =>
  request(
    'agents/registration-token',
    rotate ? 'POST' : 'GET',
    undefined,
    'registrationToken',
  )
