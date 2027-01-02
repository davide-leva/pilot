import { tr } from './i18n.ts'
import React, { useEffect, useState } from 'react'
import { Alert, Button } from '@avel/ui'
import { organizationList, previewPipeline, publishPipeline } from './api'

function Field({
  label,
  choices,
  ...props
}: {
  label: string
  choices?: [string, string][]
  name?: string
  value?: string
  defaultValue?: string
  list?: string
  required?: boolean
  placeholder?: string
  type?: string
  autoComplete?: string
  inputMode?: React.HTMLAttributes<HTMLInputElement>['inputMode']
  onChange?: React.ChangeEventHandler<HTMLInputElement | HTMLSelectElement>
}) {
  return (
    <label>
      {label}
      {choices ? (
        <select className="avel-input" {...props}>
          {choices.map(([value, name]) => (
            <option key={value} value={value}>
              {name}
            </option>
          ))}
        </select>
      ) : (
        <input className="avel-input" required autoComplete="off" {...props} />
      )}
    </label>
  )
}

export function Pipeline({ row, origin, close, connect }) {
  const repo = row.repo.slice(origin.length + 1)
  const gitlab = !!row.gitlab
  const owner = repo.split('/')[0],
    name = repo.split('/').at(-1)
  const [orgs, setOrgs] = useState([])
  const [warning, warn] = useState('')
  const [mode, change] = useState('existing')
  const [busy, wait] = useState(false)
  const [error, fail] = useState('')
  const [plan, preview] = useState(null)
  const [result, complete] = useState(null)
  useEffect(() => {
    if (gitlab) return
    organizationList()
      .then(setOrgs)
      .catch((e) => warn(e.message))
  }, [])
  async function prepare(e) {
    e.preventDefault()
    const fields = Object.fromEntries(new FormData(e.currentTarget))
    const input = {
      ...fields,
      GitLab: gitlab,
      Origin: origin,
      Repo: repo,
      RepoID: row.repo_id,
      Latest: !!fields.Latest,
      CreateOrg: mode === 'new',
    }
    wait(true)
    fail('')
    try {
      preview({ ...(await previewPipeline(input)), input })
    } catch (e) {
      fail(e.message)
    } finally {
      wait(false)
    }
  }
  async function apply(e) {
    e.preventDefault()
    const form = e.currentTarget
    const credentials = Object.fromEntries(new FormData(form))
    form.reset()
    wait(true)
    fail('')
    try {
      complete(await publishPipeline({ ...plan.input, ...credentials }))
    } catch (e) {
      fail(e.message)
    } finally {
      wait(false)
    }
  }
  if (result)
    return (
      <div className="mg-form">
        <h2>{tr('Pipeline proposal')}</h2>
        <a
          className="host-link"
          href={result.pull}
          rel="noreferrer"
          target="_blank"
        >
          {gitlab
            ? tr('Open merge request on GitLab')
            : tr('Open the pull request on Gitea  ⁇')}
        </a>
        <p>
          {tr('The runner will publish')} <code>{plan.image}</code>{' '}
          {tr('after merging into')} <strong>{plan.input.Branch}</strong>.
        </p>
        {!gitlab && (
          <p>
            {tr('Token by')} {plan.input.User} · <code>{result.token}</code>
            <br />
            Secret Actions · <code>{result.secret}</code>
          </p>
        )}
        <p>
          {tr(
            'For the deployment, check the .pilot posters, webhooks and read access to the log.',
          )}
        </p>
        <div className="mg-buttons">
          <Button variant="secondary" onClick={close}>
            {tr('Close')}
          </Button>
          <Button
            onClick={() =>
              connect({
                ...row,
                branch: plan.input.Branch,
                workflow: plan.input.Workflow,
                image: plan.image,
              })
            }
          >
            {tr('Configure project')}
          </Button>
        </div>
      </div>
    )
  return (
    <div className="mg-form">
      <h2>Pipeline · {repo}</h2>
      <form hidden={!!plan} onSubmit={prepare}>
        <fieldset disabled={busy} className="pipeline-fields">
          <h3>
            {tr('Publication on')} {new URL(origin).host}
          </h3>
          {warning && <Alert tone="warning">{warning}</Alert>}
          <div className="mg-fields">
            {!gitlab && (
              <>
                {' '}
                <Field
                  label={tr('Organization')}
                  value={mode}
                  onChange={(e) => change(e.target.value)}
                  choices={[
                    ['existing', tr('Choose existing')],
                    ['new', tr('Create new')],
                  ]}
                />
                <Field
                  key={mode}
                  name="Org"
                  label={
                    mode === 'new'
                      ? tr('New organization name')
                      : tr('Search or write the name')
                  }
                  list={mode === 'existing' ? 'pipeline-orgs' : undefined}
                  placeholder={owner}
                />
                <datalist id="pipeline-orgs">
                  {orgs.map((org) => (
                    <option key={org} value={org} />
                  ))}
                </datalist>
                {mode === 'new' && (
                  <Field
                    label={tr('Visibility of the organization')}
                    name="Visibility"
                    choices={[
                      ['private', tr('Private')],
                      ['public', tr('Public')],
                    ]}
                  />
                )}
              </>
            )}
            <Field
              name="Package"
              label={tr('Image name')}
              defaultValue={name
                .toLowerCase()
                .replace(/[^a-z0-9]+/g, '-')
                .replace(/^-|-$/g, '')}
            />
            {!gitlab && (
              <Field
                name="User"
                label={tr('Gitea account for publication')}
                placeholder="pilot-runner"
              />
            )}
          </div>
          {!gitlab && (
            <p>
              {tr(
                'Use a dedicated account with the right to write about the organization’s packages. If you create it now, you will be the owner.',
              )}
            </p>
          )}
          <h3>{tr('Build on push')}</h3>
          <div className="mg-fields">
            <Field
              name="Branch"
              label={tr('Branch')}
              defaultValue={row.branch || 'main'}
            />
            <Field
              name="Workflow"
              label={
                gitlab
                  ? tr('GitLab job name')
                  : tr('Name workflow without .yml')
              }
              defaultValue="build"
            />
            <Field
              name="Dockerfile"
              label={tr('Dockerfile from the root')}
              defaultValue="Dockerfile"
            />
            <Field name="Context" label={tr('Build Folder')} defaultValue="." />
            <Field
              name="Runner"
              label={tr('Label runner')}
              required={!gitlab}
              defaultValue={gitlab ? '' : 'ubuntu-latest'}
            />
            <Field
              name="Platform"
              label={tr('Architecture')}
              choices={[
                ['linux/amd64', 'Linux · AMD64'],
                ['linux/arm64', 'Linux · ARM64'],
              ]}
            />
            <Field
              name="Checks"
              label={tr('Test before build')}
              choices={[
                ['none', tr('Only build docker')],
                ['npm', 'Node.js · npm ci && npm test'],
                ['go', 'Go · go test ./...'],
                ['make', 'Make · make test'],
              ]}
            />
            <label>
              <input type="checkbox" name="Latest" />{' '}
              {tr('Also publishes in addition to the latest SHA tag')}
            </label>
          </div>
          <p>
            {gitlab
              ? tr(
                  'Use a runner with Docker Buildx, jq and the selected test tools. Leave the runner tag blank for untagged jobs.',
                )
              : tr(
                  'The runner requires Bash, Docker Buildx, jq, v4 Actions support and selected test tools.',
                )}
          </p>
          <div className="mg-buttons">
            <Button type="button" variant="secondary" onClick={close}>
              {tr('Cancel')}
            </Button>
            <Button type="submit">{tr('Preview workflow')}</Button>
          </div>
        </fieldset>
      </form>
      {plan && (
        <form onSubmit={apply}>
          <p>
            <strong>{plan.image}</strong> · {plan.input.Platform}
          </p>
          {gitlab ? (
            <p>
              {tr(
                'Pilot proposes a merge request for .gitlab-ci.yml using the project registry and temporary job credentials. Existing files are preserved.',
              )}{' '}
              · {plan.input.Branch}
            </p>
          ) : (
            <p>
              {plan.input.CreateOrg
                ? tr('Create an organisation') +
                  ' ' +
                  (plan.input.Visibility === 'private'
                    ? tr('private')
                    : tr('public'))
                : tr('Use existing organization')}{' '}
              <strong>{plan.input.Org}</strong>
              {tr('. Create a branch and a pull request targeting')}{' '}
              {plan.input.Branch}.
            </p>
          )}
          <details>
            <summary>
              {gitlab
                ? '.gitlab-ci.yml'
                : '.gitea/workflows/' + plan.input.Workflow + '.yml'}
            </summary>
            <pre className="pipeline-code">{plan.workflow}</pre>
            {!gitlab && (
              <p>{tr('PREVIEW will be replaced by a unique identifier.')}</p>
            )}
          </details>
          {!gitlab && (
            <>
              {' '}
              <h3>
                {tr('Authorize on')} {origin}
              </h3>
              <p>
                {tr('Gitea requires password')}{' '}
                <strong>{plan.input.User}</strong>{' '}
                {tr(
                  'Pilot only uses credentials for this operation. If this account does not administer the repository, enter a token of a repository administrator.',
                )}
              </p>
              <Alert tone="warning">
                {tr(
                  'The token write:package applies to all packages accessible to the account in writing. The secret will be available to the workflows of the repository.',
                )}
              </Alert>
              {!window.isSecureContext && (
                <Alert tone="danger">
                  {tr(
                    'Open Pilot via HTTPS or localhost to insert credentials.',
                  )}
                </Alert>
              )}
              <fieldset
                className="pipeline-fields"
                disabled={busy || !window.isSecureContext}
              >
                <div className="mg-fields">
                  <Field
                    name="Password"
                    label={tr('Publisher’s Gitea password')}
                    type="password"
                    autoComplete="new-password"
                  />
                  <Field
                    name="OTP"
                    label={tr('OTP code if active')}
                    required={false}
                    inputMode="numeric"
                  />
                  <Field
                    name="AdminToken"
                    label={tr('Token repository administrator (optional)')}
                    type="password"
                    required={false}
                    autoComplete="new-password"
                  />
                </div>
                <label>
                  <input type="checkbox" required />{' '}
                  {tr(
                    'I confirm the creation of resources and tokens in Actions secret.',
                  )}
                </label>
              </fieldset>
            </>
          )}
          <div className="mg-buttons">
            <Button
              type="button"
              variant="secondary"
              disabled={busy}
              onClick={() => {
                preview(null)
                fail('')
              }}
            >
              {tr('Edit')}
            </Button>
            <Button type="submit" disabled={busy || !window.isSecureContext}>
              {busy
                ? tr('Configuring…')
                : gitlab
                  ? tr('Create merge request')
                  : tr('Create token and pull request')}
            </Button>
          </div>
        </form>
      )}
      {error && <Alert tone="danger">{error}</Alert>}
    </div>
  )
}
