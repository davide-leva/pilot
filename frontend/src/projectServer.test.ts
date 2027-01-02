import test from 'node:test'
import assert from 'node:assert/strict'
import { asProject, projectInput, injectionPlan } from './projectServer.ts'

test('Project setup accepts only names and generates project-scoped references', () => {
  const values = {
    name: 'studio',
    repo: 'https://git.example.test/team/studio.git',
    repo_id: '12',
    variables: 'DB_URL, API_KEY',
  }
  assert.deepEqual(projectInput(values).secrets, {
    DB_URL: 'secret://studio/db-url',
    API_KEY: 'secret://studio/api-key',
  })
  for (const variables of ['API_KEY=value', 'DB_URL DB_URL', 'a b'])
    assert.throws(() => projectInput({ ...values, variables }))
  assert.throws(() =>
    projectInput({
      ...values,
      repo: 'https://token@git.example.test/team/studio',
    }),
  )
})

test('Injection pins a verified release and changes after secret rotation', () => {
  const build = {
    run_id: 3,
    attempt: 1,
    sha: 'a',
    digest: 'b',
    status: 'verified',
    current_policy: true,
    compose: 'services: {}',
  }
  const pin = { id: 'key', ref: 'secret://studio/db', version: 1 }
  const data = {
    policy: { Name: 'studio', Secrets: { DB: pin.ref } },
    settings: { allowed: true, revision: 1 },
    pins: { DB: pin },
    builds: [build],
  }
  const p = asProject(data)
  const first = injectionPlan(p, build)
  assert.deepEqual(first, {
    run_id: 3,
    attempt: 1,
    sha: 'a',
    digest: 'b',
    revision: 1,
    pins: data.pins,
  })
  assert.notDeepEqual(
    first,
    injectionPlan(
      asProject({ ...data, pins: { DB: { ...pin, version: 2 } } }),
      build,
    ),
  )
  assert.equal(injectionPlan(asProject({ ...data, pins: {} }), build), null)
  assert.equal(
    injectionPlan({ ...p, settings: { allowed: false } }, build),
    null,
  )
  for (const change of [
    { status: 'failed' },
    { current_policy: false },
    { compose: null },
  ])
    assert.equal(injectionPlan(p, { ...build, ...change }), null)
})

test('A published port requires a valid internal port', () => {
  const values = {
    name: 'studio',
    repo: 'https://git.example.test/org/studio',
    repo_id: '2',
    variables: '',
    port: '9000',
    publish: '19000',
  }
  assert.equal(projectInput(values).publish, 19000)
  for (const port of ['', 0, 65536, 'abc'])
    assert.throws(() => projectInput({ ...values, port }))
})

test('Deployment environments are explicit and cannot traverse the repository', () => {
  const values = {
    name: 'studio-prod',
    repo: 'https://git.example.test/team/studio',
    repo_id: '12',
    variables: 'DB_TOKEN',
    environment: 'production',
  }
  const target = projectInput(values)
  assert.equal(target.environment, 'production')
  assert.equal(target.secrets.DB_TOKEN, 'secret://studio-prod/db-token')
  assert.throws(() => projectInput({ ...values, environment: '../other' }))
})

test('Deployment health path stays on the approved HTTPS origin', () => {
  const values = {
    name: 'web',
    repo: 'https://git.example.test/team/web',
    repo_id: '12',
    variables: '',
    port: '8080',
    publish: '18080',
    health: 'https://app.example.org/ready',
  }
  assert.equal(projectInput(values).health_path, '/ready')
  for (const health of [
    'http://app.example.org/ready',
    'https://app.example.org/../admin',
    'https://app.example.org/ready?token=x',
    'https://user@app.example.org/ready',
  ])
    assert.throws(() => projectInput({ ...values, health }))
})

test('Plain variables must be complete and stay out of the release plan', () => {
  const build = {
    compose: 'services: {}',
    status: 'verified',
    current_policy: true,
  }
  const data = {
    policy: {
      Name: 'studio',
      variables: { TZ: {}, LOG_LEVEL: { label: 'Livello di log' } },
    },
    settings: { allowed: true, revision: 2 },
    pins: {},
    builds: [build],
    variable_values: { TZ: 'Europe/Rome', LOG_LEVEL: '' },
  }
  assert.equal(injectionPlan(asProject(data), build), null)
  data.variable_values.LOG_LEVEL = 'info'
  const plan = injectionPlan(asProject(data), build)
  assert.equal(plan.revision, 2)
  assert.doesNotMatch(JSON.stringify(plan), /Europe|info/)
})
