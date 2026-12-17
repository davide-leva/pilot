// Runs inside the isolated Actions runner. No Docker API or external actions.
import { createHash } from 'node:crypto'
import { execFileSync } from 'node:child_process'
import { writeFileSync } from 'node:fs'
import { gzipSync } from 'node:zlib'
import assert from 'node:assert/strict'

const {
  GITHUB_SHA: sha,
  GITHUB_RUN_ID: run,
  ACTIONS_RUNTIME_TOKEN: token,
} = process.env
assert.match(sha, /^[a-f0-9]{40}$/)
assert.match(run, /^[1-9][0-9]*$/)
assert(token)
const git = 'http://gitea:3000'
const image = 'registry:5000/pilotlab/studio'
const registry = 'http://registry:5000/v2/pilotlab/studio'
const digest = (b) => 'sha256:' + createHash('sha256').update(b).digest('hex')
const json = (x) => Buffer.from(JSON.stringify(x))
async function request(url, method = 'GET', body, headers = {}) {
  const res = await fetch(url, {
    method,
    body,
    headers,
    redirect: 'error',
    signal: AbortSignal.timeout(30000),
  })
  if (!res.ok)
    throw Error(method + ' ' + new URL(url).pathname + ' HTTP ' + res.status)
  return res
}
for (const file of ['studio.go', 'studio_test.go']) {
  const source = await request(
    git + '/api/v1/repos/pilotlab/studio/raw/' + file + '?ref=' + sha,
  )
  writeFileSync(file, await source.text())
}
execFileSync('go', ['test', 'studio.go', 'studio_test.go'], {
  stdio: 'inherit',
})
execFileSync('go', ['build', '-trimpath', '-o', 'studio', 'studio.go'])
const tar = execFileSync(
  'tar',
  ['--owner=0', '--group=0', '--mtime=@0', '-cf', '-', 'studio'],
  { maxBuffer: 32 << 20 },
)
async function blob(body, kind) {
  const res = await request(registry + '/blobs/uploads/', 'POST')
  const url = new URL(res.headers.get('location'), registry)
  assert.equal(url.origin, 'http://registry:5000')
  url.searchParams.set('digest', digest(body))
  await request(url, 'PUT', body, {
    'Content-Type': 'application/octet-stream',
  })
  return {
    mediaType: 'application/vnd.oci.image.' + kind,
    digest: digest(body),
    size: body.length,
  }
}
const config = await blob(
  json({
    architecture: process.arch === 'x64' ? 'amd64' : process.arch,
    os: 'linux',
    config: {
      Entrypoint: ['/studio'],
      User: '65532',
      Labels: { 'org.opencontainers.image.revision': sha },
    },
    rootfs: { type: 'layers', diff_ids: [digest(tar)] },
  }),
  'config.v1+json',
)
const layer = await blob(gzipSync(tar), 'layer.v1.tar+gzip')
const mediaType = 'application/vnd.oci.image.manifest.v1+json'
const manifest = json({ schemaVersion: 2, mediaType, config, layers: [layer] })
await request(registry + '/manifests/' + sha, 'PUT', manifest, {
  'Content-Type': mediaType,
})
const receipt = json({
  sha,
  run_id: Number(run),
  image,
  digest: digest(manifest),
})
const zip = execFileSync('go', ['run', '/zip.go'], { input: receipt })
const { scp } = JSON.parse(Buffer.from(token.split('.')[1], 'base64url'))
const [, workflowRunBackendId, workflowJobRunBackendId] = scp.split(':')
assert.equal(workflowRunBackendId, run)
const artifact = {
  name: 'pilot-release',
  workflowRunBackendId,
  workflowJobRunBackendId,
}
async function rpc(method, fields) {
  const url =
    git + '/twirp/github.actions.results.api.v1.ArtifactService/' + method
  const result = await (
    await request(url, 'POST', json({ ...artifact, ...fields }), {
      Authorization: 'Bearer ' + token,
      'Content-Type': 'application/json',
    })
  ).json()
  assert(result.ok)
  return result
}
const upload = await rpc('CreateArtifact', { version: 4 })
const location = new URL(upload.signedUploadUrl)
await request(
  git + location.pathname + location.search + '&comp=appendBlock',
  'PUT',
  zip,
)
await rpc('FinalizeArtifact', { size: String(zip.length), hash: digest(zip) })
console.log('Immagine pubblicata', image + '@' + digest(manifest))
