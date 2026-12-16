import { dependencies } from './management.js'

export const scopeOf = (p) => 'project/' + p.id
export const projectLink = (p, section = 'overview') =>
  '#/deployment/projects/' + p.id + '/' + section
export const refName = (name) => name.toLowerCase().replaceAll('_', '-')
export const refOf = (p, name) =>
  'secret://' + p.id + '/' + (p.required[name] || refName(name))
export function references(p, vault) {
  const items = vault?.items || []
  return Object.keys(p.required).map((name) => ({
    name,
    ref: refOf(p, name),
    item: p.links?.[name]
      ? items.find(
          (i) => i.id === p.links[name] && !i.scope.startsWith('project/'),
        )
      : items.find((i) => i.scope === scopeOf(p) && i.name === name),
  }))
}
export function makeProject({
  id,
  name,
  repo,
  branch = 'main',
  host,
  stack,
  workflow = 'build',
  health,
  required = {},
  auto = false,
  rollback = true,
}) {
  return {
    id,
    name,
    repo,
    branch,
    host,
    stack,
    workflow,
    health,
    required,
    auto,
    rollback,
    builds: [],
    history: [],
    live: null,
    allowed: true,
  }
}
const randomHex = (n) =>
  Array.from(crypto.getRandomValues(new Uint8Array(n)), (x) =>
    x.toString(16).padStart(2, '0'),
  ).join('')
export function receive(
  p,
  scenario = 'success',
  delivery = crypto.randomUUID(),
) {
  if (p.builds.some((b) => b.delivery === delivery)) return p
  const b = {
    delivery,
    number: (p.builds[0]?.number || 0) + 1,
    date: new Date().toISOString(),
    repo: p.repo,
    branch: p.branch,
    workflow: p.workflow,
    sha: randomHex(20),
    digest: scenario === 'missing' ? null : 'sha256:' + randomHex(32),
    status: scenario === 'failure' ? 'failure' : 'success',
    verified: scenario !== 'unsigned',
    complete: true,
  }
  if (b.status === 'failure') b.digest = null
  return { ...p, builds: [b, ...p.builds] }
}
export function projectsOf(data, stacks, services) {
  if (data.projects) return data.projects
  const studio = makeProject({
    id: 'studio',
    name: 'Studio',
    repo: 'https://gitea.avel.space/avel/studio.git',
    host: 1,
    stack: 'studio',
    health: 'https://studio.avel.space/api/health',
    required: { DATABASE_URL: 'database', API_KEY: 'api-key' },
  })
  // Stable sample identifiers keep the preview identical until its first save.
  studio.builds = [
    {
      number: 42,
      delivery: 'studio-42',
      repo: studio.repo,
      branch: 'main',
      workflow: 'build',
      date: '2026-12-16T08:30:00Z',
      sha: '7ec1d2b4'.repeat(5),
      digest: 'sha256:' + 'cf82ba4e'.repeat(8),
      status: 'success',
      complete: true,
      verified: true,
    },
  ]
  const result = [studio]
  for (const source of data.sources || []) {
    const target = stacks.find((s) => s.id === source.id)
    if (!target) continue
    const id =
      target.name === 'studio' || result.some((x) => x.id === target.name)
        ? target.name + '-' + target.host.id
        : target.name
    const scopes = [
      target.id,
      ...services
        .filter(
          (s) =>
            s.docker_env_id === target.host.id &&
            target.containers.some((c) => c.id === s.docker_container_id),
        )
        .map((s) => 'service/' + s.id),
    ]
    const p = makeProject({
      id,
      name: target.name === 'vpn' ? 'VPN' : target.name,
      repo: source.repo,
      branch: source.branch,
      host: target.host.id,
      stack: target.name,
      health: 'https://' + id + '.example.org/health',
    })
    p.legacy = source
    const prior = (data.vault?.items || []).filter((i) =>
      scopes.includes(i.scope),
    )
    p.required = Object.fromEntries(prior.map((i) => [i.name, refName(i.name)]))
    p.links = Object.fromEntries(
      prior
        .filter((i) => prior.filter((j) => j.name === i.name).length === 1)
        .map((i) => [i.name, i.id]),
    )
    result.push(p)
  }
  return result
}
export function validProject(d, projects) {
  if (!/^[a-z][a-z0-9-]{0,47}$/.test(d.id) || !d.name.trim())
    return 'Usa un identificativo minuscolo con lettere, numeri e trattini.'
  if (
    !/^[a-z0-9][a-z0-9_-]*$/.test(d.stack) ||
    !/^[-\w.]+$/.test(d.workflow) ||
    !/^[-\w./]+$/.test(d.branch) ||
    d.branch.includes('..')
  )
    return 'Controlla stack, workflow e ramo.'
  let repo, health
  try {
    repo = new URL(d.repo)
    health = new URL(d.health)
  } catch {}
  if (
    !repo ||
    repo.protocol !== 'https:' ||
    !/^\/[\w.-]+\/[\w.-]+\/?$/.test(repo.pathname) ||
    repo.username ||
    repo.password ||
    repo.search ||
    repo.hash
  )
    return 'Usa un repository HTTPS Gitea nel formato organizzazione/repository, senza credenziali.'
  if (
    !health ||
    !['https:', 'http:'].includes(health.protocol) ||
    health.username ||
    health.password ||
    health.search ||
    health.hash
  )
    return 'Inserisci un URL di verifica senza credenziali, parametri o frammenti.'
  if (
    projects.some(
      (p) => p.id === d.id || (p.host === d.host && p.stack === d.stack),
    )
  )
    return 'Identificativo o destinazione già in uso.'
  if (Object.keys(d.required).some((n) => !/^[A-Z_][A-Z0-9_]*$/.test(n)))
    return 'Controlla i nomi delle variabili richieste.'
}
export function buildIssue(p, b) {
  if (!b) return 'Nessuna build ricevuta'
  if (
    !b.verified ||
    !b.complete ||
    b.repo !== p.repo ||
    b.workflow !== p.workflow ||
    b.branch !== p.branch
  )
    return 'Evento non verificato'
  if (b.status !== 'success') return 'Build fallita'
  if (!/^[0-9a-f]{40}$/.test(b.sha) || !/^sha256:[0-9a-f]{64}$/.test(b.digest))
    return 'Digest non verificato'
  return ''
}
export function releasePlan(p, b, ctx) {
  const host = ctx.hosts.find((h) => h.id === p.host)
  const stack = ctx.stacks.find(
    (s) => s.host.id === p.host && s.name === p.stack,
  )
  const groups = stack ? dependencies(stack) : []
  const refs = references(p, ctx.data.vault)
  const missing = refs.filter((r) => !r.item)
  const versions = refs.map((r) => ({
    name: r.name,
    ref: r.ref,
    version: r.item?.version,
    id: r.item?.id,
  }))
  const routes = (
    p.id === 'studio'
      ? [
          ['studio.avel.space', '/', 3000],
          ['studio.avel.space', '/mcp', 3003],
          ['prstudio.avel.space', '/', 3001],
        ]
      : [[new URL(p.health).hostname, '/', null]]
  ).map(([domain, path, port]) => {
    const current = ctx.data.rules?.find(
      (r) => r.domain === domain && r.path === path,
    )
    const conflict =
      current && current.name.toLowerCase() !== p.name.toLowerCase()
    return {
      domain,
      path,
      port,
      conflict,
      action: conflict
        ? 'Conflitto'
        : current?.external
          ? 'Esterna · sola lettura'
          : current
            ? 'Verifica'
            : 'Crea',
    }
  })
  const unchanged =
    p.history[0]?.status !== 'Intervento richiesto' &&
    p.live?.sha === b?.sha &&
    !!b &&
    JSON.stringify(p.live.versions) === JSON.stringify(versions)
  const blockers = [
    buildIssue(p, b),
    !p.allowed && 'Deploy non autorizzato',
    p.resources === false && 'Provider non autorizzato',
    routes.some((r) => r.conflict) &&
      'Regola di ingresso già utilizzata da un altro servizio',

    (!host || host.stats?.reachable === false) && 'Host non disponibile',
    groups.some((g) => g.owner?.state !== 'running') &&
      'Rete condivisa non disponibile',
    missing.length &&
      'Secret mancanti: ' + missing.map((r) => r.name).join(', '),
  ].filter(Boolean)
  return {
    host,
    stack,
    groups,
    refs,
    versions,
    missing,
    blockers,
    unchanged,
    routes,
  }
}
export function deploy(p, b, ctx, scenario = 'healthy', mode = 'manual') {
  const recorded = p.builds.find((x) => x.delivery === b?.delivery)
  if (!recorded || recorded.sha !== b.sha || recorded.digest !== b.digest)
    throw Error('Build non trovata')
  b = recorded
  const plan = releasePlan(p, b, ctx)
  if (plan.blockers.length) throw Error(plan.blockers[0])
  if (
    mode === 'auto' &&
    (!p.auto ||
      p.builds[0].delivery !== b.delivery ||
      p.history.some((h) => h.delivery === b.delivery))
  )
    return p
  if (plan.unchanged) return p
  const healthy = scenario === 'healthy'
  const rollback =
    !healthy && scenario !== 'irreversible' && p.rollback && !!p.live
  const entry = {
    date: new Date().toISOString(),
    mode,
    delivery: b.delivery,
    number: b.number,
    sha: b.sha,
    digest: b.digest,
    versions: plan.versions,
    routes: plan.routes,
    status: healthy
      ? 'Sano'
      : rollback
        ? 'Ripristinato'
        : 'Intervento richiesto',
    restored: rollback ? p.live.sha : null,
    log: [
      'Compose fissato al digest della build ' + b.number,
      'Riconciliazione delle risorse gestite',
      healthy
        ? 'Verifica HTTP superata'
        : 'Verifica HTTP fallita dopo 5 tentativi',
      ...(rollback
        ? ['Ripristino della release sana e verifica HTTP superata']
        : scenario === 'irreversible'
          ? ['Migrazione irreversibile, ripristino sospeso']
          : []),
      'Notifica Telegram simulata',
    ],
  }
  return {
    ...p,
    live: healthy ? entry : p.live,
    history: [entry, ...p.history],
  }
}
export function manifests(p, host, b, groups) {
  const image = p.repo
    .replace(/^https:\/\//, '')
    .replace(/\.git\/?$/, '')
    .replace(/\/$/, '')
  const refs = Object.keys(p.required).map((n) => '  ' + n + ': ' + refOf(p, n))
  const domain = new URL(p.health).hostname
  return {
    'pilot.yml': [
      'version: 1',
      'name: ' + p.id,
      'deploy:',
      '  host: ' + host.name.toLowerCase(),
      '  stack: ' + p.stack,
      '  compose: compose.yml',
      '  triggers:',
      '    - event: build.success',
      '      workflow: ' + p.workflow,
      '      branch: ' + p.branch,
      '  healthcheck:',
      '    url: ' + p.health,
      '    timeout: 60s',
      '    retries: 5',
      '  rollback:',
      '    enabled: ' + p.rollback,
      '    on_failure: ' + p.rollback,
      refs.length ? 'secrets:' : 'secrets: {}',
      ...refs,
      'resources:',
      '  proxy: proxy.yml',
      '  monitoring: monitoring.yml',
      'notifications:',
      '  success: telegram',
      '  failure: telegram',
    ].join('\n'),
    'compose.yml': [
      'services:',
      '  ' +
        (groups.find(
          (g) => g.owner?.labels['com.docker.compose.project'] === p.stack,
        )?.owner.id || p.stack) +
        ':',
      '    image: ' + image + (b?.digest ? '@' + b.digest : ':<build>'),
      ...groups.flatMap((g) =>
        g.members
          .filter((c) => c.labels['com.docker.compose.project'] === p.stack)
          .map(
            (c) =>
              '  ' +
              c.id +
              ':\n    image: ' +
              c.image +
              '\n    network_mode: ' +
              c.network_mode,
          ),
      ),
    ].join('\n'),
    'proxy.yml':
      p.id === 'studio'
        ? 'hosts:\n  - domain: studio.avel.space\n    provider: npm-core\n    ssl: automatic\n    routes:\n      - { path: /, service: studio, port: 3000, websocket: true }\n      - { path: /mcp, service: studio, port: 3003 }\n  - domain: prstudio.avel.space\n    provider: npm-core\n    ssl: automatic\n    routes:\n      - { path: /, service: studio, port: 3001 }'
        : 'hosts:\n  - domain: ' +
          domain +
          '\n    provider: npm-core\n    ssl: automatic',
    'monitoring.yml':
      'checks:\n  - url: ' +
      p.health +
      '\n    timeout: 60s\n    retries: 5\n    notify: telegram',
  }
}
