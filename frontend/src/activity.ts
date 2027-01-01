import { language, serverText, translate } from './i18n.ts'

const separator = ' · '
const commandLabels = {
  'docker.start': 'Startup',
  'docker.stop': 'Shutdown',
  'docker.restart': 'Restart [noun]',
  'docker.update': 'Image update',
  'host.inventory.check': 'Check inventory',
}
export const commands = Object.fromEntries(
  Object.entries(commandLabels).map(([id, key]) => [
    id,
    translate(language, key),
  ]),
)

// Old rows contain Italian labels. Only interpret fields written by Pilot.
// Names, references, command output and other free text must stay intact.
const aliases = new Map([
  ['Autorizzazione revocata', 'Authorization revoked'],
  ['Stato verificato', 'State verified'],
  ['Inventario Docker non disponibile', 'Docker inventory unavailable'],
  [
    'Regola sospesa, guasto rientrato o destinazione cambiata',
    'Rule suspended, issue resolved or target changed',
  ],
  [
    'Controllo preliminare non superato. Verifica configurazione e immagine.',
    'Preflight check failed. Check configuration and image.',
  ],
  [
    'L’agent non ha confermato il comando. Controlla il container.',
    'The agent did not confirm the command. Check the container.',
  ],
  [
    'Compose non confermato. Controlla lo stato dello stack sull’host.',
    'Compose unconfirmed. Check the stack on the host.',
  ],
  [
    'Compose ha confermato l’avvio del servizio.',
    'Compose confirmed service startup.',
  ],
  [
    'Servizio raggiungibile via HTTPS. Verifica di salute superata.',
    'Service reachable over HTTPS. Health check passed.',
  ],
  [
    'Non ci sono release sane da ripristinare.',
    'No healthy release to restore.',
  ],
  [
    'Il piano è scaduto o le dipendenze sono cambiate. Verifica di nuovo la release.',
    'The plan expired or dependencies changed. Verify the release again.',
  ],
  ['Elimina snapshot', 'Delete snapshot'],
  ['Percorsi', 'Locations'],

  ['Spostamento', 'Move'],
  ['Avvio', 'Start'],
  ['Riavvio', 'Restart'],
  ['Ripristino', 'Restore'],
  ['Comando inviato', 'Command sent'],
])
const label = (value, code) =>
  translate(code, aliases.get(value) ?? serverText(value, 'en'))
const enums = new Map([
  ['routes', 'Routes'],
  ['certs', 'Certificates'],
  ['records', 'Records'],
  ['streams', 'Streams'],
  ['locations', 'Locations'],
  ['redirects', 'Redirects'],
  ['create', 'Create'],
  ['rotate', 'Rotate'],
  ['update', 'Update'],
  ['delete', 'Delete'],
  ['verified', 'Verified'],
  ['uncertain', 'Uncertain'],
  ['failed', 'Failed'],
  ['static', 'Static'],
  ['external', 'External'],
  ['assistant', 'Assistant'],
  ['agent', 'Agent'],
  ['instance', 'Instance'],
])

function catalogMessage(message, code) {
  const parts = message.split(separator)
  const [first, second, third] = parts
  const key = label(first, 'en')
  const t = (key: string, values?: Parameters<typeof translate>[2]) =>
    translate(code, key, values)
  const field = (i) => {
    if (enums.has(parts[i])) parts[i] = t(enums.get(parts[i]))
  }
  const metrics = message.match(
    /^(?:AI task (?:completed|partial|interrupted)|Intervento AI (?:completato|parziale|interrotto)) · (?:Calls )?(\d+)(?: chiamate)? · (?:Retries )?(\d+)(?: recuperi)? · (?:Tokens )?(\d+)(?: token)?$/,
  )
  if (metrics) {
    const [, calls, retries, tokens] = metrics.map(Number)
    return (
      t(key) +
      separator +
      t('Calls {calls} · Retries {retries} · Tokens {tokens}', {
        calls,
        retries,
        tokens,
      })
    )
  }
  const update = first.match(
    /^(?:Agent update on host|Aggiornamento agent host) (\d+)$/,
  )
  parts[0] = update ? t('Agent update on host {id}', { id: update[1] }) : t(key)
  switch (key) {
    case 'Settings':
    case 'Static configuration updated':
      field(1)
      break
    case 'Resource management':
      field(1)
      field(2)
      break
    case 'Resource adopted as static':
    case 'DNS and proxy publication':
      field(2)
      break
    case 'npm':
    case 'technitium':
    case 'cloudflare':
      field(1)
      field(2)
      field(3)
      break
    case 'Change verified':
    case 'Result needs verification':
    case 'Verification failed, proxy restored':
      if (parts.length >= 4)
        parts[parts.length - 1] = parts
          .at(-1)
          .replace(/^(?:plan|piano) /, t('Plan') + ' ')
      break
    case 'DNS-01 certificate issued':
    case 'DNS-01 certificate renewed':
    case 'DNS-01 renewal unconfirmed':
    case 'Publication verified on NPM and Cloudflare':
      if (third) parts[2] = label(third, code)
      break
    case 'Files': {
      if (second) parts[1] = label(second, code)
      const files = third?.match(/^(?:Files )?(\d+)(?: file)?$/)
      if (files) parts[2] = t('Files {count}', { count: Number(files[1]) })
      if (parts[3]) parts[3] = label(parts[3], code)
      break
    }
  }
  return parts.join(separator)
}

export function pveResource(resource, code: string = language) {
  if (!resource?.startsWith('PVE · ')) return resource
  const parts = resource.split(separator)
  parts[1] = label(parts[1], code)
  return parts.join(separator)
}

function diagnostic(text, code) {
  const t = (key: string, values?: Parameters<typeof translate>[2]) =>
    translate(code, key, values)
  for (const [pattern, key] of [
    [
      /^(?:Check publication of|Controlla la pubblicazione di) (.+)$/,
      'Check publication of {domain}',
    ],
    [
      /^(?:HTTP check failed for|Verifica HTTP non riuscita per) (.+)$/,
      'HTTP check failed for {domain}',
    ],
  ] as const) {
    const match = text.match(pattern)
    if (match) return t(key, { domain: match[1] })
  }
  const secret = text.match(
    /^(?:Missing secret for|Manca il secret per) (.+)\.$/,
  )
  if (secret)
    return t('Missing secret for {variable}.', { variable: secret[1] })
  const host = text.match(
    /^(?:Update and reconnect pilot-agent with Docker Compose on|Aggiorna e riconnetti pilot-agent con Docker Compose su) (.+)\.$/,
  )
  if (host)
    return t(
      'Update and reconnect pilot-agent with Docker Compose on {host}.',
      { host: host[1] },
    )
  const retry = text.match(
    /^(.+)\. (?:Check Proxmox before retrying|Verifica Proxmox prima di riprovare)$/,
  )
  if (retry)
    return label(retry[1], code) + '. ' + t('Check Proxmox before retrying')
  const permission = text.match(
    /^(?:Permesso|Permission) (\S+) (?:non disponibile per questo ospite|unavailable for this guest)$/,
  )
  if (permission)
    return t('Permission {permission} unavailable for this guest', {
      permission: permission[1],
    })
  const checks = text.match(
    /^Agent online · (?:Docker services verified · HTTP verified for|Servizi Docker verificati · HTTP verificato su) (\d+) (?:of|di) (\d+) (?:services|servizi)$/,
  )
  if (checks)
    return t(
      'Agent online · Docker services verified · HTTP verified for {done} of {total} services',
      { done: +checks[1], total: +checks[2] },
    )
  const translated = label(text, code)
  if (translated !== text) return translated
  const compound = text.match(
    /^(Verification failed\.|Verifica fallita\.|Snapshot unconfirmed\. No restart\.|Snapshot non confermato\. Nessun riavvio\.) (.+)$/,
  )
  if (compound) return label(compound[1], code) + ' ' + label(compound[2], code)
  return text
}

export function activityMessage(message, kind, code: string = language) {
  if (!message) return message
  if (kind === 'catalog') return catalogMessage(message, code)
  if (kind === 'console') {
    const exit = message.match(/^exit:(-?\d+)$/)
    if (exit) return translate(code, 'Exit code {code}', { code: exit[1] })
    if (message === 'granted:full')
      return translate(code, 'Full access granted')
    if (message === 'revoked') return translate(code, 'Access revoked')
  }
  const parts = message.split(separator)
  if (kind === 'secret' && parts[0] === 'Secret' && enums.has(parts[1])) {
    parts[0] = translate(code, 'Secret')
    parts[1] = translate(code, enums.get(parts[1]))
    return parts.join(separator)
  }
  if (kind === 'operation' && Object.hasOwn(commandLabels, parts[0])) {
    return (
      translate(code, commandLabels[parts[0]]) +
      separator +
      activityMessage(parts.slice(1).join(separator), 'docker', code)
    )
  }
  if (
    parts.length > 1 &&
    (kind === 'docker' || (kind === 'pve' && parts[0].startsWith('Snapshot ')))
  ) {
    return (
      parts[0] + separator + diagnostic(parts.slice(1).join(separator), code)
    )
  }
  return diagnostic(message, code)
}

// The API keeps the combined message for existing clients and exposes the
// resource separately so a VM name cannot be mistaken for an event label.
export function timelineEntry(event) {
  const { message, source, pve_resource: resource } = event
  const prefix = resource + separator
  return {
    ...event,
    message:
      resource && message.startsWith(prefix)
        ? pveResource(resource) +
          separator +
          activityMessage(message.slice(prefix.length), 'pve')
        : activityMessage(message, source),
  }
}
