import {
  serverText,
  tr,
  language,
  languages,
  translate,
  resolveLanguage,
} from './i18n.ts'
import phrases from '../../internal/monitor/phrases.json' with { type: 'json' }

export const groups = {
  service: tr('Services'),
  host: tr('Docker hosts'),
  container: 'Container',
  cert: tr('TLS Certificates'),
}
export const fields = {
  service: {
    status: [
      tr('Status'),
      {
        down: 'Offline',
        up: 'Online',
        error: tr('Error'),
        degraded: tr('Degraded'),
        conflict: tr('Conflict'),
      },
    ],
    tls: ['HTTPS', { yes: tr('Active'), no: tr('Disabled') }],
  },
  host: {
    online: [tr('Status'), { down: 'Offline', up: 'Online' }],
    cpu: ['CPU', '%', 90],
    memory: [tr('Memory'), '%', 90],
    disk: [tr('Disk'), '%', 90],
    offline: [tr('Time Offline'), 'min', 2],
  },
  container: {
    state: [
      tr('Status'),
      {
        running: tr('Active'),
        exited: tr('Exited'),
        paused: tr('Paused'),
        restarting: tr('Restarting'),
        dead: tr('Error'),
      },
    ],
    image: [tr('Update'), { yes: tr('Available'), no: tr('Absent') }],
    cpu: ['CPU', '%', 85],
    ram: [tr('Memory'), 'MiB', 512],
  },
  cert: { expiry: [tr('Expiration'), tr('days'), 15] },
}
export const operators = {
  eq: tr('is'),
  ne: tr('is not'),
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
  service: ['service', 'status', tr('Offline service')],
  host: ['host', 'offline', tr('Unreachable host')],
  disk: ['host', 'disk', tr('Almost full disk')],
  cpu: ['host', 'cpu', tr('High CPU usage')],
  memory: ['host', 'memory', tr('High memory')],
  restart: ['container', 'state', tr('Container restarting')],
  expiry: ['cert', 'expiry', tr('Certificate expiring soon')],
  image: ['container', 'image', tr('New image available')],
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

export function notificationPreview(rule, code = language) {
  const { locale } = languages[resolveLanguage(code)]
  const tr = (message) => translate(code, message)
  const phrase = (text) => serverText(text, code)
  function quantity(n, singular, plural) {
    return n === 1
      ? '1 ' + singular
      : (n === ''
          ? '…'
          : n.toLocaleString(locale, {
              useGrouping: false,
              maximumFractionDigits: 20,
            })) + plural
  }

  function describeCondition({ key, op, value }) {
    if (['status', 'online', 'state', 'tls', 'image'].includes(key)) {
      const binary = key === 'tls' || key === 'image'
      const negative = (op === 'ne') !== (binary && value === 'no')
      return phrase(phrases.states[binary ? key : value][Number(negative)])
    }
    const n = value === '' ? '' : Number(value)
    if (key === 'expiry') {
      if (n !== '' && n < 0)
        return (
          phrase(phrases.expired[op]) +
          ' ' +
          quantity(-n, tr('day'), ' ' + tr('days'))
        )
      if (n === 0 && op === 'lt') return tr('has expired')
      if (n === 0 && op === 'lte') return tr('has expired or expires now')
      return (
        phrase(phrases.expiry[op]) +
        ' ' +
        quantity(n, tr('day'), ' ' + tr('days'))
      )
    }
    if (key === 'offline')
      return (
        tr('has been offline for') +
        ' ' +
        phrase(phrases.amounts[op]) +
        ' ' +
        quantity(n, tr('minute'), ' ' + tr('minutes'))
      )
    if (key === 'ram')
      return (
        tr('uses') +
        ' ' +
        phrase(phrases.amounts[op]) +
        ' ' +
        quantity(n, 'MiB', ' MiB') +
        (' ' + tr('of memory'))
      )
    const percent =
      (n === ''
        ? '…'
        : n.toLocaleString(locale, {
            useGrouping: false,
            maximumFractionDigits: 20,
          })) + '%'
    const article = Number(/^(8|11?[%,])/.test(percent))
    return (
      tr('uses') +
      ' ' +
      phrase(phrases.percent[op][article]) +
      percent +
      ' ' +
      phrase(phrases.metrics[key])
    )
  }

  const resource = rule.group === 'cert' ? '{domain}' : '{' + rule.group + '}'
  const parts = rule.conditions.map(describeCondition)
  let message =
    phrase(phrases.subjects[rule.group]) +
    ' ' +
    resource +
    ' ' +
    parts.join(
      rule.join === 'any' ? ' ' + tr('or') + ' ' : ' ' + tr('and') + ' ',
    )
  const seconds = Number(rule.duration)
  if (seconds > 0) {
    if (
      parts.length > 1 ||
      rule.conditions[0].key === 'offline' ||
      rule.group === 'cert'
    )
      message += tr('. The issue persists')
    message +=
      ' ' +
      tr('for at least') +
      ' ' +
      (seconds % 60 === 0
        ? quantity(seconds / 60, tr('minute'), ' ' + tr('minutes'))
        : quantity(seconds, tr('second'), ' ' + tr('seconds')))
  }
  return (
    message + tr('. Rule triggered «') + (rule.name.trim() || '{rule}') + '».'
  )
}
