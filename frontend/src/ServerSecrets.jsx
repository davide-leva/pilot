import React, { useEffect, useState } from 'react'
import {
  Alert,
  Badge,
  Button,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
} from '@avel/ui'
import {
  KeyRound,
  Plus,
  RefreshCw,
  Copy,
  Link2,
  RotateCw,
  Trash2,
} from 'lucide-react'
import { Picker } from './Picker'
import { secretList, secretTargets, changeSecret } from './api'
import './secrets.css'

const labels = {
  create: 'Nuovo secret',
  rotate: 'Ruota secret',
  bind: 'Associa secret',
  unbind: 'Rimuovi associazione',
  delete: 'Elimina secret',
}
const events = {
  create: 'Creazione',
  rotate: 'Rotazione',
  bind: 'Associazione',
  unbind: 'Rimozione associazione',
  delete: 'Eliminazione',
}
const date = (v) => new Date(v).toLocaleString('it-IT')
const targetName = (b) =>
  [b.hostname + ' #' + b.env_id, b.stack, b.service || 'Intero stack'].join(
    ' · ',
  )
const destination = ({ env_id, stack, service, variable }) => ({
  env_id,
  stack,
  service,
  variable,
})
function choices(rows) {
  const targets = new Map()
  for (const row of rows) {
    for (const service of new Set(['', row.service])) {
      const key = JSON.stringify([row.env_id, row.stack, service])
      targets.set(key, { ...row, service })
    }
  }
  return [...targets.values()]
}

export function SecretEditor({
  action,
  item,
  binding,
  close,
  saved,
  fixedRef,
}) {
  const [targets, setTargets] = useState(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [selected, select] = useState('')
  const writes = action === 'create' || action === 'rotate'
  useEffect(() => {
    if (action !== 'bind') return
    let active = true
    secretTargets()
      .then((rows) => {
        if (active) setTargets(choices(rows))
      })
      .catch((e) => {
        if (active) setError(e.message)
      })
    return () => {
      active = false
    }
  }, [action])
  async function submit(e) {
    e.preventDefault()
    if (busy) return
    const form = e.currentTarget
    if (!form.checkValidity())
      return setError('Verifica i campi richiesti e il formato dei dati.')
    const data = new FormData(form)
    const fields = {}
    if (action === 'create')
      fields.ref =
        fixedRef ||
        'secret://' + data.get('scope').trim() + '/' + data.get('name').trim()
    if (writes) {
      fields.value = data.get('value')
      form.elements.namedItem('value').value = ''
    }
    if (action === 'bind')
      fields.binding = destination({
        ...targets[Number(selected)],
        variable: data.get('variable'),
      })
    if (action === 'unbind') fields.binding = destination(binding)
    setBusy(true)
    setError('')
    try {
      await changeSecret(action, item, fields)
      saved()
    } catch (err) {
      setError(err.message)
      setBusy(false)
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
        <DialogTitle>{labels[action]}</DialogTitle>
        <DialogDescription>
          {action === 'create'
            ? 'Il riferimento è visibile nei manifest. Inserisci dati sensibili solo nel campo Valore.'
            : item.ref + ' · v' + item.version}
        </DialogDescription>
        <form
          noValidate
          onSubmit={submit}
          className="secret-form"
          autoComplete="off"
        >
          {action === 'create' && fixedRef && <code>{fixedRef}</code>}
          {action === 'create' && !fixedRef && (
            <>
              <label>
                Ambito
                <input
                  className="avel-input"
                  required
                  name="scope"
                  maxLength={63}
                  placeholder="studio"
                  pattern="[a-zA-Z0-9_][a-zA-Z0-9_.\-]*"
                />
              </label>
              <label>
                Nome
                <input
                  className="avel-input"
                  required
                  name="name"
                  maxLength={127}
                  placeholder="database"
                  pattern="[a-zA-Z0-9_][a-zA-Z0-9_.\-]*"
                />
              </label>
            </>
          )}
          {action === 'rotate' && (
            <>
              <p>
                La versione precedente verrà sostituita. Le associazioni restano
                valide e i container in esecuzione non cambiano.
              </p>
              {item.bindings.map((b) => (
                <small key={JSON.stringify(b)}>
                  {targetName(b)} · {b.variable}
                </small>
              ))}
            </>
          )}
          {writes && (
            <label>
              {action === 'create' ? 'Valore' : 'Nuovo valore'}
              <input
                className="avel-input"
                required
                name="value"
                type="password"
                autoComplete="new-password"
                maxLength={4096}
              />
            </label>
          )}
          {action === 'bind' && (
            <>
              <p>
                Associa il riferimento a una variabile Compose. Il collegamento
                sarà utilizzabile dai futuri deploy.
              </p>
              {targets?.length ? (
                <>
                  <label>
                    Destinazione
                    <Picker
                      aria-label="Destinazione"
                      value={selected}
                      onValueChange={select}
                      options={targets.map((b, i) => [
                        String(i),
                        targetName(b),
                      ])}
                    />
                  </label>
                  <label>
                    Variabile
                    <input
                      className="avel-input"
                      name="variable"
                      placeholder="DATABASE_URL"
                      required
                      pattern="[A-Z_][A-Z0-9_]*"
                      maxLength={128}
                    />
                  </label>
                </>
              ) : (
                <p>
                  {targets
                    ? 'Nessuno stack disponibile. Controlla l’inventario Docker.'
                    : 'Caricamento destinazioni…'}
                </p>
              )}
            </>
          )}
          {action === 'unbind' && (
            <p>
              Rimuovere il collegamento a {binding.variable} per{' '}
              {targetName(binding)}?
            </p>
          )}
          {action === 'delete' && (
            <p>
              Il valore cifrato sarà eliminato definitivamente. Rimarranno solo
              i metadati di audit.
            </p>
          )}
          {error && <Alert tone="danger">{error}</Alert>}
          <footer>
            <Button
              type="button"
              variant="secondary"
              disabled={busy}
              onClick={close}
            >
              Annulla
            </Button>
            <Button
              type="submit"
              disabled={busy || (action === 'bind' && selected === '')}
            >
              {action === 'create'
                ? 'Salva secret'
                : action === 'rotate'
                  ? 'Conferma rotazione'
                  : labels[action]}
            </Button>
          </footer>
        </form>
      </DialogContent>
    </Dialog>
  )
}

export function ServerSecrets({ embedded = false }) {
  const Wrapper = embedded ? 'div' : 'main'
  const [items, setItems] = useState(null)
  const [version, refresh] = useState(0)
  const [editing, edit] = useState(null)
  const [error, setError] = useState('')
  const [copied, copy] = useState('')
  useEffect(() => {
    let active = true
    setError('')
    secretList()
      .then((rows) => {
        if (active) setItems(rows)
      })
      .catch((e) => {
        if (active) setError(e.message)
      })
    return () => {
      active = false
    }
  }, [version])
  const reload = () => refresh((v) => v + 1)
  async function copyRef(item) {
    try {
      await navigator.clipboard.writeText(item.ref)
      copy(item.id)
    } catch {
      setError('Copia il riferimento selezionando il testo.')
    }
  }
  return (
    <Wrapper className={embedded ? 'secret-page' : 'wrap secret-page'}>
      <div className="heading">
        <div>
          {embedded ? <h2>Secrets</h2> : <h1>Secrets</h1>}
          <p>
            Valori cifrati sul server. Dopo il salvataggio puoi consultare solo
            i riferimenti.
          </p>
        </div>
        <div className="actions">
          <Button
            variant="secondary"
            aria-label="Aggiorna elenco"
            onClick={reload}
          >
            <RefreshCw />
          </Button>
          <Button onClick={() => edit({ action: 'create' })}>
            <Plus />
            Nuovo secret
          </Button>
        </div>
      </div>
      {error && <Alert tone="danger">{error}</Alert>}
      {!items && !error && <p>Caricamento…</p>}
      {items?.length === 0 && (
        <section className="panel secret-card">
          <h2>
            <KeyRound />
            Nessun secret
          </h2>
          <p>
            Crea un riferimento come <code>secret://studio/database</code> e
            associalo a uno stack o a un servizio Compose.
          </p>
        </section>
      )}
      {items?.map((item) => (
        <article key={item.id} className="panel secret-card">
          <div className="mg-title">
            <h2>
              <KeyRound />
              <code>{item.ref}</code>
              <Badge tone="neutral">v{item.version}</Badge>
            </h2>
            <Button variant="ghost" onClick={() => copyRef(item)}>
              <Copy />
              {copied === item.id ? 'Copiato' : 'Copia riferimento'}
            </Button>
          </div>
          <strong>
            Associazioni ·{' '}
            {item.bindings.length + (item.providers?.length || 0)}
          </strong>
          {item.providers?.map((kind) => (
            <a key={kind} href="#/providers" className="host-link">
              {kind === 'npm' ? 'Nginx Proxy Manager' : 'Cloudflare'} · Gestisci
              provider
            </a>
          ))}
          {item.bindings.map((b) => (
            <div className="secret-binding" key={JSON.stringify(b)}>
              <span>
                {targetName(b)} · <code>{b.variable}</code>
              </span>
              <Button
                variant="ghost"
                onClick={() => edit({ action: 'unbind', item, binding: b })}
              >
                Scollega
              </Button>
            </div>
          ))}
          <details>
            <summary>Cronologia</summary>
            {item.events.map((ev, i) => (
              <p key={i}>
                {events[ev.action]} · v{ev.version} · {ev.username} ·{' '}
                {date(ev.occurred_at)}
              </p>
            ))}
          </details>
          <div className="mg-buttons">
            <Button
              variant="ghost"
              disabled={!!item.bindings.length || !!item.providers?.length}
              title={
                item.bindings.length || item.providers?.length
                  ? 'Scollega prima tutte le destinazioni'
                  : 'Elimina secret'
              }
              onClick={() => edit({ action: 'delete', item })}
            >
              <Trash2 />
              Elimina
            </Button>
            <Button
              variant="secondary"
              onClick={() => edit({ action: 'bind', item })}
            >
              <Link2 />
              Associa
            </Button>
            <Button
              variant="secondary"
              onClick={() => edit({ action: 'rotate', item })}
            >
              <RotateCw />
              Ruota
            </Button>
          </div>
        </article>
      ))}
      {editing && (
        <SecretEditor
          {...editing}
          close={() => edit(null)}
          saved={() => {
            edit(null)
            reload()
          }}
        />
      )}
    </Wrapper>
  )
}
