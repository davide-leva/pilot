import { providerNames as providers } from './providers.ts'
import { tr } from './i18n.ts'
// Each card stores its own selection. An omitted setting follows the full
// inventory, while an explicit empty array intentionally selects nothing.
export const cardSource = {
  pveNodes: 'pve',
  pveGuests: 'pve',
  pveStorage: 'pve',
  services: 'services',
  maintenance: 'services',
  catalog: 'services',
  uptime: 'services',
  healthSummary: 'services',
  latency: 'services',
  https: 'services',
  issues: 'services',
  maintenanceList: 'services',
  agents: 'agents',
  providers: 'providers',
  activity: 'activity',
  hosts: 'docker',
  hostStatus: 'docker',
  resources: 'docker',
  containers: 'docker',
  cpu: 'docker',
  memory: 'docker',
  disk: 'docker',
  offline: 'docker',
  distribution: 'docker',
  freeDisk: 'docker',
  hostReachability: 'docker',
  cpuHistory: 'network',
  ramHistory: 'network',
  diskHistory: 'network',
  downHistory: 'network',
  dns: 'records',
  proxy: 'routes',
  certs: 'certs',
  expiry: 'certs',
  inventory: 'inventory',
  router: 'devices',
}

export const inventoryTypes = [
  ['records', tr('DNS records')],
  ['routes', 'Proxy'],
  ['redirects', tr('Redirects')],
  ['streams', 'Stream TCP/UDP'],
  ['locations', tr('Paths')],
  ['certs', tr('Certificates')],
]
const activityTypes = [
  ['catalog', tr('Catalog')],
  ['operation', tr('Operations')],
  ['secret', 'Secret'],
]

const labels = {
  pve: [tr('PVE nodes'), tr('node'), tr('All nodes, even future ones')],
  services: [
    tr('Services'),
    tr('service'),
    tr('All services, including future services'),
  ],
  docker: [tr('Docker hosts'), 'host', tr('All hosts, even future hosts')],
  network: ['Host', 'host', tr('All hosts, even future hosts')],
  agents: ['Agent', 'agent', tr('All agents, even future agents')],
  providers: ['Provider', 'provider', tr('All providers, even future ones')],
  records: [
    tr('DNS records'),
    tr('DNS record'),
    tr('All records, even future records'),
  ],
  routes: [
    tr('Record Proxy'),
    'record proxy',
    tr('All records, even future records'),
  ],
  certs: [
    tr('Certificates'),
    tr('certificate'),
    tr('All certificates, even future certificates'),
  ],
  devices: [tr('Devices'), tr('device'), tr('All devices, even future ones')],
  activity: [tr('Sources of activities'), tr('source'), tr('All sources')],
  inventory: [
    tr('Types of resources'),
    tr('type of resource'),
    tr('All types of resources'),
  ],
}

function describe(source, item) {
  switch (source) {
    case 'pve':
      return [item.key, item.name, item.origin]
    case 'services':
      return [item.id, item.name, item.domain]
    case 'agents':
      return [
        item.id,
        item.hostname,
        [item.ip, item.version && 'v' + item.version.replace(/^v/, '')]
          .filter(Boolean)
          .join(' · '),
      ]
    case 'docker':
      return [item.id, item.name, item.ipAddr]
    case 'network':
      return [
        item.hostNodeId ?? item.id,
        item.name,
        item.address || item.ipAddr,
      ]
    case 'providers':
      return [
        item.kind,
        providers[item.kind] ?? item.kind,
        item.zone || item.endpoint,
      ]
    case 'inventory':
    case 'activity':
      return item
    case 'devices':
      return [
        item.mac?.replace(/[:-]/g, '').toLowerCase() || item.ip,
        item.name || item.ip || item.mac,
        [item.ip, item.mac].filter(Boolean).join(' · '),
      ]
    default:
      return [
        item.key || item.domain || item.name,
        item.domain || item.name || item.key,
        [item.record_type, item.value || item.upstream || item.name]
          .filter(Boolean)
          .join(' · '),
      ]
  }
}

export function cardOptions(id, sources) {
  const source = cardSource[id]
  const [title, singular, all] = labels[source]
  const rows = sources[source]
  if (!rows) return { title, singular, all, loading: rows === null }
  const options = new Map()
  for (const row of rows) {
    const [key, name, detail] = describe(source, row)
    if (key != null && key !== '')
      options.set(key, { id: key, name: name || String(key), detail })
  }
  return { title, singular, all, items: [...options.values()] }
}

export function cardRows(id, sources, settings) {
  const source = cardSource[id]
  const rows = source === 'activity' ? sources.activities : sources[source]
  if (!settings[id] || !rows) return rows
  const selected = new Set(settings[id])
  return rows.filter((row) =>
    selected.has(source === 'activity' ? row.source : describe(source, row)[0]),
  )
}

export function dashboardSources(data, extra) {
  return {
    ...data,
    ...extra,
    activity: activityTypes,
    inventory: inventoryTypes,
    devices: extra.router?.snapshot?.data?.network?.devices,
    network: extra.network?.length
      ? extra.network
      : data.docker?.filter((h) => h.stats?.reachable),
  }
}
