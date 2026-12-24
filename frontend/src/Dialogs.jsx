import { Picker } from './Picker'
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
import { change, login, demo, lab, createService } from './api'
import { editable } from './resources'
export const labels = {
  managed: 'Gestita',
  static: 'Statica',
  external: 'Esterna',
}
export const provider = {
  records: 'Cloudflare',
  routes: 'Nginx Proxy Manager',
  certs: 'Nginx Proxy Manager',
}
const fields = {
  name: 'Nome',
  domain: 'Dominio',
  value: 'Valore',
  ttl: 'TTL (secondi)',
  record_type: 'Tipo',
  upstream: 'Destinazione',
  websocket: 'WebSocket',
  tls: 'TLS',
  provider_id: 'ID provider',
  expires_at: 'Scadenza',
  enabled: 'Abilitata',
  comment: 'Commento',
  image: 'Immagine',
  environment: 'Host',
  stack: 'Stack',
  published: 'Porte pubblicate',
  usage: 'Risorse',
  state: 'Stato',
}
function Field({ label, ...props }) {
  return (
    <FormField label={label}>
      <Input required {...props} />
    </FormField>
  )
}
export function Login({ onLogin, mfa }) {
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  async function submit(e) {
    e.preventDefault()
    if (busy) return
    setBusy(true)
    setError('')
    try {
      await login(Object.fromEntries(new FormData(e.target)))
      onLogin()
    } catch (err) {
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <form className="panel login" onSubmit={submit}>
      <h1>Accedi a Pilot</h1>
      <p className="server-note">
        {lab
          ? 'Laboratorio isolato · Usa solo credenziali di prova.'
          : 'Stai accedendo al server reale. I dati della demo restano nel browser.'}
      </p>
      <Field label="Nome utente" name="username" autoComplete="username" />
      <Field
        label="Password"
        type="password"
        name="password"
        autoComplete="current-password"
      />
      {mfa && (
        <Field
          label="Codice app o codice di recupero"
          name="otp"
          autoComplete="one-time-code"
        />
      )}
      {error && <Alert tone="danger">{error}</Alert>}
      <Button type="submit" disabled={busy}>
        {busy ? 'Accesso in corso…' : 'Accedi'}
      </Button>
    </form>
  )
}
export function ResourceDialog({ kind, row, close, refresh, draft }) {
  const [mode, setMode] = useState(row ? 'view' : 'edit')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const dns = kind === 'records'
  const name = row?.domain || row?.name
  const title = draft
    ? 'Nuovo servizio'
    : mode === 'view'
      ? name
      : mode === 'delete'
        ? 'Elimina risorsa'
        : (row ? 'Modifica ' : 'Nuovo ') + (dns ? 'record DNS' : 'record proxy')
  async function save(e) {
    e.preventDefault()
    const values = Object.fromEntries(new FormData(e.currentTarget))
    for (const key in values) values[key] = values[key].trim()
    if (mode !== 'delete') {
      if (dns) values.ttl = Number(values.ttl)
      else {
        if (!/^https?:\/\//i.test(values.upstream))
          return setError('Usa un indirizzo HTTP o HTTPS.')
        values.websocket = !!values.websocket
        values.tls = !!values.tls
      }
      if (row) values.enabled = !!values.enabled
    }
    setBusy(true)
    setError('')
    try {
      if (draft) {
        const url = new URL(values.upstream)
        if (
          Number(url.port || (url.protocol === 'https:' ? 443 : 80)) !==
          draft.port
        )
          return setError(
            'La destinazione deve usare la porta ' + draft.port + '.',
          )
        await createService({
          ...values,
          docker_env_id: draft.hostId,
          docker_container_id: draft.containerId,
        })
      } else await change(kind, row, mode === 'delete' ? null : values)
      close()
      refresh()
    } catch (err) {
      setError(err.message)
      setBusy(false)
    }
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !busy) close()
      }}
    >
      <DialogContent>
        <DialogTitle>{title}</DialogTitle>
        <DialogDescription>
          {draft
            ? draft.host + ' · ' + draft.name + ' · Porta ' + draft.port
            : mode === 'delete'
              ? 'Eliminare la configurazione statica di ' + name + ' da Pilot?'
              : mode === 'view'
                ? [provider[kind], labels[row.type]]
                    .filter(Boolean)
                    .join(' · ') || 'Dettagli'
                : (demo ? 'Modalità demo · ' : '') +
                  'Configurazione statica · ' +
                  provider[kind]}
        </DialogDescription>
        {mode === 'view' ? (
          <>
            <dl>
              {Object.entries(fields).map(
                ([k, label]) =>
                  row[k] !== undefined &&
                  row[k] !== '' && (
                    <div key={k}>
                      <dt>{label}</dt>
                      <dd>
                        {typeof row[k] === 'boolean'
                          ? row[k]
                            ? 'Sì'
                            : 'No'
                          : k === 'expires_at'
                            ? new Date(row[k]).toLocaleString('it')
                            : row[k]}
                      </dd>
                    </div>
                  ),
              )}
            </dl>
            {row.type === 'external' && (
              <p>Questa risorsa è gestita direttamente sul provider.</p>
            )}
            {row.type === 'managed' && (
              <p>Pilot gestisce questa risorsa tramite il servizio esposto.</p>
            )}
            {kind === 'certs' && row.type === 'static' && (
              <p>
                Il certificato è associato a un record proxy statico con TLS.
              </p>
            )}
            <footer>
              {editable(kind, row) ? (
                <>
                  <Button variant="danger" onClick={() => setMode('delete')}>
                    <Trash2 />
                    Elimina
                  </Button>
                  <Button onClick={() => setMode('edit')}>
                    <Pencil />
                    Modifica
                  </Button>
                </>
              ) : (
                <Button variant="secondary" onClick={close}>
                  Chiudi
                </Button>
              )}
            </footer>
          </>
        ) : (
          <form onSubmit={save}>
            {mode === 'edit' && (
              <>
                {dns ? (
                  <>
                    <Field
                      name="name"
                      label="Nome DNS"
                      defaultValue={row?.name}
                      placeholder="app.example.com"
                      pattern="\S+"
                    />
                    <div className="pair">
                      <FormField id="dns-record-type" label="Tipo">
                        <Picker
                          id="dns-record-type"
                          required
                          name="record_type"
                          defaultValue={row?.record_type || 'A'}
                          options={['A', 'AAAA', 'CNAME', 'TXT', 'SRV'].map(
                            (t) => [t, t],
                          )}
                        />
                      </FormField>
                      <Field
                        name="ttl"
                        label="TTL in secondi (1 = auto)"
                        type="number"
                        min={1}
                        step={1}
                        defaultValue={row?.ttl ?? 300}
                      />
                    </div>
                    <Field
                      name="value"
                      label="Valore"
                      pattern=".*\S.*"
                      defaultValue={row?.value}
                      placeholder="203.0.113.42"
                    />
                  </>
                ) : (
                  <>
                    {draft && (
                      <Field
                        name="name"
                        label="Nome"
                        defaultValue={draft.name}
                      />
                    )}
                    <Field
                      name="domain"
                      label="Dominio"
                      pattern="\S+"
                      defaultValue={row?.domain}
                      placeholder="app.example.com"
                    />
                    <Field
                      name="upstream"
                      label="Destinazione"
                      type="url"
                      defaultValue={draft?.upstream ?? row?.upstream}
                      placeholder="http://10.0.0.10:8080"
                    />
                    <label>
                      <input
                        type="checkbox"
                        name="tls"
                        defaultChecked={row?.tls ?? true}
                      />{' '}
                      {demo
                        ? 'TLS · Richiedi certificato tramite Pilot'
                        : 'TLS richiesto · Solo catalogo'}
                    </label>
                    <label>
                      <input
                        type="checkbox"
                        name="websocket"
                        defaultChecked={draft ? true : row?.websocket}
                      />{' '}
                      WebSocket
                    </label>
                  </>
                )}
                {row && (
                  <label>
                    <input
                      type="checkbox"
                      name="enabled"
                      defaultChecked={row.enabled}
                    />{' '}
                    Abilitata
                  </label>
                )}
              </>
            )}
            {error && <Alert tone="danger">{error}</Alert>}
            <footer>
              <Button variant="secondary" onClick={close} disabled={busy}>
                Annulla
              </Button>
              <Button
                variant={mode === 'delete' ? 'danger' : 'primary'}
                type="submit"
                disabled={busy}
              >
                {mode === 'delete'
                  ? 'Elimina'
                  : row
                    ? 'Salva modifiche'
                    : draft
                      ? 'Crea servizio'
                      : 'Crea record'}
              </Button>
            </footer>
          </form>
        )}
      </DialogContent>
    </Dialog>
  )
}
