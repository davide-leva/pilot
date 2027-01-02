import test from 'node:test'
import assert from 'node:assert/strict'
import { repositoriesOf } from './repositories.ts'

test('Repository raggruppa le destinazioni anche senza accesso a Gitea', () => {
  const repo = 'https://git.example/team/app'
  const projects = [
    { repo, repo_id: 7 },
    { repo, repo_id: 7 },
  ]
  assert.deepEqual(repositoriesOf(projects, null)[0].projects, projects)
  const rows = repositoriesOf(projects, {
    origin: 'https://git.example',
    items: [
      { id: 8, full_name: 'team/app', default_branch: 'dev', private: true },
    ],
  })
  assert.equal(rows.length, 2)
  assert.deepEqual(rows.find((r) => r.repo_id === 8).projects, [])
  assert.equal(rows.find((r) => r.repo_id === 8).branch, 'dev')
  assert.deepEqual(rows.find((r) => r.repo_id === 7).projects, projects)
})

test('Provider diversi restano separati anche a parità di URL e ID', () => {
  const rows = repositoriesOf(
    [{ repo: 'https://git.example/group/app', repo_id: 7 }],
    {
      gitlab: true,
      origin: 'https://git.example',
      items: [{ id: 7, full_name: 'group/app' }],
    },
  )
  assert.equal(rows.length, 2)
  assert.equal(rows.find((r) => r.gitlab).projects.length, 0)
  assert.equal(rows.find((r) => !r.gitlab).projects.length, 1)
})
