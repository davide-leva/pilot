import { tr, locale } from './i18n.js'
import React, { useEffect, useState } from 'react'
import {
  Alert,
  Button,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
} from '@avel/ui'
import {
  Folder,
  FolderOpen,
  FolderPlus,
  FileText,
  ChevronRight,
  HardDrive,
  Layers,
  X,
  FileArchive,
  Plus,
  Copy,
  MoveRight,
  RefreshCw,
  Search,
  ArrowUp,
} from 'lucide-react'
import { hostFiles, workspaceZIP, workspaceKey } from './api'
import { bytes } from './dockerData'
import './files.css'
const join = (folder, name) => (folder === '.' ? name : folder + '/' + name)
const parent = (p) => p.split('/').slice(0, -1).join('/') || '.'
const display = (p, root = '/') =>
  p === '.' ? root : root.replace(/\/$/, '') + '/' + p
const actions = {
  copy: tr('Copy'),
  move: tr('Move'),
  mkdir: tr('New folder'),
}
function Pane({
  host,
  nodes,
  choose,
  path,
  go,
  result,
  selected,
  toggle,
  disabled,
  create,
  add,
}) {
  const [query, filter] = useState('')
  const entries = (result?.entries || [])
    .filter((f) => f.name.toLowerCase().includes(query.toLowerCase()))
    .sort(
      (a, b) =>
        Number(!!b.directory) - Number(!!a.directory) ||
        a.name.localeCompare(b.name, locale, {
          numeric: true,
        }),
    )
  const title = tr('Explore resources')
  const parts = path === '.' ? [] : path.split('/')
  return (
    <section className="panel file-pane" aria-label={title}>
      <div className="file-top">
        <div className="file-label">
          <HardDrive />
          <h2>{title}</h2>
        </div>

        <select
          disabled={disabled}
          aria-label={tr('Host to explore')}
          value={host.id}
          onChange={(e) => choose(Number(e.target.value))}
        >
          {nodes.map((n) => (
            <option
              key={n.id}
              value={n.id}
              disabled={!n.online || !n.capabilities?.includes('files.v1')}
            >
              {n.name}
              {!n.online
                ? ' · Offline'
                : !n.capabilities?.includes('files.v1')
                  ? ' ' + tr('· Update agent')
                  : ''}
            </option>
          ))}
        </select>
      </div>
      <div className="file-path">
        <button
          aria-label={tr('Upper Folder')}
          disabled={disabled || path === '.'}
          onClick={() => go(parent(path))}
        >
          <ArrowUp />
        </button>
        <button disabled={disabled} onClick={() => go('.')}>
          {result?.root || '/'}
        </button>
        {parts.map((p, i) => (
          <React.Fragment key={i}>
            <ChevronRight />
            <button
              disabled={disabled}
              onClick={() => go(parts.slice(0, i + 1).join('/'))}
            >
              {p}
            </button>
          </React.Fragment>
        ))}
      </div>
      <div className="file-controls">
        <label>
          <Search />
          <input
            aria-label={tr('Filter') + ' ' + title}
            type="search"
            placeholder={tr('Filter by name…')}
            value={query}
            onChange={(e) => filter(e.target.value)}
          />
        </label>
        <Button
          variant="secondary"
          disabled={disabled || !result || !!result.error}
          onClick={create}
        >
          <FolderPlus />
          {tr('New folder')}
        </Button>
      </div>
      <div className="file-list">
        {!result ? (
          <p>{tr('Loading…')}</p>
        ) : result.error ? (
          <Alert tone="warning">{result.error}</Alert>
        ) : !entries.length ? (
          <div className="file-empty">
            <FolderOpen />
            {query ? tr('No results') : tr('Empty folder')}
          </div>
        ) : (
          entries.map((f) => {
            const checked = !!selected?.some((item) => item.name === f.name)
            const content = (
              <>
                {f.directory ? <Folder /> : <FileText />}
                <span>
                  <strong>{f.name}</strong>
                  <small>
                    {f.modified
                      ? new Date(f.modified).toLocaleString(locale, {
                          day: '2-digit',
                          month: 'short',
                          year: 'numeric',
                          hour: '2-digit',
                          minute: '2-digit',
                        })
                      : '—'}
                  </small>
                </span>
                {f.directory ? (
                  <ChevronRight />
                ) : (
                  <small>{bytes(f.size || 0)}</small>
                )}
              </>
            )
            if (f.directory)
              return (
                <button
                  key={f.name}
                  disabled={disabled}
                  className="file-entry folder"
                  onClick={() => go(join(path, f.name))}
                >
                  {content}
                </button>
              )
            return (
              <label
                key={f.name}
                className="file-entry selectable"
                data-selected={checked}
              >
                <input
                  type="checkbox"
                  disabled={disabled}
                  checked={checked}
                  aria-label={f.name}
                  onChange={() => toggle(f)}
                />
                {content}
              </label>
            )
          })
        )}
      </div>
      <div className="file-stage">
        <small>
          {selected.length} {tr('selected')}
        </small>
        <Button
          disabled={disabled || !selected.length || !result || !!result.error}
          onClick={add}
        >
          <Plus />
          {tr('Add to the work area')}
        </Button>
      </div>
      <div className="file-foot">
        <span>{result?.root && display(path, result.root)}</span>
        <span>
          {result && !result.error && entries.length + (' ' + tr('items'))}
        </span>
      </div>
    </section>
  )
}
function loadWorkspace() {
  try {
    const saved = JSON.parse(sessionStorage.getItem(workspaceKey) || '[]')
    return Array.isArray(saved) ? saved : []
  } catch {
    return []
  }
}
function idOf(f) {
  return f.host + ':' + f.path
}
async function download(files) {
  const refs = files.map(({ host, path, version }) => ({
    host,
    path,
    version,
  }))
  const filename = 'Pilot-Files.zip'
  const large = files.reduce((s, f) => s + f.size, 0) > 128 * 1024 * 1024
  const handle =
    large && window.showSaveFilePicker
      ? await window.showSaveFilePicker({
          suggestedName: filename,
        })
      : null
  const response = await workspaceZIP(refs)
  if (handle) {
    const writer = await handle.createWritable()
    await response.body.pipeTo(writer)
    return
  }
  const blob = await response.blob()
  const a = document.createElement('a')
  a.href = URL.createObjectURL(blob)
  a.download = filename
  document.body.append(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(a.href), 60000)
}
export function HostFiles({ host, nodes }) {
  const source = Number(host.id)
  const choices = nodes.filter((n) => n.kind === 'host')
  const supported = host.capabilities?.includes('files.v1')
  const [folder, go] = useState('.'),
    [revision, reload] = useState(0),
    [listing, set] = useState(null)
  const [selected, select] = useState([]),
    [files, save] = useState(loadWorkspace)
  const [review, ask] = useState(''),
    [name, type] = useState(''),
    [progress, wait] = useState(''),
    [notice, notify] = useState(null)
  const key = JSON.stringify([source, folder, revision, supported, host.online])
  const result = listing?.key === key ? listing.value : null
  const busy = !!progress
  const destination = host.name + ' · ' + display(folder, result?.root)
  const batch = files.filter((f) => !f.excluded)
  const total = batch.reduce((sum, f) => sum + f.size, 0)
  const same = batch.some((f) => f.host === source && parent(f.path) === folder)
  const duplicate = new Set(batch.map((f) => f.name)).size !== batch.length
  const exists = batch.some((f) =>
    result?.entries?.some((item) => item.name === f.name),
  )
  const conflict = same
    ? tr('Open another folder or choose another host for transfer.')
    : duplicate
      ? tr('Select a file at a time between those with the same name.')
      : exists
        ? tr(
            'A name is already present in the destination. Change folder or selection.',
          )
        : ''
  const disabled =
    busy || !batch.length || !result || !!result.error || !!conflict
  useEffect(() => {
    let active = true
    if (!supported) return
    hostFiles({
      action: 'list',
      host: source,
      path: folder,
    })
      .then((value) => {
        if (active)
          set({
            key,
            value,
          })
      })
      .catch((e) => {
        if (active)
          set({
            key,
            value: {
              error: e.message,
            },
          })
      })
    return () => {
      active = false
    }
  }, [key])
  function store(next) {
    sessionStorage.setItem(workspaceKey, JSON.stringify(next))
    save(next)
  }
  function add() {
    const map = new Map(files.map((f) => [idOf(f), f]))
    for (const f of selected) {
      const ref = {
        host: source,
        hostname: host.name,
        root: result.root,
        path: join(folder, f.name),
        name: f.name,
        size: f.size || 0,
        version: f.version,
      }
      map.set(idOf(ref), ref)
    }
    if (map.size > 500) {
      notify({
        error: true,
        message: tr('You can store up to 500 references.'),
      })
      return
    }
    try {
      store([...map.values()])
      select([])
      notify(null)
    } catch {
      notify({
        error: true,
        message: tr('Insufficient session space. Remove some reference.'),
      })
    }
  }
  function remove(f) {
    store(files.filter((item) => idOf(item) !== idOf(f)))
    notify(null)
  }
  function open(action) {
    type('')
    ask(action)
    notify(null)
  }
  function refresh() {
    select([])
    reload((v) => v + 1)
  }
  async function execute(action) {
    if (busy) return
    let completed = 0
    let remaining = files
    notify(null)
    wait(tr('Preparing…'))
    try {
      if (action === 'mkdir') {
        await hostFiles({
          action,
          host: source,
          path: join(folder, name.trim()),
        })
        notify({
          message: tr('Folder created.'),
        })
      } else if (action === 'zip') {
        wait(tr('ZIP preparation…'))
        await download(batch)
        notify({
          message: 'Download ZIP · ' + batch.length + ' file',
        })
      } else {
        for (const f of batch) {
          wait(
            completed +
              1 +
              (' ' + tr('of') + ' ') +
              batch.length +
              ' · ' +
              f.name,
          )
          await hostFiles({
            action,
            host: f.host,
            target: source,
            path: f.path,
            destination: folder,
            version: f.version,
            confirm: true,
          })
          completed++
          if (action === 'move') {
            remaining = remaining.filter((item) => idOf(item) !== idOf(f))
            sessionStorage.setItem(workspaceKey, JSON.stringify(remaining))
          }
        }
        notify({
          message:
            (action === 'copy' ? tr('Completed copy') : tr('Completed shift')) +
            ' · ' +
            completed +
            (' ' + tr('files in') + ' ') +
            destination,
        })
      }
    } catch (e) {
      if (e.name !== 'AbortError')
        notify({
          error: true,
          message:
            (action === 'mkdir' || action === 'zip'
              ? ''
              : completed +
                (' ' + tr('of') + ' ') +
                batch.length +
                (' ' + tr('completed.') + ' ')) +
            (e.name === 'TimeoutError' || e.name === 'TypeError'
              ? action === 'zip'
                ? tr('Download interrupted. Check the originals and try again.')
                : tr('Interrupted connection. Check both folders.')
              : e.message),
        })
    } finally {
      if (action === 'move') save(remaining)
      wait('')
      ask('')
      if (action !== 'zip') refresh()
    }
  }
  return (
    <div className="host-files">
      <div className="file-intro">
        <div>
          <h2>Files</h2>
          <p>
            {''}
            {tr(
              'Collect files from multiple hosts, then open the arrival folder or download a ZIP.',
            )}
          </p>
        </div>
        <Button
          variant="secondary"
          disabled={busy}
          onClick={() => {
            notify(null)
            refresh()
          }}
        >
          <RefreshCw />
          {tr('Refresh')}
        </Button>
      </div>
      {notice && (
        <Alert tone={notice.error ? 'danger' : 'success'}>
          {notice.message}
        </Alert>
      )}
      <div className="file-panes">
        <Pane
          key={source + ':' + folder}
          host={host}
          nodes={choices}
          choose={(id) => {
            location.hash = '/network/host/' + id + '/files'
          }}
          path={folder}
          go={(p) => {
            select([])
            go(p)
            notify(null)
          }}
          result={
            supported
              ? result
              : {
                  error: tr('Update the agent of this host to use Files.'),
                }
          }
          disabled={busy}
          selected={selected}
          toggle={(file) =>
            select((old) =>
              old.some((f) => f.name === file.name)
                ? old.filter((f) => f.name !== file.name)
                : [...old, file],
            )
          }
          create={() => open('mkdir')}
          add={add}
        />
        <section
          aria-label={tr('Workspace')}
          className="panel file-pane workspace"
        >
          <div className="file-top">
            <div className="file-label">
              <Layers />
              <h2>{tr('Workspace')}</h2>
            </div>
            <Button
              variant="ghost"
              disabled={busy || !files.length}
              onClick={() => {
                store([])
                notify(null)
              }}
            >
              {tr('Clear')}
            </Button>
          </div>
          <p className="workspace-hint">
            {tr(
              'Only temporary references in this tab. Remove them leave intact the originals.',
            )}
          </p>
          <div className="file-stage">
            <label>
              <input
                type="checkbox"
                disabled={busy || !files.length}
                checked={!!files.length && batch.length === files.length}
                onChange={(e) =>
                  store(
                    files.map((f) => ({
                      ...f,
                      excluded: !e.target.checked,
                    })),
                  )
                }
              />{' '}
              {tr('All [masculine plural]')}
            </label>
            <small>
              {batch.length} {tr('of')} {files.length} · {bytes(total)}
            </small>
          </div>
          <div className="file-list">
            {!files.length ? (
              <div className="file-empty">
                <Layers />
                <strong>{tr('Empty workspace')}</strong>
                <small>
                  {tr('Select files in Explore resources and add them here.')}
                </small>
              </div>
            ) : (
              files.map((f) => (
                <div className="workspace-row" key={idOf(f)}>
                  <label className="file-entry selectable">
                    <input
                      type="checkbox"
                      checked={!f.excluded}
                      disabled={busy}
                      onChange={(e) =>
                        store(
                          files.map((item) =>
                            item === f
                              ? {
                                  ...f,
                                  excluded: !e.target.checked,
                                }
                              : item,
                          ),
                        )
                      }
                    />
                    <FileText />
                    <span>
                      <strong>{f.name}</strong>
                      <small>
                        {f.hostname} · {display(parent(f.path), f.root)}
                      </small>
                    </span>
                    <small>{bytes(f.size)}</small>
                  </label>
                  <Button
                    variant="ghost"
                    disabled={busy}
                    aria-label={
                      tr('Remove') +
                      ' ' +
                      f.name +
                      (' ' + tr('from') + ' ') +
                      f.hostname
                    }
                    onClick={() => remove(f)}
                  >
                    <X />
                  </Button>
                </div>
              ))
            )}
          </div>
          <div className="workspace-download">
            <Button
              variant="secondary"
              disabled={busy || !batch.length}
              onClick={() => execute('zip')}
            >
              <FileArchive />
              {progress && !review ? progress : tr('Download ZIP')}
            </Button>
          </div>
        </section>
      </div>
      <div className="panel file-transfer">
        <div>
          <small>{tr('Destination · Open Folder in Resource Explorer')}</small>
          <strong>{destination}</strong>
          {conflict && <small>{conflict}</small>}
        </div>
        <Button
          variant="secondary"
          disabled={disabled}
          onClick={() => open('copy')}
        >
          <Copy />
          {tr('Copy here')}
        </Button>
        <Button disabled={disabled} onClick={() => open('move')}>
          <MoveRight />
          {tr('Move over here')}
        </Button>
      </div>
      <Dialog
        open={!!review}
        onOpenChange={(v) => {
          if (!v && !busy) ask('')
        }}
      >
        <DialogContent className="file-review">
          <DialogTitle>{actions[review]}</DialogTitle>
          <DialogDescription>{destination}</DialogDescription>
          {review === 'mkdir' ? (
            <label>
              {tr('Folder name')}
              <input
                autoFocus
                disabled={busy}
                value={name}
                onChange={(e) => type(e.target.value)}
                maxLength={255}
              />
            </label>
          ) : (
            <>
              <ul>
                {batch.map((f) => (
                  <li key={idOf(f)}>
                    {f.hostname} · {display(f.path, f.root)} · {bytes(f.size)}
                  </li>
                ))}
              </ul>
              <p>
                {tr(
                  'The existing files are not overwritten. At the first error the transfer stops.',
                )}
              </p>
              {review === 'move' && (
                <Alert tone="warning">
                  {tr(
                    'Each original will be removed after the copy verification.',
                  )}
                </Alert>
              )}
            </>
          )}
          {busy && <p role="status">{progress}</p>}
          <div className="file-buttons">
            <Button variant="secondary" disabled={busy} onClick={() => ask('')}>
              {tr('Cancel')}
            </Button>
            <Button
              disabled={
                busy ||
                (review === 'mkdir'
                  ? !name.trim() ||
                    ['.', '..'].includes(name.trim()) ||
                    /[\\/]/.test(name)
                  : disabled)
              }
              onClick={() => execute(review)}
            >
              {review === 'mkdir'
                ? tr('Create folder')
                : review === 'move'
                  ? tr('Confirm move')
                  : tr('Confirm copy')}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </div>
  )
}
