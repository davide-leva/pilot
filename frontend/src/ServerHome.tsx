import { tr } from './i18n.ts'
import { AgentPanel } from './AgentPanel'
import React, { useEffect, useState } from 'react'
import { Button, Alert, Badge } from '@avel/ui'
import { RadioTower } from 'lucide-react'
import { agents, inviteAgent, session } from './api'
export function ServerHome({ address }) {
  const [account, setAccount] = useState(null)
  const [error, setError] = useState('')
  const [version, retry] = useState(0)
  useEffect(() => {
    let active = true
    let timer
    setError('')
    session()
      .then((data) => {
        if (!active) return
        setAccount(data)
        timer = setTimeout(
          () => retry((v) => v + 1),
          Math.max(1000, Date.parse(data.expires_at) - Date.now()),
        )
      })
      .catch((err) => {
        if (active) setError(err.message)
      })
    return () => {
      active = false
      clearTimeout(timer)
    }
  }, [version])
  return (
    <main className="panel login server-home">
      {error ? (
        <>
          <Alert tone="danger">{error}</Alert>
          <Button onClick={() => retry((v) => v + 1)}>{tr('Retry')}</Button>
        </>
      ) : !account ? (
        <p>{tr('Check the session…')}</p>
      ) : (
        <>
          <h1>{tr('Connected Server')}</h1>
          <p>
            {tr('Signed in as')} <strong>{account.username}</strong>.
          </p>
          <AgentList address={address} admin={account.username === 'admin'} />
        </>
      )}
    </main>
  )
}
export function useAgentRows(enabled) {
  const [rows, setRows] = useState(null)
  const [failure, setFailure] = useState('')
  useEffect(() => {
    if (!enabled) return
    let active = true,
      timer
    async function refresh() {
      try {
        const items = await agents()
        if (active) {
          setRows(items)
          setFailure('')
        }
      } catch (err) {
        if (active) setFailure(err.message)
      } finally {
        if (active) timer = setTimeout(refresh, 5000)
      }
    }
    refresh()
    return () => {
      active = false
      clearTimeout(timer)
    }
  }, [enabled])
  return { rows, failure, setRows }
}

export function AgentSummary({ rows, failure }) {
  return (
    <section className="panel agent-summary">
      <div className="line">
        <RadioTower />
        <h2>{tr('Agent')}</h2>
        <a className="host-link" href="#/settings/agent">
          {tr('Manage')}
        </a>
      </div>
      {failure && <Alert tone="danger">{failure}</Alert>}
      {!rows && !failure && <p>{tr('Loading…')}</p>}
      {rows?.length === 0 && !failure && <p>{tr('No registered agent.')}</p>}
      {rows?.map((host) => {
        const pending = ['queued', 'checking'].includes(host.update_status)
        return (
          <a
            key={host.id}
            className="summary-line"
            href={'#/network/host/' + host.host_id}
          >
            <strong>
              {host.hostname}{' '}
              <small>
                {host.version
                  ? 'v' + host.version.replace(/^v/, '')
                  : tr('Version unavailable')}
              </small>
            </strong>
            <Badge
              dot
              tone={
                pending
                  ? 'warning'
                  : host.online
                    ? 'success'
                    : host.last_seen
                      ? 'danger'
                      : 'neutral'
              }
            >
              {pending
                ? tr('Updating')
                : host.online
                  ? tr('Connected')
                  : host.last_seen
                    ? tr('Disconnected')
                    : tr('Registered')}
            </Badge>
          </a>
        )
      })}
    </section>
  )
}

function AgentList({ address, admin }) {
  const { rows, failure, setRows } = useAgentRows(true)
  return (
    <section className="agent-list">
      <h2>{tr('Agent')}</h2>
      {failure && <Alert tone="danger">{failure}</Alert>}
      {!rows ? (
        <p>{tr('Loading…')}</p>
      ) : (
        <AgentPanel
          showToken={admin}
          address={address}
          hosts={rows.map((row) => ({
            ...row,
            agent_id: row.id,
            id: row.invitation_id,
          }))}
          generate={() => inviteAgent()}
          onRemoved={(id) =>
            setRows((current) => current.filter((row) => row.id !== id))
          }
          links
        />
      )}
    </section>
  )
}
