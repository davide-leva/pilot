import phrases from '../../internal/monitor/phrases.json' with { type: 'json' }

export const groups = {
  service: 'Servizi',
  host: 'Host Docker',
  container: 'Container',
  cert: 'Certificati TLS',
}
export const fields = {
  service: {
    status: [
      'Stato',
      { down: 'Offline', up: 'Online', error: 'Errore', conflict: 'Conflitto' },
    ],
    tls: ['HTTPS', { yes: 'Attivo', no: 'Disattivato' }],
  },
  host: {
    online: ['Stato', { down: 'Offline', up: 'Online' }],
    cpu: ['CPU', '%', 90],
    memory: ['Memoria', '%', 90],
    disk: ['Disco', '%', 90],
    offline: ['Tempo offline', 'min', 2],
  },
  container: {
    state: [
      'Stato',
      {
        running: 'Attivo',
        exited: 'Terminato',
        paused: 'In pausa',
        restarting: 'In riavvio',
        dead: 'Errore',
      },
    ],
    image: ['Aggiornamento', { yes: 'Disponibile', no: 'Assente' }],
    cpu: ['CPU', '%', 85],
    ram: ['Memoria', 'MiB', 512],
  },
  cert: { expiry: ['Scadenza', 'giorni', 15] },
}
export const operators = {
  eq: 'è',
  ne: 'non è',
  gte: '≥',
  gt: '>',
  lte: '≤',
  lt: '<',
}
export function condition(group, key = Object.keys(fields[group])[0]) {
  const [, options, initial] = fields[group][key]
  return {
    key,
    op: initial == null ? 'eq' : key === 'expiry' ? 'lte' : 'gte',
    value: initial ?? Object.keys(options)[0],
  }
}
export function blank() {
  return {
    id: '',
    name: '',
    group: 'service',
    target: '',
    join: 'all',
    conditions: [condition('service')],
    enabled: true,
    severity: 'Alta',
    channel: 'Pannello',
  }
}
const legacy = {
  service: ['service', 'status', 'Servizio offline'],
  host: ['host', 'offline', 'Host irraggiungibile'],
  disk: ['host', 'disk', 'Disco quasi pieno'],
  cpu: ['host', 'cpu', 'CPU elevata'],
  memory: ['host', 'memory', 'Memoria elevata'],
  restart: ['container', 'state', 'Container in riavvio'],
  expiry: ['cert', 'expiry', 'Certificato in scadenza'],
  image: ['container', 'image', 'Nuova immagine disponibile'],
}
export function loadRules(saved) {
  return (
    saved ?? ['service', 'expiry', 'disk', 'restart'].map((key) => ({ key }))
  ).map((r) => {
    if (r.conditions) return r
    const [group, key, name] = legacy[r.key]
    const c = condition(group, key)
    if (r.key === 'restart') c.value = 'restarting'
    if (typeof c.value === 'number') c.value = r.limit ?? c.value
    return {
      ...blank(),
      id: r.key,
      name,
      group,
      conditions: [c],
      severity: r.severity ?? (group === 'service' ? 'Critica' : 'Media'),
      channel: r.channel || 'Pannello',
      enabled: r.enabled ?? true,
    }
  })
}
export function sources(data, now, offline) {
  const result = { service: [], host: [], container: [], cert: [] }
  for (const s of data.services || [])
    result.service.push({
      id: String(s.id),
      name: s.name,
      status: s.status?.code,
      tls: s.tls ? 'yes' : 'no',
      skip:
        s.maintenance ||
        s.enabled === false ||
        s.status?.code === 'maintenance',
    })
  for (const h of data.docker || []) {
    const t = h.stats,
      ok = t?.reachable
    result.host.push({
      id: String(h.id),
      name: h.name,
      online: ok == null ? null : ok ? 'up' : 'down',
      offline: ok === false ? (now - (offline[h.id] ?? now)) / 60000 : null,
      cpu: ok ? t.cpu_usage : null,
      disk: ok ? (100 * t.disk_usage) / t.disk_total : null,
      memory: ok ? (100 * t.ram_usage) / t.ram_total : null,
    })
    for (const c of h.containers || [])
      result.container.push({
        id: h.id + '/' + c.id,
        name: h.name + ' / ' + (c.names?.[0]?.replace(/^\//, '') || c.id),
        state: c.state,
        image:
          c.image_update?.available == null || c.image_update.stale
            ? null
            : c.image_update.available
              ? 'yes'
              : 'no',
        cpu: c.stats?.cpu_usage,
        ram: c.stats?.ram_usage / 1048576,
      })
  }
  for (const c of data.certs || [])
    result.cert.push({
      id: c.domain,
      name: c.domain,
      expiry: Math.ceil((Date.parse(c.expires_at) - now) / 86400000),
    })
  return result
}
export function matches(rule, resources) {
  return resources[rule.group].filter((r) => {
    if (r.skip || (rule.target && r.id !== rule.target)) return false
    return rule.conditions[rule.join === 'all' ? 'every' : 'some'](
      ({ key, op, value }) => {
        const actual = r[key]
        if (
          actual == null ||
          value === '' ||
          (typeof actual === 'number' && !Number.isFinite(actual))
        )
          return false
        switch (op) {
          case 'eq':
            return actual === value
          case 'ne':
            return actual !== value
          case 'gte':
            return actual >= value
          case 'gt':
            return actual > value
          case 'lte':
            return actual <= value
          case 'lt':
            return actual < value
          default:
            return false
        }
      },
    )
  })
}

function quantity(n, singular, plural) {
  return n === 1
    ? '1 ' + singular
    : (n === '' ? '…' : String(n).replace('.', ',')) + plural
}

function describeCondition({ key, op, value }) {
  if (['status', 'online', 'state', 'tls', 'image'].includes(key)) {
    const binary = key === 'tls' || key === 'image'
    const negative = (op === 'ne') !== (binary && value === 'no')
    return phrases.states[binary ? key : value][Number(negative)]
  }
  const n = value === '' ? '' : Number(value)
  if (key === 'expiry') {
    if (n < 0)
      return phrases.expired[op] + ' ' + quantity(-n, 'giorno', ' giorni')
    if (n === 0 && op === 'lt') return 'è scaduto'
    if (n === 0 && op === 'lte') return 'è scaduto o scade in questo momento'
    return phrases.expiry[op] + ' ' + quantity(n, 'giorno', ' giorni')
  }
  if (key === 'offline')
    return (
      'risulta offline da ' +
      phrases.amounts[op] +
      ' ' +
      quantity(n, 'minuto', ' minuti')
    )
  if (key === 'ram')
    return (
      'usa ' +
      phrases.amounts[op] +
      ' ' +
      quantity(n, 'MiB', ' MiB') +
      ' di memoria'
    )
  const percent = (n === '' ? '…' : String(n).replace('.', ',')) + '%'
  const article = Number(/^(8|11?[%,])/.test(percent))
  return (
    'usa ' + phrases.percent[op][article] + percent + ' ' + phrases.metrics[key]
  )
}

export function notificationPreview(rule) {
  const resource = rule.group === 'cert' ? '{domain}' : '{' + rule.group + '}'
  const parts = rule.conditions.map(describeCondition)
  let message =
    phrases.subjects[rule.group] +
    ' ' +
    resource +
    ' ' +
    parts.join(rule.join === 'any' ? ' oppure ' : ' e ')
  const seconds = Number(rule.duration)
  if (seconds > 0) {
    if (
      parts.length > 1 ||
      rule.conditions[0].key === 'offline' ||
      rule.group === 'cert'
    )
      message += '. La situazione persiste'
    message +=
      ' da almeno ' +
      (seconds % 60 === 0
        ? quantity(seconds / 60, 'minuto', ' minuti')
        : quantity(seconds, 'secondo', ' secondi'))
  }
  return (
    message + '. È scattata la regola «' + (rule.name.trim() || '{rule}') + '».'
  )
}
