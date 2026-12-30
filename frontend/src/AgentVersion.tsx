import { tr } from './i18n.ts'
import React, { useEffect, useState } from 'react'
import { Button } from '@avel/ui'
import { Download } from 'lucide-react'
import { Confirm } from './Overview'
import { updateAgent } from './api'
import './agent-panel.css'

const messages = {
  queued: tr('Request waiting for the agent'),
  checking: tr('Verification or installation in progress…'),
  current: tr('No newer version'),
  missing: tr('Release or package not available on GitHub'),
  failed: tr('Unsuccessful update. Consult the logs of the agent.'),
  expired: tr('Expired time. Unofficial update.'),
  updated: tr('New version confirmed'),
}

export function AgentVersion({ host }) {
  const [confirmation, setConfirmation] = useState(null)
  const [sent, setSent] = useState(false)
  useEffect(() => {
    if (!sent) return
    const timeout = setTimeout(() => setSent(false), 20000)
    return () => clearTimeout(timeout)
  }, [sent])
  useEffect(() => {
    setSent(false)
  }, [host.update_status, host.version])
  const status = sent ? 'queued' : host.update_status
  const busy = status === 'queued' || status === 'checking'
  const supported = host.capabilities?.includes('agent.manual-update.v1')
  const waiting = !host.online && !host.last_seen && !host.version
  const reason = waiting
    ? tr('Check the agent service on the host: systemctl status pilot-agent')
    : !supported
      ? tr('Requires a .deb package compatible with systemd')
      : !host.online
        ? 'Agent offline'
        : null
  const name = host.hostname || host.name
  return (
    <div className="agent-version">
      <div>
        <strong>
          {host.version
            ? 'Agent v' + host.version.replace(/^v/, '')
            : waiting
              ? tr('Waiting for the first agent connection')
              : tr('Agent version not available')}
        </strong>
        <Button
          type="button"
          variant="secondary"
          aria-label={tr('Updated agent') + ' ' + name}
          disabled={busy || !!reason || !host.agent_upstream}
          onClick={() =>
            setConfirmation({
              name,
              repo: host.agent_upstream,
              id: host.agent_id,
            })
          }
        >
          <Download size={14} /> {tr('Updated agent')}
        </Button>
      </div>
      <small role="status">{messages[status] || reason}</small>
      {confirmation && (
        <Confirm
          title={tr('Update the agent of') + ' ' + confirmation.name + '?'}
          description={tr(
            'Pilot will check the latest stable release. If it is more recent, the agent will install the package as root and reboot.',
          )}
          action={tr('Check and update')}
          close={() => setConfirmation(null)}
          run={async () => {
            await updateAgent(confirmation.id, confirmation.repo)
            setSent(true)
          }}
        >
          <p>{confirmation.repo}</p>
        </Confirm>
      )}
    </div>
  )
}
