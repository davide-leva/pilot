import { tr, locale } from './i18n.ts'
import React, { useState } from 'react'
import {
  Button,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
  FormField,
  Input,
  Alert,
} from '@avel/ui'
import { Pencil, Trash2 } from 'lucide-react'
import { Picker } from './Picker'
import { changeRouter } from './api'

const protocol = (value) => (value === 'TCP or UDP' ? 'TCP + UDP' : value)
const ruleName = (row) => row.name || row.protocol + ' ' + row.external
function summary(row, nat) {
  return nat
    ? ruleName(row) +
        ' · ' +
        protocol(row.protocol) +
        ' ' +
        row.external +
        ' → ' +
        row.ip +
        ':' +
        row.internal +
        (row.enabled ? ' ' + tr('· Active') : ' ' + tr('· Disabled'))
    : row.mac +
        ' → ' +
        row.ip +
        (row.enabled ? ' ' + tr('· Active') : ' ' + tr('· Disabled'))
}
export function RuleActions({ row, kind, open, disabled }) {
  const name = kind === 'nat' ? ruleName(row) : row.ip
  return (
    <div className="router-buttons">
      <Button
        variant="ghost"
        disabled={disabled || !row.id}
        aria-label={tr('Edit') + ' ' + name}
        onClick={() => open(kind, 'update', row)}
      >
        <Pencil />
        {tr('Edit')}
      </Button>
      <Button
        variant="ghost"
        disabled={disabled || !row.id}
        aria-label={tr('Delete') + ' ' + name}
        onClick={() => open(kind, 'delete', row)}
      >
        <Trash2 />
        {tr('Delete')}
      </Button>
    </div>
  )
}

export function NatRules({ rules, open, disabled, fritz, mappingIP }) {
  return (
    <section id="router-nat" tabIndex={-1} className="panel router-clients">
      <h3>
        {tr('NAT port forwarding ·')} {rules?.length ?? '—'}
      </h3>
      {fritz && (
        <p>
          {tr(
            'TR-064 allows forwarding only to the device that runs Pilot. The other rules are managed by FRITZ!Box.',
          )}
        </p>
      )}
      {fritz && rules && !mappingIP && (
        <p>
          {tr('Pilot LAN address unverified. Port forwarding is read-only.')}
        </p>
      )}
      {fritz && rules && mappingIP && (
        <Button
          disabled={disabled}
          onClick={() =>
            open('nat', 'add', {
              ip: mappingIP,
              protocol: 'TCP',
              internal: '',
              external: '',
            })
          }
        >
          {tr('Add forwarding')}
        </Button>
      )}
      {!rules ? (
        <p>{tr('The router did not return the IPv4 rules.')}</p>
      ) : !rules.length ? (
        <p>{tr('No configured forwarding.')}</p>
      ) : (
        <div className="router-list">
          <table>
            <thead>
              <tr>
                {[
                  tr('Service'),
                  tr('Protocol'),
                  tr('External port'),
                  tr('Target IP'),
                  tr('Internal port'),
                  tr('Status'),
                  tr('Actions'),
                ].map((k) => (
                  <th key={k}>{k}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rules.map((row) => (
                <tr key={row.id}>
                  <td>
                    {ruleName(row)}
                    <small>{row.wan}</small>
                  </td>
                  <td>{protocol(row.protocol)}</td>
                  <td>{row.external}</td>
                  <td>{row.ip}</td>
                  <td>{row.internal}</td>
                  <td>
                    {row.enabled
                      ? tr('Active [feminine]')
                      : tr('Disabled [feminine]')}
                  </td>
                  <td>
                    {row.readonly ? (
                      <small>{tr('Read-only')}</small>
                    ) : (
                      <RuleActions
                        row={row}
                        kind="nat"
                        open={open}
                        disabled={disabled}
                      />
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  )
}

export function RuleEditor({ draft, close, saved }) {
  const { kind, action, row, checked_at, hosts, natRules } = draft
  const nat = kind === 'nat',
    deleting = action === 'delete',
    adding = action === 'add'
  const [fields, set] = useState({ ...row, enabled: row.enabled ?? true })
  const [selected, select] = useState('')
  const [manual, remember] = useState({ mac: '', ip: '' })
  const host = hosts.find((h) => h.mac === selected)
  const originalIP = host?.ip || row.ip
  const related = natRules.filter((rule) => rule.ip === originalIP)
  function selectHost(value) {
    const next = hosts.find((h) => h.mac === value)
    if (!selected) remember({ mac: fields.mac || '', ip: fields.ip || '' })
    select(value)
    set({ ...fields, ...(next ? { mac: next.mac, ip: next.ip } : manual) })
  }
  const [review, confirm] = useState(deleting)
  const [busy, wait] = useState(false)
  const [error, fail] = useState('')
  function field(key, label, props = {}) {
    const id = 'rule-' + key
    return (
      <FormField id={id} label={label}>
        <Input
          id={id}
          required
          value={fields[key] ?? ''}
          onValueChange={(v) => set({ ...fields, [key]: v })}
          autoComplete="off"
          {...props}
        />
      </FormField>
    )
  }
  async function apply() {
    if (busy) return
    wait(true)
    fail('')
    const payload: Record<string, string | boolean | number> = {
      kind,
      action,
      id: adding ? '' : row.id,
      checked_at,
      confirm: true,
    }
    if (!deleting) {
      payload.ip = fields.ip.trim()
      payload.enabled = fields.enabled
      if (nat)
        Object.assign(payload, {
          protocol: fields.protocol,
          internal: fields.internal.trim(),
          external: fields.external.trim(),
          name: (fields.name || '').trim(),
        })
      else payload.mac = fields.mac.trim()
    }
    try {
      const status = await changeRouter(payload)
      saved(
        status,
        deleting
          ? tr('Verified deletion on the router.')
          : nat
            ? tr('NAT rule checked on the router.')
            : tr('DHCP reservation verified on the router.'),
      )
    } catch (e) {
      fail(e.message)
      wait(false)
    }
  }
  return (
    <Dialog
      open
      onOpenChange={(v) => {
        if (!v && !busy) close()
      }}
    >
      <DialogContent>
        <DialogTitle>
          {deleting
            ? tr('Delete')
            : adding
              ? nat
                ? tr('Add forwarding')
                : tr('Book IP')
              : tr('Edit')}
          {adding
            ? ''
            : nat
              ? ' ' + tr('rule NAT')
              : ' ' + tr('DHCP reservation')}
        </DialogTitle>
        <DialogDescription>
          {nat
            ? tr('IPv4 forwarding from the router to the local network.')
            : tr('The router assigns the IP to the device based on the MAC.')}
        </DialogDescription>
        <div className="router-editor">
          {!review ? (
            <form
              onSubmit={(e) => {
                e.preventDefault()
                confirm(true)
              }}
            >
              {nat ? (
                <>
                  {field('name', tr('Service'), {
                    maxLength: 32,
                    required: false,
                  })}
                  <Picker
                    aria-label={tr('Protocol')}
                    value={fields.protocol}
                    onValueChange={(protocol) => set({ ...fields, protocol })}
                    options={(draft.fritz
                      ? adding
                        ? ['TCP', 'UDP']
                        : [row.protocol]
                      : ['TCP', 'UDP', 'TCP or UDP']
                    ).map((p) => [p, protocol(p)])}
                  />
                  <div className="setup-pair">
                    {field('external', tr('External port'), {
                      placeholder: '443',
                      readOnly: draft.fritz && !adding,
                      pattern: draft.fritz ? '[0-9]{1,5}' : undefined,
                    })}
                    {field('internal', tr('Internal port'), {
                      placeholder: '8443',
                      pattern: draft.fritz ? '[0-9]{1,5}' : undefined,
                    })}
                  </div>
                  <small>
                    {draft.fritz
                      ? tr('Use a single port from 1 to 65535.')
                      : tr(
                          'For a range, use the same values on both sides, for example 8000-8010.',
                        )}
                  </small>
                </>
              ) : (
                <>
                  {adding &&
                    !row.mac &&
                    (hosts.length ? (
                      <label className="router-host-choice">
                        Host
                        <select
                          aria-label="Host"
                          value={selected}
                          onChange={(e) => selectHost(e.target.value)}
                        >
                          <option value="">{tr('Manual insertion')}</option>
                          {hosts.map((h) => (
                            <option key={h.mac} value={h.mac}>
                              {[h.name, h.ip, h.mac]
                                .filter(Boolean)
                                .join(' · ')}
                            </option>
                          ))}
                        </select>
                      </label>
                    ) : (
                      <small>
                        {tr(
                          'No host with a name available without reservation. Enter the MAC manually.',
                        )}
                      </small>
                    ))}
                  {field('mac', tr('MAC address'), {
                    readOnly: !!row.mac || !!host,
                    placeholder: 'AA:BB:CC:DD:EE:FF',
                  })}
                </>
              )}
              {field(
                'ip',
                nat ? tr('Target IP') : tr('IPv4 address to be reserved'),
                { placeholder: '192.168.1.10', readOnly: draft.fritz },
              )}
              <label>
                <input
                  type="checkbox"
                  checked={fields.enabled}
                  onChange={(e) =>
                    set({ ...fields, enabled: e.target.checked })
                  }
                />{' '}
                {nat ? tr('Active rule') : tr('Active reservation')}
              </label>
              <div className="actions">
                <Button type="button" variant="ghost" onClick={close}>
                  {tr('Cancel')}
                </Button>
                <Button type="submit">{tr('Review change')}</Button>
              </div>
            </form>
          ) : (
            <>
              {!adding && (
                <div>
                  <small>
                    {deleting
                      ? tr('Pending deletion')
                      : tr('Current configuration')}
                  </small>
                  <strong>{summary(row, nat)}</strong>
                </div>
              )}
              {!deleting && (
                <div>
                  <small>{tr('New configuration')}</small>
                  <strong>
                    {host && host.name + ' · '}
                    {summary(fields, nat)}
                  </strong>
                </div>
              )}
              {nat ? (
                <Alert tone="warning">
                  {deleting || !fields.enabled
                    ? tr('The connections that use this forwarding could stop.')
                    : tr(
                        'The destination service can be reached from the Internet.',
                      )}
                </Alert>
              ) : (
                <>
                  <p>
                    {deleting || !fields.enabled
                      ? tr(
                          'The device can receive another IP at the DHCP renewal.',
                        )
                      : tr('The new address applies to DHCP renewal.')}{' '}
                    {tr('Pilot will automatically update the state.')}
                  </p>
                  {related.length > 0 &&
                    (deleting || originalIP !== fields.ip) && (
                      <Alert tone="warning">
                        {tr('NAT forwarding towards')} {originalIP}{' '}
                        {tr('will remain unchanged ·')}{' '}
                        {related.map(ruleName).join(', ')}
                      </Alert>
                    )}
                </>
              )}
              {error && <Alert tone="danger">{error}</Alert>}
              <div className="actions">
                <Button
                  variant="ghost"
                  disabled={busy}
                  onClick={() => {
                    fail('')
                    if (deleting) close()
                    else confirm(false)
                  }}
                >
                  {deleting ? tr('Cancel') : tr('Back')}
                </Button>
                <Button disabled={busy} onClick={apply}>
                  {busy
                    ? tr('Checking…')
                    : deleting
                      ? tr('Confirm deletion')
                      : tr('Apply to router')}
                </Button>
              </div>
            </>
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}
