import { Server, Copy, Plus } from 'lucide-react'
import React, { useEffect, useState } from 'react'
import { Button, Alert } from '@avel/ui'
import { agents, inviteAgent, session, switchMode } from './api'

export function ServerHome() {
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
          <AgentList />
          <Button variant="outline" onClick={switchMode}>
            Torna alla demo locale
          </Button>
        </>
      )}
    </main>
  )
}

export function AgentList() {
  const [rows, setRows] = useState(null)
  const [failure, setFailure] = useState('')
  const [problem, setProblem] = useState('')
  const [invite, setInvite] = useState(null)
  const [busy, setBusy] = useState(false)
  const [copied, setCopied] = useState(false)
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
  useEffect(() => {
    if (!invite) return
    const timer = setTimeout(
      () => setInvite(null),
      Math.max(0, Date.parse(invite.expires_at) - Date.now()),
    )
    return () => clearTimeout(timer)
  }, [invite])
  async function generate() {
    setProblem('')
    setBusy(true)
    setCopied(false)
    try {
      setInvite(await inviteAgent())
    } catch (err) {
      setProblem(err.message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <section className="agent-list">
      <div className="agent-line">
        <h2>Agent</h2>
        <Button onClick={generate} disabled={busy || !!invite}>
          <Plus />
          Collega agent
        </Button>
      </div>
      {invite && (
        <div className="agent-invite">
          <strong>
            Codice monouso · scade alle{' '}
            {new Date(invite.expires_at).toLocaleTimeString('it-IT')}
          </strong>
          <p>
            Avvia <code>./deploy/pilot-agent -register</code> sull’host locale e
            incolla il codice quando richiesto.
          </p>
          <input
            aria-label="Codice monouso"
            readOnly
            value={invite.code}
            onFocus={(e) => e.target.select()}
          />
          <div className="agent-line">
            <Button
              onClick={async () => {
                try {
                  await navigator.clipboard.writeText(invite.code)
                  setCopied(true)
                } catch {
                  setProblem('Seleziona e copia il codice manualmente.')
                }
              }}
            >
              <Copy />
              {copied ? 'Copiato' : 'Copia codice'}
            </Button>
            <Button
              variant="ghost"
              onClick={() => {
                setInvite(null)
                setProblem('')
              }}
            >
              Nascondi
            </Button>
          </div>
        </div>
      )}
      {problem && <Alert tone="danger">{problem}</Alert>}
      {failure ? (
        <Alert tone="danger">{failure}</Alert>
      ) : !rows ? (
        <p>Caricamento…</p>
      ) : !rows.length ? (
        <p className="server-note">
          Nessun agent registrato. Collega il primo host per verificarne lo
          stato.
        </p>
      ) : (
        rows.map((row) => (
          <article key={row.id}>
            <div className="agent-line">
              <strong>
                <Server />{' '}
                <a className="host-link" href={'#/network/host/' + row.host_id}>
                  {row.hostname}
                </a>
              </strong>
              <b className={row.online ? 'agent-online' : 'server-note'}>
                {row.online
                  ? 'Online'
                  : row.last_seen
                    ? 'Offline'
                    : 'In attesa'}
              </b>
            </div>
            <p className="server-note">
              Host #{row.host_id} · {row.version || 'Versione sconosciuta'} ·{' '}
              {row.capabilities.join(', ')}
            </p>
            {row.last_seen && (
              <p className="server-note">
                Ultimo contatto ·{' '}
                {new Date(row.last_seen).toLocaleString('it-IT')}
              </p>
            )}
            {row.capabilities.includes('inventory.v1') && (
              <a className="host-link" href={'#/operations/' + row.host_id}>
                Verifica inventario
              </a>
            )}
          </article>
        ))
      )}
    </section>
  )
}
