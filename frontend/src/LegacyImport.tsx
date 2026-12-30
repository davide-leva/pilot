import React, { useState } from 'react'
import { Alert, Button } from '@avel/ui'
import { tr } from './i18n.ts'
import { importOldService } from './api'
import { useContainerTargets } from './Catalog'
import type { readServices } from './pilotOld'

export function LegacyFile({ name, run, load, reset, children }) {
  return (
    <div className="setup-note">
      <label>
        <strong>
          {tr('Import')} · Pilot Old · {name}
        </strong>
        <input
          type="file"
          accept=".yml,.yaml"
          onChange={(event) => {
            const input = event.currentTarget
            const file = input.files?.[0]
            input.value = ''
            if (!file) return
            run(async () => {
              reset()
              try {
                if (file.size > 1024 * 1024) throw Error()
                await load(await file.text())
              } catch {
                throw Error(
                  tr(
                    'Check the Pilot Old file format and size (maximum 1 MB).',
                  ),
                )
              }
            })
          }}
        />
      </label>
      {children}
    </div>
  )
}

type Row = ReturnType<typeof readServices>[number] & {
  selected: boolean
  target: string
  saved?: boolean
  error?: string
}

export function LegacyServices({ run, reload, services }) {
  const [rows, setRows] = useState<Row[]>([])
  return (
    <LegacyFile
      name="services.yml"
      reset={() => setRows([])}
      run={run}
      load={async (text) => {
        const { readServices } = await import('./pilotOld')
        setRows(
          readServices(text).map((row) => ({
            ...row,
            selected: true,
            target: '',
          })),
        )
      }}
    >
      <small>
        {tr(
          'Only the catalog changes. DNS, proxy and certificates stay unchanged.',
        )}
      </small>
      {rows.length > 0 && (
        <Preview {...{ rows, setRows, run, reload, services }} />
      )}
    </LegacyFile>
  )
}

function Preview({
  rows,
  setRows,
  run,
  reload,
  services,
}: {
  rows: Row[]
  setRows: React.Dispatch<React.SetStateAction<Row[]>>
  run: (fn: () => Promise<void>) => void
  reload: () => Promise<unknown>
  services: { domain: string }[]
}) {
  const { targets, error } = useContainerTargets()
  const existing = new Set(services.map((s) => s.domain))
  const available = (row: Row) =>
    row.data && !row.saved && !existing.has(row.data.domain)
  const selected = rows.filter((row) => available(row) && row.selected)
  function change(name: string, patch: Partial<Row>) {
    setRows((old) =>
      old.map((row) => (row.name === name ? { ...row, ...patch } : row)),
    )
  }
  async function save() {
    for (const { name, data, target } of selected) {
      const [env, id] = target.split(':')
      try {
        const result = await importOldService({
          ...data,
          ...(target && {
            docker_env_id: Number(env),
            docker_container_id: id,
          }),
        })
        if (!result?.id) throw Error(tr('Check the service catalog.'))
        change(name, { saved: true, error: '' })
      } catch (e) {
        change(name, { error: e.message })
      }
    }
    await reload()
  }
  return (
    <>
      {error && <Alert tone="warning">{error}</Alert>}
      <div className="legacy-list">
        {rows.map((row) => (
          <div key={row.name} className="setup-row">
            <div>
              <label>
                <input
                  type="checkbox"
                  disabled={!available(row)}
                  checked={!!available(row) && row.selected}
                  onChange={(e) =>
                    change(row.name, { selected: e.target.checked })
                  }
                />
                <strong>{row.name}</strong>
              </label>
              {row.data && (
                <small>
                  {row.data.domain} → {row.data.upstream}
                  {row.data.tls && ' · TLS'}
                  {row.data.websocket && ' · WebSocket'}
                </small>
              )}
              {row.error && <Alert tone="danger">{row.error}</Alert>}
            </div>
            {available(row) ? (
              <select
                aria-label={'Container · ' + row.name}
                value={row.target}
                disabled={!row.selected}
                onChange={(e) => change(row.name, { target: e.target.value })}
              >
                <option value="">{tr('No container')}</option>
                {targets.map((t) => (
                  <option value={t.key} key={t.key}>
                    {t.label}
                  </option>
                ))}
              </select>
            ) : (
              <small>
                {row.saved
                  ? tr('Imported')
                  : row.data
                    ? tr('Domain already present')
                    : tr('Invalid service')}
              </small>
            )}
          </div>
        ))}
      </div>
      <div className="setup-actions">
        <Button
          type="button"
          disabled={!selected.length}
          onClick={() => run(save)}
        >
          {tr('Import')} ({selected.length})
        </Button>
        <Button type="button" variant="secondary" onClick={() => setRows([])}>
          {tr('Close')}
        </Button>
      </div>
    </>
  )
}
