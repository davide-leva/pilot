import { tr, locale } from './i18n.ts'
import { Router } from 'lucide-react'
import { archerModel, fritzModel, isFritz, routerName } from './router'
import React, { useState } from 'react'
import { Button, Input, FormField } from '@avel/ui'
import { writeSetup } from './api'
import tpLink from './tp-link.svg'
import fritz from './fritz.svg'

export function RouterIcon({ router }: { router?: { model?: string } }) {
  if (!router) return <Router size={36} />
  return (
    <img
      className="router-icon"
      src={isFritz(router) ? fritz : tpLink}
      width="68"
      height="36"
      alt=""
    />
  )
}

export function RouterForm({ state, update, run, close }) {
  const saved = state.router
  const [editing, edit] = useState(!saved)
  const [removing, remove] = useState(false)
  const [address, setAddress] = useState(saved?.url || 'http://192.168.1.1')
  const [model, setModel] = useState(saved?.model || archerModel)
  const fritz = model === fritzModel
  function selectModel(next) {
    setModel(next)
    setAddress(
      next === saved?.model
        ? saved.url
        : next === fritzModel
          ? 'http://192.168.178.1:49000'
          : 'http://192.168.1.1',
    )
  }
  function submit(action, fields = {}) {
    run(
      async () => {
        const result = await writeSetup('router', {
          revision: state.revision,
          model: action === 'connect' ? model : saved.model || archerModel,
          action,
          ...fields,
        })
        update(result)
        if (action === 'disconnect') close()
        else edit(false)
      },
      action === 'disconnect'
        ? tr('Disconnected router.')
        : tr('Verified Router.'),
    )
  }
  if (!editing) {
    return (
      <div className="router-info">
        <strong>{routerName(saved)}</strong>
        <span>{saved.url}</span>
        {!isFritz(saved) && <small>Hardware · {saved.hardware || '—'}</small>}
        <small>Firmware · {saved.firmware || '—'}</small>
        <small>
          {tr('Last verification ·')}{' '}
          {new Date(saved.checked_at).toLocaleString(locale)}
        </small>
        {removing ? (
          <>
            <p>{tr('Remove the link and credentials from Pilot?')}</p>
            <div className="setup-actions">
              <Button onClick={() => submit('disconnect')}>
                {tr('Confirm disconnection')}
              </Button>
              <Button variant="ghost" onClick={() => remove(false)}>
                {tr('Cancel')}
              </Button>
            </div>
          </>
        ) : (
          <div className="setup-actions">
            <Button onClick={() => submit('refresh')}>
              {tr('Update data')}
            </Button>
            <Button
              variant="secondary"
              onClick={() => {
                setModel(saved.model || archerModel)
                setAddress(saved.url)
                edit(true)
              }}
            >
              {tr('Edit')}
            </Button>
            <Button variant="ghost" onClick={() => remove(true)}>
              {tr('Disconnect')}
            </Button>
          </div>
        )}
      </div>
    )
  }
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault()
        const fields = new FormData(event.currentTarget)
        submit('connect', {
          url: address,
          ...(fritz && { username: fields.get('username') }),
          password: fields.get('password'),
        })
      }}
    >
      <strong>{tr('Router model')}</strong>
      <label className="router-choice">
        <RouterIcon router={{ model: archerModel }} />
        <span>
          TP-Link <strong>Archer NX200</strong>
          <small>5G · Wi-Fi 6</small>
        </span>
        <input
          type="radio"
          name="model"
          checked={!fritz}
          onChange={() => selectModel(archerModel)}
          value="tplink-archer-nx200"
        />
      </label>
      <label className="router-choice">
        <RouterIcon router={{ model: fritzModel }} />
        <span>
          <strong>FRITZ!Box</strong>
          <small>{tr('TR-064 · LAN, Wi-Fi and NAT')}</small>
        </span>
        <input
          type="radio"
          name="model"
          checked={fritz}
          value={fritzModel}
          onChange={() => selectModel(fritzModel)}
        />
      </label>
      {fritz && (
        <small>
          {tr(
            'Enable access for applications via TR-064 on FRITZ!Box. Use a local user with access to settings.',
          )}
        </small>
      )}
      <FormField
        id="router-url"
        label={
          fritz ? tr('Local address TR-064') : tr('Address of the local panel')
        }
      >
        <Input
          id="router-url"
          name="url"
          required
          autoComplete="off"
          value={address}
          onValueChange={setAddress}
          placeholder="192.168.1.1"
        />
      </FormField>
      {fritz && (
        <FormField id="router-username" label={tr('User FRITZ!Box')}>
          <Input
            id="router-username"
            name="username"
            required
            maxLength={128}
            autoComplete="username"
            defaultValue={isFritz(saved) ? saved.username : ''}
          />
        </FormField>
      )}
      <FormField id="router-password" label={tr('Router Password')}>
        <Input
          key={model}
          id="router-password"
          name="password"
          type="password"
          required
          maxLength={256}
          autoComplete="current-password"
        />
      </FormField>
      <small>
        {tr(
          'Enter the password of the local router panel. Pilot encrypts the password after verification.',
        )}
      </small>
      {!/^https:\/\//i.test(address.trim()) && (
        <small>{tr('HTTP only uses a trusted local network.')}</small>
      )}
      <div className="setup-actions">
        <Button type="submit">
          {saved ? tr('Verify and save') : tr('Check and import')}
        </Button>
        <Button
          type="button"
          variant="ghost"
          onClick={() => (saved ? edit(false) : close())}
        >
          {tr('Cancel')}
        </Button>
      </div>
    </form>
  )
}
