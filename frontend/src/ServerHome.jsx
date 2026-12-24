import { AgentPanel } from './AgentPanel'
import React, { useEffect, useState } from 'react'
import { Button, Alert } from '@avel/ui'
import { agents, inviteAgent, session, switchMode } from './api'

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
          <Button onClick={() => retry((v) => v + 1)}>Riprova</Button>
        </>
      ) : !account ? (
        <p>Verifica della sessione…</p>
      ) : (
        <>
          <h1>Server connesso</h1>
          <p>
            Accesso effettuato come <strong>{account.username}</strong>.
          </p>
          <AgentList address={address} />
          <Button variant="outline" onClick={switchMode}>
            Torna alla demo locale
          </Button>
        </>
      )}
    </main>
  )
}

export function AgentList({ address }) {
  const [rows, setRows] = useState(null)
  const [failure, setFailure] = useState('')
  useEffect(() => {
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
  }, [])
  return (
    <section className="agent-list">
      <h2>Agent</h2>
      {failure && <Alert tone="danger">{failure}</Alert>}
      {!rows ? (
        <p>Caricamento…</p>
      ) : (
        <AgentPanel
          address={address}
          hosts={rows.map((row) => ({
            ...row,
            agent_id: row.id,
            id: row.invitation_id,
          }))}
          generate={() => inviteAgent()}
          links
        />
      )}
    </section>
  )
}
