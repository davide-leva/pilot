import { activityMessage } from './activity.ts'
import { tr, locale } from './i18n.ts'
import React, { useEffect, useState } from 'react'
import { Alert, Badge, Button } from '@avel/ui'
import {
  ArrowRight,
  CheckCircle2,
  FileCode2,
  BookMarked,
  GitBranch,
  GitCommitHorizontal,
  KeyRound,
  RefreshCw,
  Server,
  ShieldCheck,
  TriangleAlert,
} from 'lucide-react'
import {
  projectList,
  repositoryList,
  createProject,
  unlinkProject,
  checkProjectBuild,
  registerProjectHook,
  editProject,
  verifyInjection,
  deployProject,
  secretList,
  inspectRepository,
} from './api'
import { ManifestTabs, ProjectNav, ProjectIndex, sections } from './Projects'
import { projectLink } from './projects'
import { asProject, injectionPlan } from './projectServer'
import { SecretEditor, ServerSecrets } from './ServerSecrets'
import { Pipeline } from './Pipeline'
import { Repositories } from './Repositories'
import { Picker } from './Picker'
import { Confirm } from './Overview'
import './management.css'
import './projects.css'

const short = (sha) => sha?.slice(0, 8) || '—'
const date = (value) =>
  new Date(value).toLocaleString(locale, {
    dateStyle: 'short',
    timeStyle: 'short',
  })
const status = (b) =>
  !b
    ? tr('Pending')
    : b.status === 'failed'
      ? tr('Build failed')
      : b.status === 'blocked'
        ? tr('Blocked verification')
        : !b.current_policy
          ? tr('Changed permits')
          : tr('Successful')
function badge(p) {
  const d = lastDeployment(p)
  if (d)
    return (
      <Badge tone={deploymentTone(d)}>
        {deployStates[d.state] || tr('Unknown outcome')}
      </Badge>
    )

  const label = !p.builds.length
    ? p.webhook_incomplete
      ? tr('Webhook to configure')
      : tr('Waiting for build')
    : p.missingVariables.length
      ? tr('Missing variables')
      : !p.builds[0].compose
        ? status(p.builds[0])
        : p.missing.length
          ? tr('Missing Secrets')
          : !injectionPlan(p, p.builds[0]) || p.blockers.length
            ? tr('Deploy not available')
            : tr('Ready to deploy')
  return (
    <Badge
      tone={
        label === tr('Ready to deploy')
          ? 'info'
          : p.builds.length || p.webhook_incomplete
            ? 'warning'
            : 'neutral'
      }
    >
      {label}
    </Badge>
  )
}

export function ServerDeployment({
  tab,
  ...route
}: {
  tab: string
  projectId: string
  section: string
}) {
  const secrets = tab === 'secrets'
  return (
    <main className="wrap">
      <div className="management">
        <div className="heading">
          <div>
            <h1>{tr('Deployment')}</h1>
            <p>
              {tr(
                'Your CI pipeline builds images. Pilot verifies releases, resources and secrets.',
              )}
            </p>
          </div>
        </div>
        <div className="p-tabs">
          {(
            [
              ['projects', tr('Projects'), GitBranch],
              ['repositories', 'Repository', BookMarked],
              ['secrets', 'Secrets', KeyRound],
            ] as const
          ).map(([key, title, Icon]) => (
            <button
              key={key}
              aria-pressed={key === (tab || 'projects')}
              onClick={() => (location.hash = '/deployment/' + key)}
            >
              <Icon />
              {title}
            </button>
          ))}
        </div>
        {secrets ? (
          <ServerSecrets embedded />
        ) : tab === 'repositories' ? (
          <ServerRepositories />
        ) : (
          <ServerProjects {...route} />
        )}
      </div>
    </main>
  )
}

function ServerRepositories() {
  const [index, setIndex] = useState(null)
  const [busy, wait] = useState(true)
  const [error, fail] = useState('')
  const [pipeline, setPipeline] = useState(null)
  const [selected, select] = useState(null)
  const [removing, setRemoving] = useState(null)
  const [result, setResult] = useState(null)
  async function reload() {
    wait(true)
    fail('')
    try {
      setIndex(await repositoryList())
    } catch (e) {
      fail(e.message)
    } finally {
      wait(false)
    }
  }
  useEffect(() => {
    reload()
  }, [])
  return (
    <div className="management config-panel">
      <section className="panel p-card">
        {error && <Alert tone="danger">{error}</Alert>}
        {index?.warning && <Alert tone="warning">{index.warning}</Alert>}
        {result && !selected && (
          <Alert tone={result.warning ? 'warning' : 'success'}>
            {tr('Project')} {result.id}{' '}
            {tr('disconnected and eliminated by Pilot.')} {result.warning}
          </Alert>
        )}
        {removing && (
          <Confirm
            title={
              tr('Disconnect and delete the project') + ' ' + removing.id + '?'
            }
            description={[removing.repo, removing.branch, removing.environment]
              .filter(Boolean)
              .join(' · ')}
            action={tr('Disconnect and delete')}
            close={() => setRemoving(null)}
            run={async () => {
              const deleted = await unlinkProject(removing)
              setResult(deleted)
              setIndex((current) => ({
                ...current,
                projects: current.projects.filter((p) => p.id !== removing.id),
              }))
              await reload()
            }}
          >
            <p>
              {tr(
                'Pilot will permanently delete configuration, permissions, associations to the secret and historical build and deploy of this project.',
              )}
            </p>
            <p>
              {tr(
                'The repository, secret values and already distributed stacks will remain intact.',
              )}
            </p>
          </Confirm>
        )}
        {pipeline ? (
          <Pipeline
            row={pipeline}
            origin={index.origin}
            close={() => setPipeline(null)}
            connect={(row) => {
              setPipeline(null)
              select(row)
            }}
          />
        ) : selected ? (
          <Add
            repository={selected}
            cancel={() => select(null)}
            created={(id) => {
              location.hash = projectLink({ id }, 'overview')
            }}
          />
        ) : (
          <Repositories
            projects={index?.projects || []}
            index={index}
            busy={busy}
            refresh={reload}
            pipeline={setPipeline}
            connect={select}
            disconnect={setRemoving}
          />
        )}
      </section>
    </div>
  )
}

function ServerProjects({ projectId, section }) {
  const [rows, set] = useState(null),
    [error, fail] = useState(''),
    [busy, wait] = useState(false),
    [adding, add] = useState(false)
  async function reload() {
    wait(true)
    fail('')
    try {
      set((await projectList()).map(asProject))
    } catch (e) {
      fail(e.message)
      set(null)
    } finally {
      wait(false)
    }
  }
  useEffect(() => {
    reload()
  }, [])
  useEffect(() => {
    if (busy || !rows?.some((row) => row.deployments?.some(inProgress))) return
    const id = setTimeout(reload, 4000)
    return () => clearTimeout(id)
  }, [rows, busy])
  const p = rows?.find((x) => x.id === projectId)
  return (
    <div className="management config-panel">
      <section className="panel p-card">
        <div className="project-refresh">
          <Button
            size="sm"
            variant="ghost"
            aria-label={tr('Update projects')}
            disabled={busy}
            onClick={reload}
          >
            <RefreshCw />
          </Button>
        </div>
        {error && <Alert tone="danger">{error}</Alert>}
        {busy && !rows && <p>{tr('Loading…')}</p>}
        {rows &&
          (p && !adding ? (
            <>
              <div className="actions">
                {rows
                  .filter((x) => x.repo_id === p.repo_id && x.repo === p.repo)
                  .map((x) => (
                    <a
                      key={x.id}
                      className="host-link"
                      aria-current={x.id === p.id ? 'page' : undefined}
                      href={projectLink(x, section)}
                    >
                      {x.policy.environment || x.id} · {x.policy.Host}
                    </a>
                  ))}
                {p.repo.startsWith('https://') && (
                  <Button
                    size="sm"
                    variant="secondary"
                    onClick={() => add(true)}
                  >
                    {tr('Import or update environment')}
                  </Button>
                )}
              </div>
              <Detail key={p.id} p={p} section={section} reload={reload} />
            </>
          ) : adding ? (
            <Add
              base={p}
              cancel={() => add(false)}
              created={async (id) => {
                add(false)
                await reload()
                location.hash = projectLink({ id }, 'overview')
              }}
            />
          ) : (
            <>
              {projectId && (
                <Alert tone="warning">{tr('Project not available.')}</Alert>
              )}
              <ProjectIndex
                projects={rows}
                add={() => {
                  location.hash = '/deployment/repositories'
                }}
                getPlan={(p) => p}
                badge={badge}
              />
              {!rows.length && (
                <p>{tr('Connect a Git repository to get started.')}</p>
              )}
            </>
          ))}
      </section>
    </div>
  )
}

function DeployMounts({ policy }) {
  const mounts = Object.entries<{
    volumes?: (
      | string
      | { source?: string; type: string; target: string; read_only?: boolean }
    )[]
  }>(policy.services || {}).flatMap(([service, spec]) =>
    (spec.volumes || []).map((mount) => ({
      service,
      label:
        typeof mount === 'string'
          ? mount
          : (mount.source || mount.type) +
            ' → ' +
            mount.target +
            (mount.read_only ? ' · ro' : ''),
    })),
  )
  if (!mounts.length) return null
  return (
    <details open>
      <summary>
        {tr('Volumes and mounts ·')} {mounts.length}
      </summary>
      {mounts.map(({ service, label }, i) => (
        <div key={i} style={{ overflowWrap: 'anywhere' }}>
          <strong>{service}</strong> · <code>{label}</code>
        </div>
      ))}
      <small>
        {tr(
          'The relative routes start from the stack folder. The bind mounts can expose any path of the host to the container.',
        )}
      </small>
    </details>
  )
}
type ProjectSource = {
  repo_id: number
  branch?: string
  repo?: string
  gitlab?: boolean
  policy?: { Branch?: string; gitlab?: boolean }
}
function Add({
  created,
  cancel,
  base,
  repository,
}: {
  created: (id: string) => void
  cancel: () => void
  base?: ProjectSource
  repository?: ProjectSource
}) {
  const source = repository || base
  const [automatic, setAutomatic] = useState(true)
  const repo_id = source.repo_id
  const identity = {
    repo_id,
    repo: source.repo,
    gitlab: !!(source.gitlab || source.policy?.gitlab),
  }
  const [branches, setBranches] = useState([])
  const [branch, setBranch] = useState('')
  const [preview, setPreview] = useState(null)
  const [environment, select] = useState('')
  const [error, fail] = useState('')
  const [busy, wait] = useState(true)
  const choice = preview?.choices.find((p) => p.environment === environment)
  useEffect(() => {
    let live = true
    inspectRepository(identity)
      .then(({ branches }) => {
        if (!live) return
        if (!branches?.length) throw Error(tr('No branch available.'))
        setBranches(branches)
        const preferred = source.branch || source.policy?.Branch
        setBranch(
          branches.find((b) => b.name === preferred)?.name || branches[0].name,
        )
      })
      .catch((e) => {
        if (live) {
          fail(e.message)
          wait(false)
        }
      })
    return () => {
      live = false
    }
  }, [repo_id])
  useEffect(() => {
    if (!branch) return
    let live = true
    wait(true)
    fail('')
    setPreview(null)
    inspectRepository({ ...identity, branch })
      .then((data) => {
        if (live) {
          setPreview(data)
          select(data.choices[0].environment)
        }
      })
      .catch((e) => {
        if (live) fail(e.message)
      })
      .finally(() => {
        if (live) wait(false)
      })
    return () => {
      live = false
    }
  }, [repo_id, branch])
  async function submit(e) {
    e.preventDefault()
    if (!choice || busy) return
    wait(true)
    fail('')
    try {
      const result = await createProject({
        ...identity,
        branch,
        environment,
        sha: preview.sha,
        automatic,
      })
      await created(result.id)
    } catch (e) {
      fail(e.message)
      wait(false)
    }
  }
  return (
    <form className="mg-form" onSubmit={submit}>
      <h2>{tr('Import project')}</h2>
      <p>
        {tr(
          'Pilot reads the repository configuration and registers a webhook using the Git provider token.',
        )}{' '}
        <a
          className="host-link"
          href="/api/schemas/pilot.json"
          target="_blank"
          rel="noreferrer"
        >
          {tr('Scheme for VS Code')}
        </a>
      </p>
      <div className="mg-fields">
        <label>
          {tr('Branch')}
          <select
            className="avel-input"
            value={branch}
            disabled={busy}
            onChange={(e) => {
              setPreview(null)
              setBranch(e.target.value)
            }}
          >
            {branches.map((b) => (
              <option key={b.name}>{b.name}</option>
            ))}
          </select>
        </label>
        <label>
          {tr('Deploy environment')}
          <select
            className="avel-input"
            value={environment}
            disabled={busy || !preview}
            onChange={(e) => select(e.target.value)}
          >
            {preview?.choices.map((p) => (
              <option key={p.environment}>{p.environment}</option>
            ))}
          </select>
        </label>
      </div>
      {busy && <p>{tr('Checking…')}</p>}
      {choice && (
        <div>
          <strong>{choice.Name}</strong>
          <p>
            {choice.Host} · Stack {choice.Stack} · Workflow {choice.Workflow}
          </p>
          <p>
            {tr('Services ·')} {Object.keys(choice.services).join(', ')}
          </p>
          {choice.variables && (
            <p>
              {tr('Deployment variables')} ·{' '}
              {Object.keys(choice.variables)
                .map((name) => choice.variables[name].label?.trim() || name)
                .join(', ')}
            </p>
          )}
          <DeployMounts policy={choice} />
          <small>
            .pilot/{environment}/ · {short(preview.sha)}
          </small>
          <label>
            <input
              type="checkbox"
              checked={automatic}
              disabled={busy}
              onChange={(e) => setAutomatic(e.target.checked)}
            />{' '}
            {tr('Authorize automatic deployment on')} {choice.Host}
            {choice.Domain &&
              ' ' +
                tr('and the management of proxy and certificates for') +
                ' ' +
                choice.Domain}
          </label>
          <small>
            {automatic
              ? tr(
                  'From the next verified build Pilot will also apply changes to services, ports and mount the stack.',
                )
              : tr(
                  'The deployment will remain disabled until the authorization.',
                )}
          </small>
        </div>
      )}
      {error && <Alert tone="danger">{error}</Alert>}
      <div className="mg-buttons">
        <Button type="button" variant="secondary" onClick={cancel}>
          {tr('Cancel')}
        </Button>
        <Button type="submit" disabled={!choice || busy}>
          {automatic ? tr('Import and authorise') : tr('Import project')}
        </Button>
      </div>
    </form>
  )
}

const deployStates = {
  queued: tr('Deploy in queue'),
  running: tr('Deploy in progress'),
  healthy: tr('Deploy successful'),
  rolled_back: tr('Previous version restored'),
  manual: tr('Deploy not confirmed'),
  blocked: tr('Deploy blocked'),
  superseded: tr('Superseded deployment'),
}
const inProgress = (d) => ['queued', 'running'].includes(d.state)
const lastDeployment = (p) =>
  p.deployments?.find(inProgress) || p.deployments?.[0]
const deploymentTone = (d) =>
  d.state === 'healthy' ? 'success' : inProgress(d) ? 'info' : 'warning'
const sameRelease = (d, b) =>
  !!d &&
  !!b &&
  d.run_id === b.run_id &&
  d.attempt === b.attempt &&
  d.sha === b.sha

function DeploymentResult({ p, deployment: d }) {
  if (!d) return null
  const Icon =
    d.state === 'healthy'
      ? CheckCircle2
      : inProgress(d)
        ? RefreshCw
        : TriangleAlert
  return (
    <section
      className="deployment-result"
      data-tone={deploymentTone(d)}
      role="status"
      aria-live="polite"
    >
      <Icon aria-hidden="true" size={24} />
      <div>
        <strong>{deployStates[d.state] || tr('Unknown outcome')}</strong>
        <div>
          {p.policy.environment && p.policy.environment + ' · '}
          {p.host.name} / {p.stack} {tr('· Execution #')}
          {d.run_id} · <code>{short(d.sha)}</code>
        </div>
        <div>
          {d.finished_at ? tr('End') : tr('Startup')} ·{' '}
          {date(d.finished_at || d.confirmed_at)} ·{' '}
          {d.automatic ? tr('Automatic') : tr('Manual')}
        </div>
        {d.message && <div>{activityMessage(d.message, 'deploy')}</div>}
        {d.restored && (
          <div>
            {tr('Restored the execution #')}
            {d.restored}
          </div>
        )}
      </div>
      <a className="host-link" href={projectLink(p, 'history')}>
        {tr('History [timeline]')} <ArrowRight size={16} />
      </a>
    </section>
  )
}

function Detail({ p, section, reload }) {
  const history = p.deployments || []
  const latest = lastDeployment(p)
  const healthy = history.find((d) => d.state === 'healthy')
  const active = history.some(inProgress)

  const tab = Object.hasOwn(sections, section) ? section : 'overview'
  const [selected, select] = useState(''),
    [error, fail] = useState(''),
    [busy, wait] = useState(false),
    [verified, mark] = useState('')
  const b =
    p.builds.find((x) => x.key === selected) ||
    p.builds.find((x) => x.compose) ||
    p.builds[0]
  const [review, showReview] = useState(null)
  const [checkMessage, report] = useState('')
  async function checkBuild() {
    wait(true)
    fail('')
    report('')
    try {
      const result = await checkProjectBuild(p.id)
      if (result.release === 'verified') {
        select('')
        await reload()
        report(
          tr('Release audited for') +
            ' ' +
            short(result.sha) +
            tr('. No deployment started.'),
        )
      } else if (result.issue) fail(result.issue)
      else if (result.artifacts_http !== 200 || result.tasks_http !== 200)
        fail(
          tr(
            'Check the Git provider token and permissions to read builds and artifacts.',
          ),
        )
      else if (result.status === 'success')
        fail(
          tr('No valid release artifact for commit') +
            ' ' +
            short(result.sha) +
            '.',
        )
      else
        report(
          result.status
            ? tr('Status') + ' ·' + ' ' + result.status
            : tr('No build push found for') +
                ' ' +
                short(result.sha) +
                (' ' + tr('on the branch') + ' ') +
                p.branch +
                '.',
        )
    } catch (e) {
      fail(e.message)
    } finally {
      wait(false)
    }
  }
  const [draft, setDraft] = useState<Record<string, string> | null>(null)
  const [saved, setSaved] = useState(false)
  const values = draft ?? p.variable_values ?? {}
  const dirty = p.variableNames.some(
    (name) => (values[name] ?? '') !== (p.variable_values?.[name] ?? ''),
  )
  const complete = p.variableNames.every((name) => values[name]?.trim())
  const count = p.refs.length + p.variableNames.length
  const plan = dirty ? null : injectionPlan(p, b)
  async function prepare() {
    wait(true)
    fail('')
    try {
      showReview(await deployProject(p.id, { release: plan }))
    } catch (e) {
      fail(e.message)
    } finally {
      wait(false)
    }
  }
  const policy = p.policy
  const signature = JSON.stringify(plan)
  async function save(fields) {
    wait(true)
    fail('')
    mark('')
    try {
      await editProject(p.id, { revision: p.settings.revision, ...fields })
      await reload()
      if (fields.variables) {
        setDraft(null)
        setSaved(true)
      }
    } catch (e) {
      fail(e.message)
    } finally {
      wait(false)
    }
  }
  async function verify() {
    wait(true)
    fail('')
    mark('')
    try {
      const result = await verifyInjection(p.id, plan)
      if (result?.verified) mark(signature)
    } catch (e) {
      fail(e.message)
    } finally {
      wait(false)
    }
  }
  const injection = (
    <>
      {!!count && (
        <>
          <Button variant="secondary" disabled={!plan || busy} onClick={verify}>
            <KeyRound />
            {tr('Injection Verification')}
          </Button>
          {verified === signature && plan ? (
            <Alert tone="success">
              {tr('Pilot has verified')}{' '}
              {count === 1 ? tr('a variable') : count + (' ' + tr('variables'))}{' '}
              {tr('for the release #')}
              {b.number}
              {tr('. No containers were changed.')}
            </Alert>
          ) : (
            <p>
              {tr(
                'The verification prepares the variables in memory. They will be applied to the container during the deployment.',
              )}
            </p>
          )}
          {!plan && (
            <p>
              {!b?.compose ? (
                tr('Select a verified release.')
              ) : p.missingVariables.length || dirty ? (
                <a className="host-link" href={projectLink(p, 'overview')}>
                  {tr('Save deployment variables first.')}
                </a>
              ) : p.missing.length ? (
                tab === 'secrets' ? (
                  tr('Create or connect missing secret.')
                ) : (
                  <a className="host-link" href={projectLink(p, 'secrets')}>
                    {tr('Complete references')} <ArrowRight />
                  </a>
                )
              ) : (
                <a className="host-link" href={projectLink(p, 'settings')}>
                  {tr('Check destination permissions')}
                </a>
              )}
            </p>
          )}
        </>
      )}
    </>
  )
  return (
    <div className="project-detail">
      <ProjectNav
        p={p}
        badge={badge(p)}
        host={policy.Host}
        tab={tab}
        missing={p.missing.length}
      />
      {error && <Alert tone="danger">{error}</Alert>}
      {tab === 'overview' && (
        <>
          <DeploymentResult p={p} deployment={latest} />
          {policy.imported && (
            <div className="mg-buttons">
              <Button variant="secondary" disabled={busy} onClick={checkBuild}>
                <RefreshCw />
                {policy.gitlab
                  ? tr('Check build on GitLab')
                  : tr('Check build on Gitea')}
              </Button>
              <small>
                {tr('Check the latest commit')} {p.branch}{' '}
                {tr('without starting the deployment.')}
              </small>
            </div>
          )}
          {checkMessage && <p role="status">{checkMessage}</p>}
          <div className="release-grid">
            <div>
              <small>
                <GitCommitHorizontal />
                {policy.gitlab ? 'GitLab CI/CD' : tr('Gitea Actions')}
              </small>
              <strong>
                {p.builds[0]
                  ? tr('Run #') + p.builds[0].number
                  : tr('No registered builds')}
              </strong>
              <span>
                {p.builds.length
                  ? short(p.builds[0]?.sha) + ' · ' + status(p.builds[0])
                  : p.webhook_incomplete
                    ? tr('Webhook to configure')
                    : tr('Waiting for an event')}
              </span>
            </div>
            <div>
              <small>
                <Server />
                {tr('Last successful deployment')}
              </small>
              <strong>
                {healthy ? tr('Run #') + healthy.run_id : tr('None')}
              </strong>
              <span>
                {healthy
                  ? short(healthy.sha) + ' · ' + date(healthy.finished_at)
                  : tr('No successful deployment so far')}
              </span>
            </div>
            <a href={projectLink(p, 'secrets')}>
              <small>
                <KeyRound />
                Secrets
              </small>
              <strong>
                {p.refs.length - p.missing.length} {tr('of')} {p.refs.length}
              </strong>
              <span>
                {p.missing.length
                  ? tr('Complete references')
                  : tr('See associations')}{' '}
                <ArrowRight />
              </span>
            </a>
          </div>
          <div className="project-columns">
            <section>
              {!!p.variableNames.length && (
                <form
                  className="deployment-variables"
                  onSubmit={(event) => {
                    event.preventDefault()
                    if (!busy && complete && dirty) save({ variables: values })
                  }}
                >
                  <h3>{tr('Deployment variables')}</h3>
                  <small>
                    {tr(
                      'These values are visible and reused for future deployments of this environment. Store credentials in Secrets.',
                    )}
                  </small>
                  {p.variableNames.map((name) => {
                    const label = policy.variables[name].label?.trim() || name
                    return (
                      <label key={name}>
                        <span>
                          {label}
                          {label !== name && <code>{name}</code>}
                        </span>
                        <input
                          className="avel-input"
                          aria-label={label}
                          required
                          autoComplete="off"
                          spellCheck={false}
                          disabled={busy}
                          value={values[name] ?? ''}
                          onChange={(event) => {
                            setDraft({ ...values, [name]: event.target.value })
                            setSaved(false)
                          }}
                        />
                      </label>
                    )
                  })}
                  <div className="mg-buttons">
                    <Button
                      type="submit"
                      disabled={busy || !complete || !dirty}
                    >
                      {tr('Save variables')}
                    </Button>
                    {dirty && (
                      <Button
                        type="button"
                        variant="secondary"
                        disabled={busy}
                        onClick={() => setDraft(null)}
                      >
                        {tr('Cancel')}
                      </Button>
                    )}
                    {saved && (
                      <small role="status">{tr('Variables saved.')}</small>
                    )}
                  </div>
                </form>
              )}
              <h3>{tr('Deployment plan')}</h3>
              {latest?.state === 'healthy' && sameRelease(latest, b) && (
                <p>
                  {tr('You have already distributed this version on')}{' '}
                  {p.host.name}.
                </p>
              )}
              {latest?.state === 'healthy' &&
                b?.compose &&
                !sameRelease(latest, b) && (
                  <p>
                    {tr(
                      'The selected version is different from that of the last successful deployment.',
                    )}
                  </p>
                )}
              {b && (
                <label>
                  {tr('Release to examine')}
                  <Picker
                    aria-label={tr('Release to examine')}
                    value={b.key}
                    onValueChange={select}
                    options={p.builds.map((x) => [
                      x.key,
                      '#' + x.number + ' · ' + short(x.sha) + ' · ' + status(x),
                    ])}
                  />
                </label>
              )}
              <div className="deploy-plan">
                {[
                  [
                    tr('Workflow and commit'),
                    policy.Workflow + ' · ' + short(b?.sha),
                    !!b?.compose,
                  ],
                  [
                    tr('Images'),
                    policy.imported
                      ? Object.keys(b?.digests || {}).length +
                        (' ' + tr('of') + ' ') +
                        Object.keys(policy.services).length +
                        (' ' + tr('verified'))
                      : b?.digest
                        ? b.digest.slice(0, 19) + '…'
                        : tr('Digest absent'),
                    !!b?.compose,
                  ],
                  [
                    tr('Destination'),
                    policy.Host + ' / ' + p.stack,
                    p.inventory_known && p.settings.allowed,
                  ],
                  [
                    'Secrets',
                    p.missing.length
                      ? p.missing.join(', ')
                      : p.refs.length + (' ' + tr('required')),
                    !p.missing.length,
                  ],
                ].map(([name, value, ok]) => (
                  <div key={name} className="plan-row">
                    {ok ? <CheckCircle2 /> : <TriangleAlert />}
                    <b>{name}</b>
                    <span>{value}</span>
                  </div>
                ))}
                {p.refs
                  .filter((name) => p.versions[name])
                  .map((name) => (
                    <p key={name}>
                      {name} ·{' '}
                      {p.versions[name]
                        ? 'v' + p.versions[name]
                        : tr('Missing')}
                    </p>
                  ))}
                {b?.issue && <Alert tone="danger">{b.issue}</Alert>}
                {b && !b.current_policy && (
                  <p>{tr('Permissions have changed, needs a new build.')}</p>
                )}
                <DeployMounts policy={policy} />
                <details>
                  <summary>
                    {tr('Inputs ·')} {policy.Domain ? 1 : 0}
                  </summary>
                  {policy.Domain && (
                    <p>
                      {policy.Domain} → {policy.Service}:{policy.Port}
                    </p>
                  )}
                </details>
                <details>
                  <summary>{tr('Release Details')}</summary>
                  <p>
                    {tr('Commit ·')} {b?.sha || '—'}
                  </p>
                  <p>
                    {tr('Image ·')} {b?.digest || '—'}
                  </p>
                  <p>
                    {tr('Current image ·')}{' '}
                    {p.observed_image ||
                      (p.inventory_known
                        ? tr('Service to create')
                        : tr('Inventory not available'))}
                  </p>
                </details>
                {p.blockers
                  .filter(
                    (reason) =>
                      !/^(Missing variable for|Missing secret for|Manca il secret per) /.test(
                        reason,
                      ),
                  )
                  .map((reason) => (
                    <p key={reason}>{activityMessage(reason, 'deploy')}</p>
                  ))}
                {!p.settings.allowed && (
                  <p>{tr('The deployment on the destination is disabled.')}</p>
                )}
                {injection}
                <Button
                  disabled={busy || active || !plan || !!p.blockers.length}
                  onClick={prepare}
                >
                  {latest?.state === 'healthy' && sameRelease(latest, b)
                    ? tr('Redistribute this version')
                    : tr('Check and distribute')}
                </Button>
                {review && (
                  <Confirm
                    title={tr('Confirm deployment')}
                    description={`${tr('Pilot will update the stack')} ${p.stack} ${tr('on')} ${p.host.name}${tr('. The plan is valid for five minutes.')}`}
                    action={tr('Deploy')}
                    close={() => showReview(null)}
                    run={async () => {
                      await deployProject(p.id, { id: review.id })
                      await reload()
                    }}
                  >
                    <div
                      style={{
                        maxHeight: '55vh',
                        overflowY: 'auto',
                        overflowWrap: 'anywhere',
                      }}
                    >
                      <p>
                        {tr('Run #')}
                        {review.plan.run_id} · {review.plan.sha}
                      </p>
                      <p>
                        {tr('Current image ·')}{' '}
                        {review.plan.before || tr('First installation')}
                      </p>
                      <p>
                        {tr('New image ·')} {review.plan.target}
                      </p>
                      {review.plan.irreversible && (
                        <Alert tone="warning">
                          {tr(
                            'This release declares an irreversible migration. In case of error you will have to manually intervene.',
                          )}
                        </Alert>
                      )}
                      {Object.entries<{ version: number }>(
                        review.plan.pins || {},
                      ).map(([k, v]) => (
                        <p key={k}>
                          {k} {tr('· version')} {v.version}
                        </p>
                      ))}
                      {policy.Domain && (
                        <p>
                          {tr('DNS, certificate and proxy for')} {policy.Domain}
                          {policy.Monitor && ' ' + tr('with monitoring')}
                        </p>
                      )}
                      {review.plan.resources?.map(({ change }) => (
                        <div key={change.kind}>
                          <strong>
                            {
                              {
                                records: 'DNS',
                                certs: tr('Certificate'),
                                routes: 'Proxy',
                              }[change.kind]
                            }
                          </strong>{' '}
                          ·{' '}
                          {change.changes.length
                            ? change.changes
                                .map(
                                  (d) =>
                                    d.field +
                                    ' ' +
                                    d.actual +
                                    ' → ' +
                                    d.expected,
                                )
                                .join(', ')
                            : tr('already configured')}
                        </div>
                      ))}
                    </div>
                  </Confirm>
                )}
              </div>
            </section>
            <aside>
              <h3>Repository</h3>
              <p>{p.repo}</p>
              {p.sha && (
                <p>
                  {tr('Last push ·')} {short(p.sha)} · {date(p.received_at)}
                </p>
              )}
              {p.issue && <Alert tone="warning">{p.issue}</Alert>}
              <a href={projectLink(p, 'files')} className="host-link">
                <FileCode2 />
                {tr('Open the port')} <ArrowRight />
              </a>
              {policy.imported ? (
                <Webhook p={p} reload={reload} />
              ) : (
                <>
                  <h3>
                    {p.policy.gitlab ? 'Webhook GitLab' : tr('Gitea webhook')}
                  </h3>
                  <code>
                    {location.origin}/api/projects/{p.id}/
                    {p.policy.gitlab ? 'gitlab' : 'gitea'}
                  </code>
                </>
              )}
              <a href={projectLink(p, 'settings')} className="host-link">
                <ShieldCheck />
                {tr('Permissions')}
              </a>
            </aside>
          </div>
        </>
      )}
      {tab === 'files' && (
        <>
          <h3>
            {p.policy.environment
              ? (p.policy.imported ? '.pilot/' : '.pilot/targets/') +
                p.policy.environment +
                '/'
              : '.pilot/'}{' '}
            · {short(b?.sha)}
          </h3>
          <p>
            {tr("Files rebuilt by Pilot's permissions.")}{' '}
            {b?.compose
              ? tr('The Compose of the release uses the verified digest.')
              : tr('Model for the repository. No verified releases selected.')}
          </p>
          <ManifestTabs
            files={{
              'pilot.yml': p.files['pilot.yml'],
              ...p.files,
              ...(b?.compose ? { 'release.yml': b.compose } : {}),
            }}
          />
        </>
      )}
      {tab === 'secrets' && (
        <ProjectSecrets p={p} reload={reload} save={save} busy={busy}>
          {injection}
        </ProjectSecrets>
      )}
      {tab === 'history' && (
        <>
          <h3>{tr('Deploy and Restoration')}</h3>
          {!history.length && <p>{tr('No recorded deployments.')}</p>}
          {history.map((d) => (
            <details key={d.id}>
              <summary>
                {tr('Run #')}
                {d.run_id} · {deployStates[d.state]} ·{' '}
                {d.automatic ? tr('Automatic') : tr('Manual')} ·{' '}
                {date(d.confirmed_at)}
              </summary>
              {d.events?.map((event, i) => (
                <p key={i}>
                  {date(event.at)} · {activityMessage(event.message, 'deploy')}
                </p>
              ))}
              <p>
                {activityMessage(d.message, 'deploy')}{' '}
                {d.restored && tr('Restored release #') + d.restored}
              </p>
              <p style={{ overflowWrap: 'anywhere' }}>
                Commit {d.sha} {tr('· attempt')} {d.attempt}
                <br />
                {d.digest}
              </p>
              {d.finished_at && (
                <p>
                  {tr('Concluded the')} {date(d.finished_at)}
                </p>
              )}
            </details>
          ))}
          <h3>{p.policy.gitlab ? 'GitLab CI/CD' : tr('Gitea build')}</h3>
          {p.builds.map((x) => (
            <div className="project-ref" key={x.key}>
              <strong>
                #{x.number} · {status(x)}
              </strong>
              <code>{short(x.sha)}</code>
              <span>{date(x.received_at)}</span>
              <a
                className="host-link"
                onClick={() => select(x.key)}
                href={projectLink(p)}
              >
                {tr('Review')} <ArrowRight />
              </a>
              {x.issue && <p>{x.issue}</p>}
            </div>
          ))}
        </>
      )}
      {tab === 'settings' && (
        <Settings p={p} save={save} busy={busy} key={p.settings.revision} />
      )}
    </div>
  )
}

function Webhook({ p, reload }) {
  const [busy, wait] = useState(false)
  const [error, fail] = useState('')
  const hook = p.webhook || {}
  async function sync() {
    wait(true)
    fail('')
    try {
      await registerProjectHook(p.id)
      await reload()
    } catch (e) {
      fail(e.message)
    } finally {
      wait(false)
    }
  }
  return (
    <div className="project-hook">
      <h3>{p.policy.gitlab ? 'Webhook GitLab' : tr('Gitea webhook')}</h3>
      <Badge tone={hook.registered ? 'success' : 'warning'}>
        {hook.registered ? tr('Registered') : tr('To register')}
      </Badge>
      {hook.url && (
        <p>
          <code>{hook.url}</code>
        </p>
      )}
      {hook.local && (
        <Alert tone="warning">
          {tr(
            'Pilot’s public URL points to this computer. Remote Git servers cannot reach it.',
          )}
        </Alert>
      )}
      {(error || hook.issue) && (
        <Alert tone="warning">{error || hook.issue}</Alert>
      )}
      <p>
        {hook.received_at
          ? tr('Last signed event ·') + ' ' + date(hook.received_at)
          : tr('No signed event received.')}
      </p>
      <Button variant="secondary" size="sm" disabled={busy} onClick={sync}>
        {busy
          ? tr('Registering…')
          : hook.registered
            ? tr('Sync webhook')
            : tr('Register webhook')}
      </Button>
    </div>
  )
}

function ProjectSecrets({ p, reload, save, busy, children }) {
  const [edit, show] = useState(null),
    [items, set] = useState(null),
    [error, fail] = useState('')
  useEffect(() => {
    let active = true
    set(null)
    secretList()
      .then((rows) => {
        if (active) set(rows)
      })
      .catch((e) => {
        if (active) fail(e.message)
      })
    return () => {
      active = false
    }
  }, [p])
  function action(ref) {
    const item = items?.find((i) => i.ref === ref)
    return (
      <Button
        disabled={busy || !items}
        size="sm"
        variant="secondary"
        onClick={() =>
          show({ action: item ? 'rotate' : 'create', item, fixedRef: ref })
        }
      >
        {item ? tr('Rotate') : tr('Create secret')}
      </Button>
    )
  }
  return (
    <>
      <h3>
        {tr('References in')}{' '}
        {p.policy.environment
          ? (p.policy.imported ? '.pilot/' : '.pilot/targets/') +
            p.policy.environment +
            '/'
          : '.pilot/'}
        pilot.yml
      </h3>
      {error && <Alert tone="danger">{error}</Alert>}
      {p.refs.map((name) => {
        const pin = p.pins[name],
          ref = p.policy.Secrets[name],
          linked = pin.ref !== ref
        const options = [
          ['', tr('Project secret')],
          ...Object.values<{ id: number; ref: string; version: number }>(
            p.choices,
          ).map((x) => [x.id, x.ref + ' · v' + x.version]),
        ]
        if (linked && !p.choices[pin.id])
          options.push([pin.id, tr('Association not available')])
        return (
          <div key={name} className="project-ref">
            <strong>{name}</strong>
            <code>{ref}</code>
            {options.length > 1 && (
              <Picker
                disabled={busy}
                className="secret-binding"
                aria-label={tr('Association') + ' ' + name}
                value={linked ? pin.id : ''}
                onValueChange={(secret_id) =>
                  save({ variable: name, secret_id })
                }
                options={options}
              />
            )}
            <Badge tone={pin.version ? 'success' : 'warning'}>
              {pin.version ? 'v' + pin.version : tr('Missing')}
            </Badge>
            {!linked ? (
              action(ref)
            ) : (
              <a href="#/deployment/secrets" className="host-link">
                {tr('Open Secrets')} <ArrowRight />
              </a>
            )}
          </div>
        )
      })}
      {!p.refs.length && <p>{tr('The poster does not require secret.')}</p>}
      {children}
      {p.policy.imported && (
        <p>
          {tr(
            'Pilot uses the Git provider token and manages webhook authentication.',
          )}
        </p>
      )}
      {!p.policy.imported && (
        <>
          <h3>{tr('Connector credentials')}</h3>
          <p>
            {tr(
              'The webhook key requires at least 32 bytes. The Git token needs read access to the repository and builds.',
            )}
          </p>
          {['hook', 'reader', 'registry'].map((kind) => {
            const ref = 'secret://git-' + p.id + '/' + kind
            return (
              <div className="project-ref" key={kind}>
                <code>{ref}</code>
                {action(ref)}
              </div>
            )
          })}
        </>
      )}
      {edit && (
        <SecretEditor
          {...edit}
          close={() => show(null)}
          saved={() => {
            show(null)
            reload()
          }}
        />
      )}
    </>
  )
}

function Settings({ p, save, busy }) {
  const [s, set] = useState(p.settings)

  const policy = p.policy
  return (
    <form
      noValidate
      onSubmit={async (e) => {
        e.preventDefault()
        await save(s)
      }}
    >
      <h3>{tr('Pilot permissions')}</h3>
      <p>
        {tr(
          'These choices are saved out of the repository. The poster cannot extend them.',
        )}
      </p>
      <div className="project-ref">
        <ShieldCheck />
        <strong>
          {policy.Host} / {policy.Stack}
        </strong>
        <span>
          {tr('Compose ·')}{' '}
          {policy.imported
            ? Object.keys(policy.services).join(', ')
            : policy.Service}{' '}
          · {policy.Domain || tr('No ingress')}
        </span>
      </div>
      <DeployMounts policy={policy} />
      {(
        [
          ['allowed', tr('Allow deployment to this destination'), false],
          [
            'resources',
            policy.Domain
              ? tr('Enable certificates and proxies for') + ' ' + policy.Domain
              : tr('No licensed proxy resource'),
            !policy.Domain,
          ],
          [
            'automatic',
            tr('Automatic Deploy After A Verified Build'),
            !s.allowed || (!!policy.Domain && !s.resources),
          ],
        ] as const
      ).map(([key, title, disabled]) => (
        <label key={key} className="mg-toggle">
          <input
            type="checkbox"
            checked={s[key]}
            disabled={busy || disabled}
            onChange={(e) => {
              set({
                ...s,
                [key]: e.target.checked,
                ...((key === 'allowed' || key === 'resources') &&
                !e.target.checked
                  ? { automatic: false }
                  : {}),
              })
            }}
          />
          {title}
        </label>
      ))}
      <p>
        {tr(
          'The automatic deployment applies to the next verified builds. If more releases arrive while the host is busy, Pilot distributes the most recent.',
        )}
      </p>

      <p>
        {tr('Restoration on error ·')}{' '}
        {policy.Rollback ? tr('active') : tr('disabled')}
      </p>
      <Button
        type="submit"
        disabled={busy || JSON.stringify(s) === JSON.stringify(p.settings)}
      >
        {tr('Save permissions')}
      </Button>
    </form>
  )
}
