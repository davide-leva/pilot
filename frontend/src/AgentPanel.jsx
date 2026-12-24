import React, { useEffect, useState } from 'react'
import { Alert, Button } from '@avel/ui'
import { Check, Copy, Plus, Server } from 'lucide-react'
import './agent-panel.css'

const options = [
  ['console', 'Console Linux'],
  ['assistant-console', 'Console AI limitata'],
  ['assistant-shell', 'Shell AI'],
  ['identity', 'Identità personalizzata'],
]

export function HostList({ hosts, links }) {
  return (
    <div aria-live="polite">
      {hosts
        .filter((h) => h.agent_id)
        .map((h) => (
          <div className="agent-host" key={h.agent_id}>
            <div>
              <strong>
                <Server size={16} />
                {links ? (
                  <a className="host-link" href={'#/network/host/' + h.host_id}>
                    {h.hostname}
                  </a>
                ) : (
                  h.hostname
                )}
              </strong>
              <small>
                {h.ip || 'IP in attesa'} · Docker{' '}
                {h.docker == null
                  ? 'in verifica'
                  : h.docker
                    ? 'disponibile'
                    : 'non disponibile'}
              </small>
            </div>
            <span
              className={h.online ? 'agent-badge connected' : 'agent-badge'}
            >
              {h.online ? (
                <>
                  <Check size={14} /> Connesso
                </>
              ) : h.last_seen ? (
                'Disconnesso'
              ) : (
                'Registrato'
              )}
            </span>
          </div>
        ))}
    </div>
  )
}

export function AgentPanel({ hosts, address, generate, links = false }) {
  const registered = hosts.some((h) => h.agent_id)
  const [adding, setAdding] = useState(false)
  const [invite, setInvite] = useState(null)
  const linked = invite && hosts.some((h) => h.agent_id && h.id === invite.id)
  useEffect(() => {
    if (linked) {
      setInvite(null)
      setAdding(false)
    }
  }, [linked])
  const open = !linked && (adding || !registered || !!invite)
  return (
    <div className="agent-panel">
      {registered && <HostList hosts={hosts} links={links} />}
      {open ? (
        <Registration
          address={address}
          invite={invite}
          generate={generate}
          setInvite={setInvite}
          pending={hosts.filter((h) => !h.agent_id)}
          close={
            registered
              ? () => {
                  setInvite(null)
                  setAdding(false)
                }
              : null
          }
        />
      ) : (
        <Button variant="secondary" onClick={() => setAdding(true)}>
          <Plus />
          Aggiungi host
        </Button>
      )}
    </div>
  )
}

function Registration({
  address,
  invite,
  generate,
  setInvite,
  pending,
  close,
}) {
  const [input, setInput] = useState(address || '')
  const target =
    input && (!input.includes(':') || input.endsWith(']'))
      ? input + ':8091'
      : input
  const loopback = /^(localhost:|127\.|\[::1\]:)/i.test(target)
  const resume = !invite && pending.length === 1 ? pending[0] : null
  const [flags, setFlags] = useState({})
  const [account, setAccount] = useState('')
  const [identity, setIdentity] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [copied, setCopied] = useState('')
  const [expired, setExpired] = useState(false)
  useEffect(() => {
    if (!invite) return
    setExpired(false)
    const timer = setTimeout(
      () => setExpired(true),
      Math.max(0, Date.parse(invite.expires_at) - Date.now()),
    )
    return () => clearTimeout(timer)
  }, [invite])
  const port = Number(target.split(':').at(-1))
  function validationMessage() {
    if (!target)
      return 'Inserisci il nome DNS o l’IP di Pilot. La porta predefinita è 8091.'
    if (
      !/^(?:[a-z0-9][a-z0-9.-]*|\[[a-f0-9:]+\]):[1-9]\d{0,4}$/i.test(target) ||
      port > 65535
    )
      return 'Usa un host senza http:// o https:// e una porta da 1 a 65535.'
    if (flags['assistant-shell'] && !/^[a-z_][a-z0-9_-]*$/i.test(account))
      return 'Inserisci un account Linux valido o disattiva Shell AI.'
    if (flags.identity && !/^\/[\w./-]+$/.test(identity))
      return 'Inserisci un percorso assoluto senza spazi o disattiva Identità personalizzata.'
    return ''
  }
  const problem = validationMessage()
  const valid = !problem
  const command =
    valid && invite && !expired
      ? [
          'pilot-agent',
          '--server',
          target,
          flags.console && '--console',
          flags['assistant-console'] && '--assistant-console',
          flags['assistant-shell'] && '--assistant-shell ' + account,
          flags.identity && '--identity ' + identity,
          "--register <<< '" + invite.code + "'",
        ]
          .filter(Boolean)
          .join(' ')
      : ''
  async function issue(id) {
    setBusy(true)
    setError('')
    setCopied('')
    try {
      const next = await generate(target, id)
      if (!next?.id || !/^[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$/.test(next.code))
        throw Error('Invito non valido')
      setInvite(next)
    } catch (e) {
      setError(e.message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <div className="agent-invite">
      <div className="agent-line">
        <strong>Collega un host</strong>
        {close && (
          <Button variant="ghost" disabled={busy} onClick={close}>
            Chiudi
          </Button>
        )}
      </div>
      <label>
        Indirizzo gRPC di Pilot
        <input
          placeholder="pilot.example.com:8091"
          value={input}
          disabled={busy || (!!invite && !expired)}
          onChange={(e) => {
            setInput(e.target.value.trim())
            setError('')
          }}
        />
      </label>
      <small>
        {problem ||
          (loopback
            ? 'Questo indirizzo funziona solo sul server Pilot o tramite tunnel. Per altri host usa il DNS o l’IP di rete di Pilot.'
            : 'Indirizzo usato dall’agent: ' + target)}
      </small>
      <div
        className="agent-options"
        role="group"
        aria-label="Opzioni di registrazione"
      >
        {options.map(([flag, label]) => (
          <button
            type="button"
            key={flag}
            aria-pressed={!!flags[flag]}
            onClick={() => setFlags({ ...flags, [flag]: !flags[flag] })}
          >
            {flags[flag] && <Check size={14} />}
            {label}
          </button>
        ))}
      </div>
      {flags['assistant-shell'] && (
        <label>
          Account Linux per la shell AI · consente comandi con i privilegi
          dell’account
          <input
            placeholder="pilot-ai"
            value={account}
            onChange={(e) => setAccount(e.target.value)}
          />
        </label>
      )}
      {flags.identity && (
        <label>
          Percorso assoluto del file di identità
          <input
            placeholder="/var/lib/pilot-agent/identity.json"
            value={identity}
            onChange={(e) => setIdentity(e.target.value)}
          />
        </label>
      )}
      {error && <Alert tone="danger">{error}</Alert>}
      {resume && (
        <small>
          {resume.label} · {resume.expired ? 'scaduto' : 'in attesa'}.
          Rigenerando il comando sostituisci il token precedente.
        </small>
      )}
      {expired && <small>Invito scaduto. Rigenera il comando.</small>}
      {command && (
        <>
          <small>
            Esegui in Bash sull’host con pilot-agent nel PATH. Il comando
            contiene un token monouso valido fino alle{' '}
            {new Date(invite.expires_at).toLocaleTimeString('it-IT')} e può
            restare nella cronologia.
          </small>
          <code className="agent-command">{command}</code>
        </>
      )}
      <div className="agent-options">
        {command && (
          <Button
            onClick={async () => {
              try {
                await navigator.clipboard.writeText(command)
                setCopied(command)
                setError('')
              } catch {
                setError('Seleziona e copia il comando manualmente.')
              }
            }}
          >
            <Copy />
            {copied === command ? 'Copiato' : 'Copia comando'}
          </Button>
        )}
        {command && (
          <Button
            variant="secondary"
            onClick={() => {
              setInvite(null)
              setCopied('')
            }}
          >
            Modifica indirizzo
          </Button>
        )}
        {(!invite || expired) && (
          <Button
            disabled={!valid || busy}
            onClick={() => issue(invite?.id ?? resume?.id)}
          >
            {invite || resume ? 'Rigenera comando' : 'Genera comando'}
          </Button>
        )}
      </div>
      {!invite &&
        !resume &&
        pending.map((h) => (
          <div className="agent-line" key={h.id}>
            <small>
              {h.label} · {h.expired ? 'scaduto' : 'in attesa'}
            </small>
            <Button
              variant="secondary"
              disabled={!valid || busy}
              onClick={() => issue(h.id)}
            >
              Rigenera
            </Button>
          </div>
        ))}
    </div>
  )
}
