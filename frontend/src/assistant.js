import { topology } from './network.js'
import { networkViews } from './subnets.js'
import { sharedNetworks, checkRule, isStream } from './management.js'
import { audit, serviceState, states, names } from './operations.js'
import { proxyInventory } from './demoConfig.js'

const normalize = (s) =>
  s
    .toLowerCase()
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
const network = ['Rete', '#/network'],
  services = ['Servizi', '#/services'],
  proxy = ['Proxy e stream', '#/resources/routes/advanced'],
  shared = ['Reti condivise', '#/network/shared']
const name = (c) => c.names?.[0]?.replace(/^\//, '') || c.id
export function snapshot({
  hosts,
  nodes,
  interfaces,
  apps,
  rules,
  resources,
  manual = [],
}) {
  const graph = topology(nodes, hosts, apps)
  const subnets = networkViews(graph, interfaces, manual)
  const groups = hosts.flatMap(sharedNetworks)
  const { listeners, interfaces: addresses } = proxyInventory(hosts)
  const issues = resources
    ? audit({ ...resources, services: apps })
        .filter(
          (r) =>
            r.service &&
            ['missing', 'changed', 'expired', 'conflict'].includes(r.state),
        )
        .map((r) => ({
          name: r.service.name,
          id: r.service.id,
          kind: r.kind,
          description: names[r.kind] + ' · ' + states[r.state],
        }))
    : []
  return {
    hosts,
    nodes,
    interfaces,
    apps,
    subnets,
    groups,
    rules,
    listeners,
    addresses,
    issues,
    edges: graph.edges.length,
  }
}
export function summary(s) {
  const up = s.hosts.filter((h) => h.stats?.reachable === true).length
  const bad = s.apps.filter((a) => serviceState(a)[1] === 'danger')
  return {
    up,
    bad,
    labels: [
      ['Host raggiungibili', up + '/' + s.hosts.length],
      ['Sottoreti', s.subnets.length],
      ['Servizi offline o in errore', bad.length],
    ],
  }
}
export function modelContext(s) {
  return {
    hosts: s.hosts.map((h) => ({
      name: h.name,
      ip: h.ipAddr,
      reachable: h.stats?.reachable,
      containers: h.containers
        .map((c) => [name(c), c.state, c.network_mode])
        .slice(0, 80),
    })),
    issues: s.issues,
    networks: s.subnets.map((n) => [n.cidr, n.members.size]),
    interfaces: s.addresses.map((i) => [i.name, i.ip]),
    services: s.apps.map((a) => [a.name, a.domain, serviceState(a)[0]]),
    ingress: s.rules.map((r) => [
      r.name,
      r.kind,
      r.domain,
      r.path,
      r.ip,
      r.port,
      r.external,
    ]),
  }
}
export function sensitive(text) {
  return /(?:password|passphrase|authorization|api[_ -]?key|token|secret|chiave privata)\s*[:=]\s*\S|Bearer\s+\S+|-----BEGIN .*PRIVATE KEY|:\/\/[^/\s]+:[^/\s]+@/i.test(
    text,
  )
}
function proposal(text, s) {
  const q = normalize(text)
  const endpoints = [
    ...q.matchAll(/\b((?:\d{1,3}\.){3}\d{1,3}|[a-z][a-z\d.-]*):([0-9]+)\b/g),
  ]
  const kind = /\budp\b/.test(q)
    ? 'UDP'
    : /\btcp\b|\bstream\b|\bssh\b/.test(q)
      ? 'TCP'
      : /redirect|reindirizz/.test(q)
        ? 'Redirect'
        : /proxy|inoltra/.test(q)
          ? 'Proxy'
          : null
  if (!kind) return null
  const id = crypto.randomUUID()
  let rule
  if (['TCP', 'UDP'].includes(kind)) {
    const [, ip, port] = endpoints[0] || []
    const [, target, toPort] = endpoints[1] || []
    const nic = s.addresses.find((i) => i.ip === ip)
    if (!ip || !target)
      return {
        text: 'Indicami ingresso e destinazione, ad esempio “Crea uno stream TCP da 10.0.30.101:2222 a 10.0.5.102:2222”.',
        topic: 'stream',
      }
    if (!nic)
      return {
        text:
          'L’indirizzo ' +
          ip +
          ' non risulta assegnato a un host Docker. Scegli un IP presente nelle interfacce.',
        link: ['Interfacce', '#/network/interfaces'],
      }
    rule = {
      kind,
      host: nic.host,
      ip,
      port,
      target,
      toPort,
      id,
      name: q.includes('gitea') ? 'Gitea' : 'Stream ' + kind + ' ' + port,
    }
  } else {
    const pair = text.match(
      /(?:https?:\/\/)?([a-z0-9-]+(?:\.[a-z0-9-]+)+)(\/[^\s]*)?\s+(?:verso|su|a|->|→)\s+(https?:\/\/\S+)/i,
    )
    if (!pair)
      return {
        text: 'Specifica dominio, percorso e destinazione. Ad esempio “Crea un proxy per foto.example.org verso http://10.0.5.102:2283”.',
        link: proxy,
      }
    const [, domain, path = '/', target] = pair
    rule = {
      kind,
      name: domain,
      domain: domain.toLowerCase(),
      path,
      target,
      id,
      ...(kind === 'Redirect'
        ? {
            status: q.match(/\b(301|302|307|308)\b/)?.[1] || '302',
            query: true,
          }
        : { ws: /websocket/.test(q) }),
    }
  }
  const issue = checkRule(rule, s.rules, s.listeners, s.addresses)
  const stream = isStream(rule)
  const ingress = stream ? rule.ip + ':' + rule.port : rule.domain + rule.path
  return {
    text:
      issue ||
      'Ho preparato una nuova regola. Controlla la destinazione e verifica che sia raggiungibile prima di confermare.',
    rows: [
      ['Tipo', kind + (rule.status ? ' ' + rule.status : '')],
      ['Ingresso', ingress],
      ['Destinazione', stream ? rule.target + ':' + rule.toPort : rule.target],
      [
        'Impatto',
        issue
          ? 'Configurazione bloccata'
          : stream
            ? 'Nuovo ascolto su un solo IP'
            : kind === 'Redirect'
              ? 'Reindirizza i client'
              : 'Inoltra richieste HTTP',
      ],
    ],
    blocked: !!issue,
    draft: issue ? undefined : rule,
    link: proxy,
  }
}

export function answer(text, s, previous = {}) {
  const q = normalize(text)
  const hit = (str) => q.includes(normalize(str))
  const change =
    /\b(crea|aggiungi|modifica|cambia|apri|sposta|configura|imposta|proponi|vorrei|inoltra|reindirizza|esponi|pubblica|proposta|proponimi|attiva|disattiva|chiudi|rimuovi|elimina|riavvia|arresta|spegni|aggiorna)\b/.test(
      q,
    )
  const explicit = s.hosts.find((h) => hit(h.name) || hit(h.ipAddr))
  const follow =
    /^(e |invece|su |quali|mostra|che |le |gli |i |quanti|quante|dettagli|perche|come mai)/.test(
      q,
    )
  const host =
    explicit || (follow ? s.hosts.find((h) => h.id === previous.host) : null)
  const app =
    s.apps.find((a) => hit(a.name) || hit(a.domain)) ||
    (/^(perche|come mai|come (lo|la)|cosa (posso|devo)|proponi una modifica)/.test(
      q,
    ) &&
      s.apps.find((a) => a.id === previous.app))
  const relevant = s.issues.filter((i) => !app || i.id === app.id)
  const group = s.groups.find(
    (g) => hit(g.ref) || g.members.some((c) => hit(name(c))) || hit('vpn'),
  )
  const { bad, labels } = summary(s)
  if (/\b(secret|secrets|password|token|credenziali|chiave privata)\b/.test(q))
    return {
      text: 'Non leggo i valori dei secret. Puoi controllare associazioni e versioni in Deployment.',
      link: ['Secrets', '#/deployment/secrets'],
    }
  if (change || (previous.topic === 'stream' && q.includes(':'))) {
    if (
      /\b(elimina|rimuovi|cambia|modifica|sposta|chiudi|disattiva)\b/.test(q) &&
      /stream|proxy|redirect|porta|ssh/.test(q)
    )
      return {
        text: 'Per cambiare una regola esistente, verifica prima la provenienza e gli altri percorsi dello stesso servizio. Le regole esterne restano in sola lettura.',
        link: proxy,
      }
    if (
      relevant.length &&
      /proponi(mi)? (una )?(modifica|soluzione)|suggerisci|correggi|risolvi/.test(
        q,
      )
    )
      return {
        text: 'Verificherei le differenze tra configurazione desiderata e osservata. Ripristina solo le risorse gestite dopo avere controllato la destinazione. Poi ripeti i controlli HTTP e TLS.',
        rows: relevant.map((i) => [i.name, i.description]),
        link: ['Esamina differenze', '#/reconcile'],
      }
    const draft = proposal(
      previous.topic === 'stream' && !change ? 'stream ' + text : text,
      s,
    )
    if (draft) return draft
    if (group)
      return {
        text:
          'Prima di intervenire su ' +
          group.ref +
          ' sospenderei i container dipendenti, anche quelli di altri stack. Dopo la verifica del tunnel riattiverei i servizi e controllerei le porte pubblicate. Se il tunnel non è disponibile, i dipendenti devono restare isolati.',
        rows: group.members.map((c) => [
          name(c),
          c.labels['com.docker.compose.project'],
        ]),
        link: shared,
      }
    if (app && /manutenzione/.test(q))
      return {
        text:
          'Proposta per ' +
          app.name +
          ': ' +
          (app.maintenance
            ? 'terminare la manutenzione e riprendere i controlli.'
            : 'attivare la manutenzione per sospendere gli avvisi del servizio. Il container resterà in esecuzione.') +
          ' Verifica la scelta nella scheda del servizio.',
        link: [app.name, '#/services/' + app.id],
      }
    if (/aggiorna/.test(q))
      return {
        text: 'Verificherei le immagini disponibili, le dipendenze di rete e la finestra di indisponibilità prima di aggiornare.',
        link: ['Aggiornamenti', '#/updates'],
      }
    return {
      text: 'Quale risorsa vuoi cambiare? Posso preparare un proxy, un redirect o uno stream, oppure valutare la manutenzione di un servizio. Nessuna modifica eseguita.',
      unknown: true,
    }
  }
  if (
    !app &&
    /differenz|riconcilia|perche|problemi|anomal|guast|critic|\bdns\b|certificat/.test(
      q,
    )
  ) {
    const filtered = s.issues.filter(
      (i) =>
        (!host ||
          s.apps.find((a) => a.id === i.id)?.docker_env_id === host.id) &&
        (!hit('dns') || i.kind === 'records') &&
        (!hit('certificat') || i.kind === 'certs'),
    )
    return {
      text:
        filtered.length +
        ' differenze rilevate tra le risorse dei servizi. Controlla la riconciliazione prima di intervenire.',
      rows: filtered.map((i) => [i.name, i.description]),
      link: ['Riconciliazione', '#/reconcile'],
    }
  }
  if (group || /reti condivise|namespace|tunnel/.test(q)) {
    const g = group || s.groups[0]
    if (!g?.owner)
      return {
        text: 'Non ho dati sufficienti per identificare la rete condivisa.',
        link: shared,
      }
    return {
      text:
        g.ref +
        ' su ' +
        g.host.name +
        ' è ' +
        (g.owner.state === 'running' ? 'attivo' : 'fermo') +
        '. ' +
        g.members.length +
        ' container condividono la rete. Lo stato del container non conferma la salute del tunnel VPN.',
      rows: g.members.map((c) => [
        name(c),
        c.state +
          ' · ' +
          (g.owner.ports
            .filter((p) => p.app === c.id)
            .map((p) => p.public_port + ' → ' + p.private_port)
            .join(', ') || 'porta da verificare'),
      ]),
      link: shared,
    }
  }
  const port =
    q.match(/(?:porta|port|tcp|udp)\s*(\d{1,5})\b/)?.[1] ||
    (/\bssh\b/.test(q) ? '22' : null)
  if (port) {
    const rows = [...s.listeners, ...s.rules.filter(isStream)]
      .filter(
        (r) =>
          (!host || host.id === r.host) &&
          +r.port === +port &&
          (!/udp/.test(q) || r.kind === 'UDP') &&
          (!/tcp|ssh/.test(q) || r.kind === 'TCP'),
      )
      .map((r) => [
        r.name,
        r.kind +
          ' · ' +
          r.ip +
          ':' +
          r.port +
          (r.target ? ' → ' + r.target + ':' + r.toPort : ''),
      ])
    return {
      host: host?.id,
      text: rows.length
        ? 'Ascolti registrati per la porta ' +
          port +
          '. Gli indirizzi 0.0.0.0 coprono tutte le interfacce IPv4 dello stesso host.'
        : 'Nessun ascolto registrato per questa porta. Verifica sull’host prima di usarla.',
      rows,
      link: proxy,
    }
  }
  if (
    /proxy|stream|redirect|studio|ingress|gitea/.test(q) &&
    !(/stato|online|offline/.test(q) && app)
  ) {
    const matches = s.rules.filter(
      (r) => hit(r.name) || (r.domain && hit(r.domain)),
    )
    const list = matches.length ? matches : s.rules
    return {
      text:
        list.length +
        ' regole nell’inventario avanzato. Le regole esterne sono in sola lettura.',
      rows: list.map((r) => [
        r.name + ' · ' + r.kind,
        (isStream(r) ? r.ip + ':' + r.port : r.domain + r.path) +
          (r.external ? ' · esterna' : ''),
      ]),
      link: proxy,
    }
  }
  if (app) {
    const h = s.hosts.find((x) => x.id === app.docker_env_id)
    return {
      app: app.id,
      host: h?.id,
      text:
        app.name +
        ' · ' +
        serviceState(app)[0] +
        '.' +
        (app.status?.code === 'down'
          ? ' Controlla il container, la risoluzione DNS e la destinazione del proxy.'
          : ''),
      rows: [
        ['Dominio', app.domain],
        ['Host', h?.name || 'Da verificare'],
        ...relevant.map((i) => ['Differenza', i.description]),
      ],
      link: [app.name, '#/services/' + app.id],
    }
  }
  if (/aggiornament|immagini/.test(q)) {
    const updates = s.hosts
      .filter((h) => !host || h === host)
      .flatMap((h) =>
        h.containers
          .filter((c) => c.image_update?.available && !c.image_update.stale)
          .map((c) => [
            h.name,
            name(c) + ' → ' + (c.image_update.latest_version || 'disponibile'),
          ]),
      )
    return {
      text: updates.length + ' immagini con aggiornamenti disponibili.',
      rows: updates,
      link: ['Aggiornamenti', '#/updates'],
    }
  }
  if (
    /serviz|offline|problemi|anomal|guast|critic|down|non funzion|irraggiungib/.test(
      q,
    ) &&
    !hit('container')
  ) {
    const onlyBad =
      /offline|problemi|anomal|guast|critic|down|non funzion|irraggiungib/.test(
        q,
      )
    const apps = (onlyBad ? bad : s.apps).filter(
      (a) => !host || a.docker_env_id === host.id,
    )
    return {
      host: host?.id,
      text:
        apps.length +
        ' servizi ' +
        (onlyBad ? 'offline o in errore' : 'nell’inventario') +
        (host ? ' su ' + host.name : '') +
        '.',
      rows: apps.map((a) => [a.name, serviceState(a)[0]]),
      link: services,
    }
  }
  if (/interfacc|indirizz|eth\d|\bip\b/.test(q)) {
    const rows = s.addresses.filter((i) => !host || i.host === host.id)
    return {
      host: host?.id,
      text:
        'Indirizzi delle interfacce Docker' +
        (host ? ' su ' + host.name : '') +
        '.',
      rows: rows.map((i) => [i.name, i.ip]),
      link: ['Interfacce', '#/network/interfaces'],
    }
  }
  if (/container|docker|fermi|spenti/.test(q)) {
    const all = s.hosts
      .filter((h) => !host || host === h)
      .flatMap((h) => h.containers.map((c) => [h.name, c]))
    const stopped = all.filter(([, c]) => c.state !== 'running')
    return {
      host: host?.id,
      text:
        all.length -
        stopped.length +
        ' container in esecuzione su ' +
        all.length +
        '. ' +
        (stopped.length ? 'Questi non sono in esecuzione.' : ''),
      rows: stopped.map(([h, c]) => [h, name(c) + ' · ' + c.state]),
      link: ['Docker', '#/docker'],
    }
  }
  if (host) {
    return {
      host: host.id,
      text:
        host.name +
        ' · ' +
        (host.stats?.reachable === true
          ? 'raggiungibile'
          : host.stats?.reachable === false
            ? 'offline'
            : 'stato sconosciuto') +
        '.',
      rows: [
        ['Indirizzo', host.ipAddr],
        ['CPU', host.stats.cpu_usage + '%'],
        [
          'RAM',
          Math.round((host.stats.ram_usage / host.stats.ram_total) * 100) + '%',
        ],
        ['Container', host.containers.length],
      ],
      link: [host.name, '#/network/host/' + host.id],
    }
  }
  if (/sottoret|subnet|cidr|\blan\b|\breti\b/.test(q))
    return {
      text: s.subnets.length + ' sottoreti rilevate.',
      rows: s.subnets.map((n) => [n.cidr, n.members.size + ' nodi']),
      link: network,
    }
  if (
    /rete|network|stato|infrastruttura|panoramica|situazione|host|server|nodi|come va|come sta|salute/.test(
      q,
    )
  )
    return {
      text:
        'La rete comprende ' +
        s.nodes.length +
        ' nodi e ' +
        s.edges +
        ' collegamenti. ' +
        (bad.length
          ? 'Controlla ' + bad.map((a) => a.name).join(', ') + '.'
          : 'Non risultano servizi offline.'),
      rows: [
        ...labels,
        ...s.hosts.map((h) => [
          h.name,
          h.ipAddr +
            ' · ' +
            (h.stats?.reachable === true
              ? 'online'
              : h.stats?.reachable === false
                ? 'offline'
                : 'sconosciuto'),
        ]),
      ],
      link: network,
    }
  return {
    unknown: true,
    text: 'Puoi specificare un host, un servizio o la modifica che hai in mente? Per esempio, chiedimi quali servizi sono offline o come esporre un’app tramite proxy.',
  }
}
