import { refName } from './projects.js'

export function projectInput(values) {
  const repo = new URL(values.repo)
  const parts = repo.pathname
    .replace(/\.git$/, '')
    .split('/')
    .slice(1)
  if (
    repo.protocol !== 'https:' ||
    repo.username ||
    repo.password ||
    repo.search ||
    repo.hash ||
    parts.length !== 2 ||
    parts.some((x) => !x)
  )
    throw Error(
      'Usa un URL HTTPS con proprietario e repository, senza credenziali.',
    )
  const names = values.variables.split(/[\s,]+/).filter(Boolean)
  if (
    names.some((n) => !/^[A-Z_][A-Z0-9_]{0,127}$/.test(n)) ||
    new Set(names).size !== names.length
  )
    throw Error(
      'Indica nomi di variabile distinti in maiuscolo, ad esempio API_KEY.',
    )
  const id = Number(values.repo_id)
  if (!Number.isSafeInteger(id) || id < 1)
    throw Error('Inserisci l’ID numerico del repository Gitea.')
  const input = {
    name: values.name,
    origin: repo.origin,
    repo: parts.join('/'),
    repo_id: id,
    branch: values.branch,
    workflow: values.workflow,
    host: values.host,
    stack: values.stack,
    service: values.service,
    image: values.image,
    private_registry: !!values.private_registry,
    secrets: Object.fromEntries(
      names.map((name) => [
        name,
        'secret://' + values.name + '/' + refName(name),
      ]),
    ),
  }
  if (values.environment) {
    if (!/^[a-z0-9][a-z0-9_-]{0,47}$/.test(values.environment))
      throw Error(
        'Ambiente non valido. Usa lettere minuscole, numeri, trattini o underscore.',
      )
    input.environment = values.environment
  }
  if (values.publish) {
    const ports = [values.port, values.publish].map(Number)
    if (ports.some((n) => !Number.isInteger(n) || n < 1 || n > 65535))
      throw Error('Indica porte comprese tra 1 e 65535.')
    input.port = ports[0]
    input.publish = ports[1]
  }
  if (!values.health && ((values.port && !values.publish) || values.rollback))
    throw Error(
      'Specifica l’URL di verifica per configurare il proxy o il ripristino.',
    )
  if (values.health) {
    const health = new URL(values.health)
    if (
      health.href !== 'https://' + health.hostname + health.pathname ||
      !/^\/[a-zA-Z0-9_./-]{0,255}$/.test(health.pathname) ||
      health.pathname.includes('//') ||
      health.pathname.includes('/.') ||
      values.health.includes('/.')
    )
      throw Error(
        'Usa un percorso HTTPS sul dominio del progetto, senza credenziali, query o frammenti.',
      )
    if (health.pathname !== '/api/health') input.health_path = health.pathname
    Object.assign(input, {
      domain: health.hostname,
      provider: 'npm',
      port: Number(values.port),
      healthcheck: true,
      monitor: true,
      rollback: !!values.rollback,
    })
    if (!input.port) throw Error('Indica la porta interna del servizio.')
  }
  return input
}

export function asProject(data) {
  const p = data.policy
  const refs = Object.keys(p.Secrets || {})
  const missing = refs.filter((k) => !data.pins[k]?.version)
  return {
    ...data,
    id: p.Name,
    name: p.Name,
    repo: data.origin + '/' + data.repo,
    stack: p.Stack,
    branch: p.Branch,
    host: { name: p.Host },
    refs,
    missing,
    builds: data.builds.map((b) => ({
      ...b,
      number: b.run_id,
      key: b.run_id + '-' + b.attempt,
    })),
  }
}

export function injectionPlan(p, b) {
  if (
    !b?.compose ||
    !b.current_policy ||
    b.status !== 'verified' ||
    p.missing.length ||
    !p.settings.allowed ||
    (p.policy.Domain && !p.settings.resources)
  )
    return null
  const { run_id, attempt, sha, digest } = b
  return {
    run_id,
    attempt,
    sha,
    digest,
    revision: p.settings.revision,
    pins: p.pins,
  }
}
