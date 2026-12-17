import { Confirm } from './Overview'
import { Picker } from './Picker'
import React, { useState } from 'react'
import { Button, Badge, Alert } from '@avel/ui'
import {
  Bell,
  Plus,
  Copy,
  Trash2,
  Server,
  Globe,
  Container,
  ShieldCheck,
  Check,
  X,
  SlidersHorizontal,
  Radio,
  ChevronRight,
} from 'lucide-react'
import {
  groups,
  fields,
  operators,
  blank,
  condition,
  notificationPreview,
  matches,
} from './rules'
const icons = {
  service: Globe,
  host: Server,
  container: Container,
  cert: ShieldCheck,
}
function Select({ label, options, value, change }) {
  return (
    <Picker
      aria-label={label}
      value={value}
      onValueChange={change}
      options={Object.entries(options)}
    />
  )
}
function Toggle({ value, change, label }) {
  return (
    <button
      type="button"
      className="rule-toggle"
      role="switch"
      aria-label={label}
      aria-checked={value}
      onClick={() => change(!value)}
    >
      <i />
    </button>
  )
}
export function Rules({
  rules,
  save,
  resources,
  server = false,
  telegram = false,
  gotify = false,
  webhook = false,
  states = {},
}) {
  const [draft, set] = useState(() => rules[0] || blank()),
    [message, tell] = useState(''),
    [remove, ask] = useState(false)
  const [pending, discard] = useState(null)
  const original = rules.find((r) => r.id === draft.id)
  const targets = resources[draft.group]
  const patch = (next) => {
    set({ ...draft, ...next })
    tell('')
    ask(false)
  }
  const change = (i, next) =>
    patch({
      conditions: draft.conditions.map((c, j) =>
        i === j ? { ...c, ...next } : c,
      ),
    })
  function select(rule) {
    // PostgreSQL jsonb can reorder properties after a refresh.
    const normalize = (value) =>
      JSON.stringify(value, (_, v) =>
        v && typeof v === 'object' && !Array.isArray(v)
          ? Object.fromEntries(
              Object.entries(v).sort(([a], [b]) => a.localeCompare(b)),
            )
          : v,
      )
    if (normalize(draft) !== normalize(original ?? blank()))
      return discard(rule)
    openRule(rule)
  }
  function openRule(rule) {
    set(rule)
    tell('')
    ask(false)
  }
  async function submit(e) {
    e.preventDefault()
    if (!e.currentTarget.checkValidity())
      return tell('Verifica il nome, le soglie e la durata della regola.')
    if (!draft.name.trim()) return tell('Inserisci il nome della regola.')
    const rule = {
      ...(server ? { duration: 0 } : {}),
      ...draft,
      name: draft.name.trim(),
      id: draft.id || crypto.getRandomValues(new Uint32Array(4)).join('-'),
    }
    try {
      await save(
        original
          ? rules.map((r) => (r.id === draft.id ? rule : r))
          : [rule, ...rules],
      )
    } catch (error) {
      tell(error.message)
      return
    }
    set(rule)
    tell('Regola salvata')
    ask(false)
  }
  return (
    <div className="rules-layout">
      {pending && (
        <Confirm
          title="Scartare le modifiche?"
          description="Le modifiche non salvate alla regola andranno perse."
          action="Scarta modifiche"
          close={() => discard(null)}
          run={() => openRule(pending)}
        />
      )}
      <aside className="panel rule-list">
        <div className="rule-heading">
          <h2>
            Regole <small>{rules.length}</small>
          </h2>
          <Button onClick={() => select(blank())}>
            <Plus />
            Nuova regola
          </Button>
        </div>
        {rules.map((r) => {
          const Icon = icons[r.group],
            n = server
              ? Object.values(states[r.id] || {}).filter((x) => x.active).length
              : r.enabled
                ? matches(r, resources).length
                : 0
          return (
            <button
              key={r.id}
              className={'rule-item ' + r.group}
              aria-pressed={draft.id === r.id}
              onClick={() => select(r)}
            >
              <span className="rule-icon">
                <Icon />
              </span>
              <span>
                <b>{r.name}</b>
                <small>
                  {groups[r.group]} · {r.severity}
                </small>
              </span>
              {n ? (
                <Badge tone="warning">{n}</Badge>
              ) : (
                <i
                  className={r.enabled ? 'on' : ''}
                  title={r.enabled ? 'Attiva' : 'In pausa'}
                />
              )}
              <ChevronRight />
            </button>
          )
        })}
        <p>
          {server
            ? 'I numeri indicano gli allarmi aperti. Il server valuta le regole anche a browser chiuso.'
            : 'I numeri indicano quante risorse soddisfano ogni regola attiva. Le verifiche avvengono con Monitoraggio aperto.'}
        </p>
      </aside>
      <form noValidate className="panel rule-form" onSubmit={submit}>
        <div className="rule-heading">
          <h2>{original ? 'Modifica regola' : 'Nuova regola'}</h2>
          <div className="line">
            <small>{draft.enabled ? 'Attiva' : 'In pausa'}</small>
            <Toggle
              value={draft.enabled}
              label="Regola attiva"
              change={(enabled) => patch({ enabled })}
            />
          </div>
        </div>
        <div className="rule-body">
          <label>
            Nome della regola
            <input
              required
              maxLength={90}
              className="avel-input"
              value={draft.name}
              onChange={(e) => patch({ name: e.target.value })}
              placeholder="Es. Memoria elevata in produzione"
            />
          </label>
          <h3>
            <Radio />
            Risorsa
          </h3>
          <div className="rule-types">
            {Object.entries(groups).map(([key, title]) => {
              const Icon = icons[key]
              return (
                <button
                  key={key}
                  type="button"
                  aria-pressed={draft.group === key}
                  onClick={() => {
                    if (key !== draft.group)
                      patch({
                        group: key,
                        target: '',
                        conditions: [condition(key)],
                      })
                  }}
                >
                  <Icon />
                  {title}
                </button>
              )
            })}
          </div>
          <Select
            label="Risorsa specifica"
            value={draft.target}
            change={(target) => patch({ target })}
            options={{
              ...Object.fromEntries(targets.map((r) => [r.id, r.name])),
              ...(draft.target && !targets.some((r) => r.id === draft.target)
                ? { [draft.target]: 'Risorsa non disponibile' }
                : {}),
              '': 'Tutte le risorse del gruppo',
            }}
          />
          <div className="rule-heading">
            <h3>
              <SlidersHorizontal />
              Condizioni
            </h3>
            {draft.conditions.length > 1 && (
              <Select
                label="Combinazione"
                value={draft.join}
                change={(join) => patch({ join })}
                options={{ all: 'Tutte vere', any: 'Almeno una vera' }}
              />
            )}
          </div>
          {draft.conditions.map((c, i) => {
            const [, options, initial] = fields[draft.group][c.key]
            return (
              <div key={`${draft.group}-${c.key}-${i}`} className="clause">
                <Select
                  label={'Metrica ' + (i + 1)}
                  options={Object.fromEntries(
                    Object.entries(fields[draft.group]).map(([k, v]) => [
                      k,
                      v[0],
                    ]),
                  )}
                  value={c.key}
                  change={(key) => change(i, condition(draft.group, key))}
                />
                <Select
                  label={'Operatore ' + (i + 1)}
                  options={
                    initial == null ? { eq: 'è', ne: 'non è' } : operators
                  }
                  value={c.op}
                  change={(op) => change(i, { op })}
                />
                {initial == null ? (
                  <Select
                    label={'Valore ' + (i + 1)}
                    options={
                      server && c.key === 'status'
                        ? Object.fromEntries(
                            Object.entries(options).filter(
                              ([k]) => k !== 'conflict',
                            ),
                          )
                        : options
                    }
                    value={c.value}
                    change={(value) => change(i, { value })}
                  />
                ) : (
                  <div className="rule-number">
                    <input
                      aria-label={'Soglia ' + (i + 1)}
                      className="avel-input"
                      type="number"
                      step="any"
                      min={c.key === 'expiry' ? undefined : 0}
                      max={
                        options === '%' && draft.group === 'host'
                          ? 100
                          : undefined
                      }
                      required
                      value={c.value}
                      onChange={(e) =>
                        change(i, {
                          value:
                            e.target.value === '' ? '' : Number(e.target.value),
                        })
                      }
                    />
                    <small>{options}</small>
                  </div>
                )}
                {draft.conditions.length > 1 && (
                  <button
                    type="button"
                    aria-label={'Rimuovi condizione ' + (i + 1)}
                    onClick={() =>
                      patch({
                        conditions: draft.conditions.filter((_, j) => i !== j),
                      })
                    }
                  >
                    <X />
                  </button>
                )}
              </div>
            )
          })}
          <button
            type="button"
            className="host-link"
            onClick={() =>
              patch({
                conditions: [...draft.conditions, condition(draft.group)],
              })
            }
          >
            <Plus />
            Aggiungi condizione
          </button>
          {server && (
            <label>
              Durata minima in secondi
              <input
                type="number"
                className="avel-input"
                min="0"
                max="86400"
                required
                value={draft.duration ?? 0}
                onChange={(e) =>
                  patch({
                    duration:
                      e.target.value === '' ? '' : Number(e.target.value),
                  })
                }
              />
              <small>
                Zero per avvisare al primo campione. Una lettura mancante
                interrompe il conteggio.
              </small>
            </label>
          )}
          <h3>
            <Bell />
            Notifica
          </h3>
          <div className="rule-pair">
            <label>
              Gravità
              <Select
                label="Gravità"
                options={{
                  Bassa: 'Bassa',
                  Media: 'Media',
                  Alta: 'Alta',
                  Critica: 'Critica',
                }}
                value={draft.severity}
                change={(severity) => patch({ severity })}
              />
            </label>
            <label>
              Canale
              <Select
                label="Canale"
                options={
                  server
                    ? {
                        Pannello: 'Pannello',
                        ...(gotify || draft.channel === 'Gotify'
                          ? { Gotify: 'Gotify' }
                          : {}),
                        ...(webhook || draft.channel === 'Webhook'
                          ? { Webhook: 'Webhook' }
                          : {}),
                        ...(telegram || draft.channel === 'Telegram'
                          ? { Telegram: 'Telegram' }
                          : {}),
                      }
                    : {
                        Pannello: 'Pannello',
                        Telegram: 'Telegram · demo',
                        Gotify: 'Gotify · demo',
                        Webhook: 'Webhook · demo',
                      }
                }
                value={draft.channel}
                change={(channel) => patch({ channel })}
              />
            </label>
          </div>
          <div className="rule-preview">
            <span className="rule-icon">
              <Bell />
            </span>
            <div>
              <b>Anteprima della notifica</b>
              <p>
                {notificationPreview(draft)
                  .split(/(\{(?:service|host|container|domain|rule)\})/)
                  .map((text, index) =>
                    index % 2 ? <code key={index}>{text}</code> : text,
                  )}
              </p>
              {server && !telegram && !webhook && !gotify && (
                <small>
                  Nessun canale esterno configurato. Gli avvisi restano nel
                  pannello.
                </small>
              )}
              {!server && draft.channel !== 'Pannello' && (
                <small>Invio simulato, nessun messaggio esterno.</small>
              )}
            </div>
          </div>
        </div>
        {message && (
          <Alert tone={message === 'Regola salvata' ? 'success' : 'warning'}>
            {message}
          </Alert>
        )}
        <footer>
          {original && (
            <>
              <Button
                variant="ghost"
                type="button"
                aria-label="Duplica regola"
                title="Duplica regola"
                onClick={() => {
                  patch({
                    id: '',
                    name: (draft.name + ' · copia').slice(0, 90),
                  })
                }}
              >
                <Copy />
              </Button>
              <Button
                variant="ghost"
                type="button"
                aria-label="Elimina regola"
                title="Elimina regola"
                onClick={() => ask(!remove)}
              >
                <Trash2 />
              </Button>
            </>
          )}
          {remove ? (
            <>
              <Button
                variant="secondary"
                type="button"
                onClick={() => ask(false)}
              >
                Annulla
              </Button>
              <Button
                type="button"
                onClick={async () => {
                  const next = rules.filter((r) => r.id !== draft.id)
                  try {
                    await save(next)
                  } catch (error) {
                    tell(error.message)
                    return
                  }
                  set(next[0] || blank())
                  ask(false)
                  tell('')
                }}
              >
                Conferma eliminazione
              </Button>
            </>
          ) : (
            <Button type="submit">
              <Check />
              Salva regola
            </Button>
          )}
        </footer>
      </form>
    </div>
  )
}
