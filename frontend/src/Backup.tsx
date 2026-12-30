import React, { useEffect, useRef, useState } from 'react'
import { Alert, Button } from '@avel/ui'
import {
  Archive,
  Download,
  FileCheck,
  RotateCcw,
  Trash2,
  Upload,
} from 'lucide-react'
import { locale, tr } from './i18n.ts'

const failure = tr(
  'Backup operation failed. Check the server and available space.',
)
const errors = {
  password: tr('Password not valid'),
  invalid: tr('Incorrect passphrase or damaged backup.'),
  untrusted: tr('Choose an original backup exported from this installation.'),
  schema: tr('This backup requires a different version of Pilot.'),
  busy: tr('Try again shortly'),
}

async function request(path = '', data?: object) {
  const file = data instanceof File
  const response = await fetch('/api/backups' + path, {
    method: data ? 'POST' : 'GET',
    redirect: 'error',
    headers: {
      Authorization: 'Bearer ' + sessionStorage.getItem('pilot.session'),
      'Content-Type': file ? 'application/octet-stream' : 'application/json',
    },
    body: file ? data : JSON.stringify(data),
  })
  if (response.status === 401) window.dispatchEvent(new Event('expired'))
  if (!response.ok) {
    const error = await response.json().catch(() => ({}))
    throw Error(errors[error.message] || failure)
  }
  if (path.endsWith('.pilot')) return response.blob()
  return response.json()
}

async function restored(job) {
  for (let n = 0; n < 1800; n++) {
    await new Promise((resolve) => setTimeout(resolve, 1000))
    const result = await fetch('/api/restore-status/' + job, {
      signal: AbortSignal.timeout(5000),
    })
      .then((r) => r.json())
      .catch(() => null)
    if (result?.status === 'done') return
    if (result?.status === 'failed') throw Error(failure)
  }
  throw Error(tr('Check the restore status before trying again.'))
}

const titles = {
  create: tr('Create backup'),
  verify: tr('Verify backup'),
  restore: tr('Restore backup'),
  delete: tr('Confirm deletion'),
}

export function Backup({ Field, logout, wait }) {
  const [items, setItems] = useState(null)
  const [mode, setMode] = useState('')
  const [name, select] = useState('')
  const [error, fail] = useState('')
  const [message, notify] = useState('')
  const [done, finish] = useState(false)
  const upload = useRef<HTMLInputElement>(null)
  const form = useRef<HTMLFormElement>(null)

  async function refresh() {
    setItems(await request())
  }
  useEffect(() => {
    refresh().catch(() => fail(failure))
  }, [])
  useEffect(() => {
    if (mode) form.current?.scrollIntoView({ block: 'nearest' })
  }, [mode, name])

  function show(action, file = '') {
    select(file)
    setMode(action)
    fail('')
    notify('')
  }

  async function run(fn) {
    wait(true)
    fail('')
    notify(tr('Loading…'))
    try {
      await fn()
    } catch (e) {
      notify('')
      fail(e.message || failure)
    } finally {
      wait(false)
    }
  }

  function download(file) {
    run(async () => {
      const url = URL.createObjectURL(await request('/' + file))
      const a = document.createElement('a')
      a.href = url
      a.download = file
      a.click()
      setTimeout(() => URL.revokeObjectURL(url), 60000)
      notify('')
    })
  }

  function submit(e) {
    e.preventDefault()
    const { password, passphrase, repeat, confirm } = Object.fromEntries(
      new FormData(e.target),
    )
    if (mode === 'create' && passphrase !== repeat) {
      fail(tr("Passwords don't match."))
      return
    }
    run(async () => {
      const result = await request('/' + mode, {
        name,
        password,
        passphrase,
        confirm: mode === 'delete' ? name : confirm,
      })
      if (mode === 'restore') {
        setMode('')
        notify(tr('Restoring data and restarting Pilot…'))
        await restored(result.job)
        finish(true)
        return
      }
      show('')
      if (mode === 'verify') {
        notify(
          tr('Backup verified · {date}', {
            date: new Date(result.created).toLocaleString(locale),
          }),
        )
      } else {
        await refresh()
        notify(mode === 'create' ? tr('Backup saved.') : tr('Backup deleted.'))
      }
    })
  }

  if (done)
    return (
      <section className="setup-note">
        <h2>
          {tr('Restore complete. Sign in with the restored credentials.')}
        </h2>
        <Button onClick={logout}>{tr('Sign in')}</Button>
      </section>
    )
  return (
    <>
      <p>
        {tr(
          'Save the database, vault key and agent CA in one encrypted file. Keep the passphrase separately.',
        )}
      </p>
      <div className="setup-actions">
        <Button onClick={() => show('create')}>
          <Archive />
          {titles.create}
        </Button>
        <Button variant="secondary" onClick={() => upload.current.click()}>
          <Upload />
          {tr('Import backup')}
        </Button>
        <input
          hidden
          ref={upload}
          type="file"
          accept=".pilot"
          onChange={(e) => {
            const file = e.target.files[0]
            e.target.value = ''
            if (file)
              run(async () => {
                const result = await request('/upload', file)
                await refresh()
                show('verify', result.name)
              })
          }}
        />
      </div>
      <small>
        {tr('Choose an original backup exported from this installation.')}
      </small>
      {mode && (
        <form
          ref={form}
          key={mode + name}
          className="setup-note"
          onSubmit={submit}
        >
          <h2>{titles[mode]}</h2>
          {name && <strong>{name}</strong>}
          {mode === 'restore' && (
            <Alert tone="danger">
              {tr(
                'Pilot stops briefly and saves the current data with the same passphrase before overwriting it. Sign in again with the restored credentials.',
              )}
            </Alert>
          )}
          {mode !== 'delete' && (
            <div className={mode === 'create' ? 'setup-pair' : undefined}>
              <Field
                name="passphrase"
                type="password"
                autoComplete="new-password"
                minLength={12}
                maxLength={256}
                label={tr('Backup passphrase (12+ characters)')}
              />
              {mode === 'create' && (
                <Field
                  name="repeat"
                  type="password"
                  autoComplete="new-password"
                  label={tr('Repeat passphrase')}
                />
              )}
            </div>
          )}
          {mode !== 'verify' && (
            <Field
              name="password"
              type="password"
              autoComplete="current-password"
              label={tr('Current password')}
            />
          )}
          {mode === 'restore' && (
            <Field
              name="confirm"
              pattern="RIPRISTINA"
              autoComplete="off"
              label={tr('Type RIPRISTINA to overwrite current data')}
            />
          )}
          <div className="setup-actions">
            <Button
              type="submit"
              variant={
                ['restore', 'delete'].includes(mode) ? 'danger' : 'primary'
              }
            >
              {titles[mode]}
            </Button>
            <Button type="button" variant="secondary" onClick={() => show('')}>
              {tr('Cancel')}
            </Button>
          </div>
        </form>
      )}
      {error && <Alert tone="danger">{error}</Alert>}
      {message && (
        <p role="status" className="setup-ok">
          {message}
        </p>
      )}
      <div className="setup-row">
        <h2>{tr('Saved backups')}</h2>
        <Button
          variant="secondary"
          onClick={() =>
            run(async () => {
              await refresh()
              notify('')
            })
          }
        >
          {tr('Refresh')}
        </Button>
      </div>
      {items?.length === 0 && <p>{tr('No backups yet.')}</p>}
      {items?.map((item) => (
        <section className="setup-row backup-item" key={item.name}>
          <div>
            <strong>
              {item.name.startsWith('auto-') ? tr('Automatic') : tr('Manual')} ·{' '}
              {new Date(item.time).toLocaleString(locale)}
            </strong>
            <small>
              {item.name} ·{' '}
              {(item.size / 1048576).toLocaleString(locale, {
                maximumFractionDigits: 2,
              })}{' '}
              MB
            </small>
          </div>
          <div className="setup-actions">
            <Button variant="secondary" onClick={() => download(item.name)}>
              <Download />
              {tr('Download')}
            </Button>
            <Button
              variant="secondary"
              onClick={() => show('verify', item.name)}
            >
              <FileCheck />
              {tr('Verify')}
            </Button>
            <Button
              variant="secondary"
              onClick={() => show('restore', item.name)}
            >
              <RotateCcw />
              {tr('Restore')}
            </Button>
            <Button
              variant="ghost"
              aria-label={tr('Delete')}
              title={tr('Delete')}
              onClick={() => show('delete', item.name)}
            >
              <Trash2 />
            </Button>
          </div>
        </section>
      ))}
    </>
  )
}
