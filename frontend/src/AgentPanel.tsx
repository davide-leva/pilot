import { copyCommand } from './copyCommand'
import { tr, locale } from './i18n.ts'
import { AgentVersion, UpdateAllAgents } from './AgentVersion'
import React, { useEffect, useRef, useState } from 'react'
import { Alert, Button, Input } from '@avel/ui'
import {
  Check,
  Copy,
  Plus,
  Server,
  Trash2,
  Power,
  Terminal,
  SquareTerminal,
  Fingerprint,
} from 'lucide-react'
import { Confirm } from './Overview'
import { registrationToken, removeAgent } from './api'
import './agent-panel.css'

const options = [
  ['systemd', tr('Automatic start (systemd)'), Power],
  ['console', tr('Linux console'), Terminal],
  ['assistant-shell', tr('AI console'), SquareTerminal],
  ['identity', tr('Personalized identity'), Fingerprint],
] as const

interface AgentHost {
  agent_id?: string
  host_id: number
  hostname: string
  ip?: string
  docker?: boolean
  online?: boolean
  last_seen?: string
}

export function HostList({
  hosts,
  links = false,
  onRemove,
}: {
  hosts: AgentHost[]
  links?: boolean
  onRemove?: (host: AgentHost) => void
}) {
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
              <AgentVersion host={h} />
              <small>
                {h.ip || tr('Pending IP')} · Docker{' '}
                {h.docker == null
                  ? tr('in check')
                  : h.docker
                    ? tr('available')
                    : tr('not available')}
              </small>
            </div>
            <div className="agent-host-actions">
              <span
                className={h.online ? 'agent-badge connected' : 'agent-badge'}
              >
                {h.online ? (
                  <>
                    <Check size={14} /> {tr('Connected')}
                  </>
                ) : h.last_seen ? (
                  tr('Disconnected')
                ) : (
                  tr('Registered')
                )}
              </span>
              {onRemove && (
                <Button
                  variant="ghost"
                  type="button"
                  aria-label={tr('Remove agent') + ' ' + h.hostname}
                  onClick={() => onRemove(h)}
                >
                  <Trash2 size={16} /> {tr('Remove')}
                </Button>
              )}
            </div>
          </div>
        ))}
    </div>
  )
}

function RegistrationToken() {
  const [code, setCode] = useState('')
  const [error, setError] = useState('')
  const [copied, setCopied] = useState(false)
  const [rotating, setRotating] = useState(false)
  const ref = useRef<HTMLElement>(null)
  useEffect(() => {
    let active = true
    registrationToken().then(
      (value) => active && setCode(value),
      (e) => active && setError(e.message),
    )
    return () => {
      active = false
    }
  }, [])
  return (
    <div className="agent-invite">
      <strong>{tr('Agent registration token (IaC)')}</strong>
      <small>
        {tr('Reusable until rotated. Store it in your IaC secret manager.')}
      </small>
      {error && <Alert tone="danger">{error}</Alert>}
      {code && (
        <>
          <code className="agent-token" ref={ref}>
            {code}
          </code>
          <div className="agent-options">
            <Button
              type="button"
              onClick={async () => {
                const ok = await copyCommand(code, ref.current)
                setCopied(ok)
                setError(ok ? '' : tr('Select and copy the command manually.'))
              }}
            >
              <Copy /> {copied ? tr('Token copied') : tr('Copy token')}
            </Button>
            <Button
              type="button"
              variant="secondary"
              onClick={() => setRotating(true)}
            >
              {tr('Rotate token')}
            </Button>
          </div>
        </>
      )}
      {rotating && (
        <Confirm
          title={tr('Rotate token')}
          description={tr(
            'Scripts using the old token will stop registering hosts. Connected agents are unaffected.',
          )}
          action={tr('Regenerate')}
          close={() => setRotating(false)}
          run={async () => {
            setCode(await registrationToken(true))
            setCopied(false)
            setError('')
            setRotating(false)
          }}
        />
      )}
    </div>
  )
}

export function AgentPanel({
  hosts,
  address,
  generate,
  links = false,
  admin = true,
  onRemoved,
}) {
  const [removing, setRemoving] = useState(null)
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
      {admin && <RegistrationToken />}
      {registered && admin && <UpdateAllAgents hosts={hosts} />}
      {registered && (
        <HostList hosts={hosts} links={links} onRemove={setRemoving} />
      )}
      {removing && (
        <Confirm
          title={tr('Remove the agent of') + ' ' + removing.hostname + '?'}
          description={
            tr('Host #') +
            removing.host_id +
            (removing.ip ? ' · ' + removing.ip : '')
          }
          action={tr('Remove agent')}
          close={() => setRemoving(null)}
          run={async () => {
            await removeAgent(removing.agent_id)
            onRemoved(removing.agent_id)
          }}
        >
          <p>
            {tr(
              'Pilot will close the connections and retrieve the identity of the agent.The historian and the services will remain saved.',
            )}
          </p>
          <p>
            {tr(
              'The program will be installed on the host. To reconnect it, it generates a new invitation and repeats the registration.',
            )}
          </p>
        </Confirm>
      )}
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
          {tr('Add host')}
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
  const [flags, setFlags] = useState<Record<string, boolean>>({ systemd: true })
  const aiConsole = flags.console && flags['assistant-shell']
  const [account, setAccount] = useState('')
  const [root, setRoot] = useState('/docker')
  const [identity, setIdentity] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const commandRef = useRef(null)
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
      return tr("Enter Pilot's DNS name or IP. The default port is 8091.")
    if (
      !/^(?:[a-z0-9][a-z0-9.-]*|\[[a-f0-9:]+\]):[1-9]\d{0,4}$/i.test(target) ||
      port > 65535
    )
      return tr(
        'Use a host without http:// or https:// and a port from 1 to 65535.',
      )
    if (aiConsole && !/^[a-z_][a-z0-9_-]*$/i.test(account))
      return tr('Enter a valid Linux account or disable the AI console.')
    if (
      !/^\/(?:[\w.-]+\/)*[\w.-]+$/.test(root) ||
      root.split('/').some((x) => x === '.' || x === '..')
    )
      return tr(
        'Use an absolute deployment folder without spaces or relative segments.',
      )
    if (flags.identity && !/^\/[\w./-]+$/.test(identity))
      return tr(
        'Enter an absolute path without spaces or disable Personal identity.',
      )
    return ''
  }
  const problem = validationMessage()
  const valid = !problem
  const command =
    valid && invite && !expired
      ? [
          flags.systemd ? 'sudo /usr/bin/pilot-agent --systemd' : 'pilot-agent',
          '--server',
          target,
          flags.console && '--console',
          aiConsole && '--assistant-shell ' + account,
          root !== '/docker' && '--deploy-root ' + root,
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
        throw Error(tr('Not valid invitation'))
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
        <strong>
          <Server size={18} />
          {tr('Connect a host')}
        </strong>
        {close && (
          <Button variant="ghost" disabled={busy} onClick={close}>
            {tr('Close')}
          </Button>
        )}
      </div>
      <label>
        {tr('Address gRPC by Pilot')}
        <Input
          placeholder="pilot.example.com:8091"
          value={input}
          disabled={busy || (!!invite && !expired)}
          onValueChange={(value) => {
            setInput(value.trim())
            setError('')
          }}
        />
      </label>
      <small>
        {problem ||
          (loopback
            ? tr(
                'This address only works on the Pilot server or through tunnels. For other hosts, use the DNS or the Pilot network IP.',
              )
            : tr('Address used by the agent:') + ' ' + target)}
      </small>
      <div
        className="agent-options"
        role="group"
        aria-label={tr('Registration Options')}
      >
        {options.map(([flag, label, Icon]) => (
          <button
            type="button"
            key={flag}
            disabled={flag === 'assistant-shell' && !flags.console}
            title={
              flag === 'assistant-shell' && !flags.console
                ? tr('Enable Linux console first.')
                : undefined
            }
            aria-pressed={!!flags[flag]}
            onClick={() =>
              setFlags({
                ...flags,
                ...(flag === 'console' && { 'assistant-shell': false }),
                ...(flag === 'identity' && { systemd: false }),
                ...(flag === 'systemd' && { identity: false }),
                [flag]: !flags[flag],
              })
            }
          >
            <Icon size={17} />
            <span>{label}</span>
            <span className="agent-choice">
              {flags[flag] && <Check size={13} />}
            </span>
          </button>
        ))}
      </div>
      {flags.systemd && (
        <small>
          {tr(
            'It requires the .deb package. After registration the agent starts as root and restarts at each ignition. To run it first, turn off the automatic start.',
          )}
        </small>
      )}
      {aiConsole && (
        <label>
          {tr(
            'Linux account for the AI console · Commands run with this account’s privileges',
          )}
          <Input
            placeholder="pilot-ai"
            value={account}
            onValueChange={setAccount}
          />
        </label>
      )}
      <label>
        {tr('Deploy Folder')}
        <Input value={root} onValueChange={setRoot} />
      </label>
      {flags.identity && (
        <label>
          {tr('Absolute path of the identity file')}
          <Input
            placeholder="/var/lib/pilot-agent/identity.json"
            value={identity}
            onValueChange={setIdentity}
          />
        </label>
      )}
      {error && <Alert tone="danger">{error}</Alert>}
      {resume && (
        <small>
          {resume.label} · {resume.expired ? tr('expired') : tr('Waiting')}
          {tr('. Regenerating the command replaces the previous token.')}
        </small>
      )}
      {expired && (
        <small>{tr('Expired envoy, regenerates the command.')}</small>
      )}
      {command && (
        <>
          <small>
            {tr(
              'Run in Bash on the host with pilot-agent in the PATH. The command contains a valid disposable token up to',
            )}{' '}
            {new Date(invite.expires_at).toLocaleTimeString(locale)}{' '}
            {tr('and can stay in the history.')}
          </small>
          <code ref={commandRef} className="agent-command">
            {command}
          </code>
        </>
      )}
      <div className="agent-options">
        {command && (
          <Button
            type="button"
            onClick={async () => {
              const ok = await copyCommand(command, commandRef.current)
              if (commandRef.current?.textContent !== command) return
              setCopied(ok ? command : '')
              setError(ok ? '' : tr('Select and copy the command manually.'))
            }}
          >
            <Copy />
            {copied === command ? tr('Copied') : tr('Copy command')}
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
            {tr('Edit address')}
          </Button>
        )}
        {(!invite || expired) && (
          <Button
            disabled={!valid || busy}
            onClick={() => issue(invite?.id ?? resume?.id)}
          >
            {invite || resume
              ? tr('Regenerates command')
              : tr('Generate command')}
          </Button>
        )}
      </div>
      {!invite &&
        !resume &&
        pending.map((h) => (
          <div className="agent-line" key={h.id}>
            <small>
              {h.label} · {h.expired ? tr('expired') : tr('Waiting')}
            </small>
            <Button
              variant="secondary"
              disabled={!valid || busy}
              onClick={() => issue(h.id)}
            >
              {tr('Regenerate')}
            </Button>
          </div>
        ))}
    </div>
  )
}
