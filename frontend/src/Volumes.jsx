import { tr, locale } from './i18n.js'
import React, { useEffect, useState } from 'react'
import {
  Button,
  Alert,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
} from '@avel/ui'
import { HardDrive, Folder } from 'lucide-react'
import { volumeAction, volumeMounts } from './api'
import { bytes } from './dockerData'
export function Volumes({ hosts, version }) {
  const [id, pick] = useState('')
  const host = hosts.find((h) => String(h.id) === id) || hosts[0]
  if (!host) return <p>{tr('No Docker environment detected.')}</p>
  return (
    <section className="panel pilot-tools">
      <div className="tool-row">
        <HardDrive />
        <h2>{tr('Volumes and bind mounts')}</h2>
        <select
          aria-label={tr('Docker hosts')}
          value={host.id}
          onChange={(e) => pick(e.target.value)}
        >
          {hosts.map((h) => (
            <option key={h.id} value={h.id}>
              {h.name}
            </option>
          ))}
        </select>
      </div>
      <Storage key={host.id} host={host} version={version} />
    </section>
  )
}
function Storage({ host, version }) {
  const [mounts, setMounts] = useState(null),
    [live, setLive] = useState(null),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(''),
    [q, search] = useState(''),
    [editing, edit] = useState(null),
    [name, type] = useState('')
  const capable = host.can_volumes && host.online
  useEffect(() => {
    let active = true
    volumeMounts(host)
      .then((r) => {
        if (active) setMounts(r)
      })
      .catch((e) => {
        if (active) setError(e.message)
      })
    return () => {
      active = false
    }
  }, [host.id, version])
  useEffect(() => {}, [])
  async function run(action = 'list') {
    setBusy(true)
    setError('')
    setLive(null)
    try {
      if (action !== 'list') {
        await volumeAction(host, {
          action,
          name: editing.name || name,
          confirm: name,
          created: editing.created,
        })
        edit(null)
      }
      setLive(
        await volumeAction(host, {
          action: 'list',
        }),
      )
    } catch (e) {
      setError(e.message)
      edit(null)
    } finally {
      setBusy(false)
    }
  }
  const group = new Map()
  for (const v of live || [])
    group.set('volume:' + v.name, {
      ...v,
      links: [],
    })
  for (const c of mounts || [])
    for (const m of c.mounts || []) {
      if (!['volume', 'bind'].includes(m.Type)) continue
      const label = m.Type === 'bind' ? m.Source : m.Name
      const key = m.Type + ':' + label
      if (!group.has(key))
        group.set(key, {
          name: label,
          bind: m.Type === 'bind',
          links: [],
        })
      group.get(key).links.push({
        ...m,
        ...c,
      })
    }
  const rows = [...group.values()].filter((v) =>
    [v.name, ...v.links.flatMap((l) => [l.name, l.Destination])]
      .join(' ')
      .toLowerCase()
      .includes(q.toLowerCase()),
  )
  const removing = !!editing?.name
  return (
    <>
      <div className="tool-row">
        <input
          type="search"
          placeholder={tr('Search for volume, route or container…')}
          aria-label={tr('Filter volumes')}
          value={q}
          onChange={(e) => search(e.target.value)}
        />
        {capable && (
          <>
            <Button variant="secondary" disabled={busy} onClick={() => run()}>
              {busy ? tr('Wait…') : tr('Verification of use')}
            </Button>
            <Button
              disabled={busy || !mounts}
              onClick={() => {
                type('')
                edit({})
              }}
            >
              {tr('Create volume')}
            </Button>
          </>
        )}
      </div>
      <p>
        {!capable
          ? tr(
              'Only detected mounts. For management, you need an updated and online agent.',
            )
          : live
            ? tr(
                'Use detected by Docker. The bind mounts are in consultation alone.',
              )
            : tr(
                'Use verification to see unused dimensions and volumes. Operation reserved to administrators.',
              )}
      </p>
      {error && <Alert tone="danger">{error}</Alert>}
      {rows.map((v) => (
        <div className="tool-item" key={(v.bind ? 'bind' : 'volume') + v.name}>
          <div className="tool-row">
            {v.bind ? <Folder /> : <HardDrive />}
            <strong>{v.name}</strong>
            <small>
              {v.bind ? 'Bind mount' : v.driver || 'Volume'}{' '}
              {v.size >= 0 ? ' · ' + bytes(v.size) : ''}{' '}
              {v.references >= 0
                ? ' · ' + v.references + (' ' + tr('references'))
                : ''}
            </small>
            {capable && v.removable && mounts && !v.links.length && (
              <Button
                variant="secondary"
                disabled={busy}
                onClick={() => {
                  type('')
                  edit(v)
                }}
              >
                {tr('Delete')}
              </Button>
            )}
          </div>
          {v.links.map((l) => (
            <a
              className="host-link"
              key={l.id + l.Destination}
              href={'#/docker/container/' + host.id + '/' + l.id}
            >
              {l.name || l.id} → {l.Destination} ·{' '}
              {l.RW ? tr('Reading and writing') : tr('Read-only')}
            </a>
          ))}
        </div>
      ))}
      {!rows.length && !error && (
        <p>
          {mounts ? tr('No installation or volume found.') : tr('Loading…')}
        </p>
      )}
      <Dialog
        open={!!editing}
        onOpenChange={(o) => {
          if (!o && !busy) edit(null)
        }}
      >
        <DialogContent className="pilot-drawer">
          <DialogTitle>
            {removing ? tr('Delete volume') : tr('Create volume')}
          </DialogTitle>
          <DialogDescription>
            {host.name} ·{' '}
            {removing
              ? tr(
                  'All data will be deleted permanently. Type the name to confirm.',
                )
              : tr(
                  'Choose a name from 2 to 128 characters for the local volume.',
                )}
          </DialogDescription>
          <label>
            {editing?.name || tr('Volume name')}
            <input
              value={name}
              onChange={(e) => type(e.target.value)}
              disabled={busy}
            />
          </label>
          <Button
            disabled={
              busy ||
              (removing
                ? name !== editing.name
                : !/^[a-zA-Z0-9][a-zA-Z0-9_.-]{1,127}$/.test(name) ||
                  group.has('volume:' + name))
            }
            onClick={() => run(removing ? 'delete' : 'create')}
          >
            {busy
              ? tr('Wait…')
              : removing
                ? tr('Confirm deletion')
                : tr('Confirm creation')}
          </Button>
        </DialogContent>
      </Dialog>
    </>
  )
}
