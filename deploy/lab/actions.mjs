import assert from 'node:assert/strict'
const repo = 'http://gitea:3000/api/v1/repos/pilotlab/studio'
async function git(path, body) {
  const response = await fetch(repo + path, {
    method: body ? 'POST' : 'GET',
    redirect: 'error',
    headers: {
      Authorization:
        'Basic ' +
        Buffer.from('pilotlab:' + process.env.LAB_GITEA).toString('base64'),
      'Content-Type': 'application/json',
    },
    body: JSON.stringify(body),
    signal: AbortSignal.timeout(10000),
  })
  if (response.status === 404 && !body) return null
  assert(response.ok, path + ' HTTP ' + response.status)
  return response.json()
}
if (process.argv[2] === 'register') {
  const registration = await git('/actions/runners/registration-token')
  assert(registration.token)
  process.stdout.write(registration.token + '\n')
} else {
  const url = 'http://server:8090/api/projects/studio/gitea'
  const hooks = await git('/hooks')
  if (!hooks.some((h) => h.config.url === url))
    await git('/hooks', {
      type: 'gitea',
      active: true,
      events: ['workflow_run'],
      config: { url, content_type: 'json', secret: process.env.LAB_HOOK },
    })
  const workflow = '.gitea/workflows/build.yml'
  if (!(await git('/contents/' + workflow))) {
    const compose = await git('/contents/.pilot/compose.yml')
    const original = Buffer.from(compose.content, 'base64').toString()
    const files = {
      [workflow]: `name: build
on:
  push:
    branches: [main]
jobs:
  publish:
    runs-on: studio-lab
    steps:
      - name: Test, build e pubblicazione OCI
        run: node /publish.mjs
`,
      'studio.go': `package main
import "net/http"
func health(w http.ResponseWriter, r *http.Request){ w.Write([]byte("Studio OK")) }
func main(){ http.HandleFunc("/api/health",health); panic(http.ListenAndServe(":9000",nil)) }
`,
      'studio_test.go': `package main
import ("testing";"net/http/httptest")
func TestHealth(t *testing.T){ w:=httptest.NewRecorder();health(w,httptest.NewRequest("GET","/api/health",nil));if w.Body.String()!="Studio OK"{t.Fatal(w.Code)} }
`,
    }
    const changes = Object.entries(files).map(([path, data]) => ({
      path,
      operation: 'create',
      content: Buffer.from(data).toString('base64'),
    }))
    if (original.includes('image: gitea:3000/pilotlab/studio\n')) {
      changes.push({
        path: compose.path,
        operation: 'update',
        sha: compose.sha,
        content: Buffer.from(
          original.replace(
            'image: gitea:3000/pilotlab/studio\n',
            'image: registry:5000/pilotlab/studio\n',
          ),
        ).toString('base64'),
      })
    }
    await git('/contents', {
      branch: 'main',
      message: 'Verifica Studio e pubblica immagine e digest con Gitea Actions',
      files: changes,
    })
  }
}
