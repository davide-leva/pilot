import { execFileSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import {
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  renameSync,
  rmSync,
} from 'node:fs'
import { join } from 'node:path'

// npm ci must reproduce the committed lockfile without consulting Gitea.
if (process.env.npm_command === 'install') sync()

function npm(...args) {
  return execFileSync(process.execPath, [process.env.npm_execpath, ...args], {
    encoding: 'utf8',
    stdio: ['ignore', 'pipe', 'pipe'],
  })
}

function integrity(path) {
  return (
    'sha512-' + createHash('sha512').update(readFileSync(path)).digest('base64')
  )
}

function sync() {
  const spec = JSON.parse(readFileSync('package.json')).dependencies['@avel/ui']
  const current = /^file:vendor\/avel-ui-(\d+\.\d+\.\d+)\.tgz$/.exec(spec)?.[1]
  if (!current)
    throw Error('Expected file:vendor/avel-ui-X.Y.Z.tgz for @avel/ui')
  const local = spec.slice(5)
  const locked = existsSync('package-lock.json')
    ? JSON.parse(readFileSync('package-lock.json')).packages[
        'node_modules/@avel/ui'
      ]
    : undefined
  const valid =
    existsSync(local) &&
    (!locked ||
      (locked.resolved === spec && integrity(local) === locked.integrity))
  if (process.env.npm_config_offline === 'true') {
    if (!valid)
      throw Error('Missing or invalid local @avel/ui archive in offline mode')
    return
  }

  let releases
  try {
    const data = npm(
      'view',
      '@avel/ui@^' + current,
      'version',
      'dist.integrity',
      '--json',
      '--prefer-online',
      '--fetch-retries=0',
      '--fetch-timeout=5000',
    )
    releases = [JSON.parse(data)].flat()
  } catch {
    if (!valid)
      throw Error(
        'Cannot fetch @avel/ui and the local archive is missing or invalid',
      )
    console.warn('Registry unavailable. Using local @avel/ui ' + current)
    return
  }

  const latest = releases
    .filter((r) => /^\d+\.\d+\.\d+$/.test(r.version))
    .sort((a, b) =>
      b.version.localeCompare(a.version, 'en', { numeric: true }),
    )[0]
  if (!latest?.['dist.integrity'])
    throw Error('Missing @avel/ui integrity in registry')
  const version = latest.version
  const expected = latest['dist.integrity']
  if (locked?.version === version && locked.integrity !== expected) {
    throw Error('Registry integrity differs from the locked @avel/ui version')
  }
  const file = 'avel-ui-' + version + '.tgz'
  const target = join('vendor', file)
  if (!existsSync(target) || integrity(target) !== expected) {
    mkdirSync('vendor', { recursive: true })
    const tmp = mkdtempSync(join('vendor', '.avel-'))
    try {
      npm(
        'pack',
        '@avel/ui@' + version,
        '--ignore-scripts',
        '--pack-destination',
        tmp,
        '--fetch-retries=1',
        '--fetch-timeout=15000',
      )
      const archive = join(tmp, file)
      if (integrity(archive) !== expected)
        throw Error('Invalid @avel/ui archive')
      renameSync(archive, target)
    } finally {
      rmSync(tmp, { recursive: true, force: true })
    }
  }
  if (version !== current) {
    // Older npm versions run preinstall after installing dependencies.
    // Update both the installed tree and the lockfile without re-entering this hook.
    npm('install', './' + target, '--ignore-scripts', '--no-audit', '--no-fund')
    console.log('@avel/ui ' + current + ' → ' + version)
  }
}
