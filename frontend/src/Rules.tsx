import { serverText, tr } from './i18n.ts'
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
    set({
      ...draft,
      ...next,
    })
    tell('')
    ask(false)
  }
  const change = (i, next) =>
    patch({
      conditions: draft.conditions.map((c, j) =>
        i === j
          ? {
              ...c,
              ...next,
            }
          : c,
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
      return tell(tr('Check the name, thresholds and duration of the rule.'))
    if (!draft.name.trim()) return tell(tr('Enter the rule name.'))
    const rule = {
      duration: 0,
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
    tell(tr('Saved rule'))
    ask(false)
  }
  return (
    <div className="rules-layout">
      {pending && (
        <Confirm
          title={tr('Discard the changes?')}
          description={tr('Changes not saved to the rule will be lost.')}
          action={tr('No changes')}
          close={() => discard(null)}
          run={() => openRule(pending)}
        />
      )}
      <aside className="panel rule-list">
        <div className="rule-heading">
          <h2>
            {tr('Rules')} <small>{rules.length}</small>
          </h2>
          <Button onClick={() => select(blank())}>
            <Plus />
            {tr('New rule')}
          </Button>
        </div>
        {rules.map((r) => {
          const Icon = icons[r.group],
            n = Object.values<{ active: boolean }>(states[r.id] || {}).filter(
              (x) => x.active,
            ).length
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
                  {groups[r.group]} · {serverText(r.severity)}
                </small>
              </span>
              {n ? (
                <Badge tone="warning">{n}</Badge>
              ) : (
                <i
                  className={r.enabled ? 'on' : ''}
                  title={r.enabled ? tr('Active [feminine]') : tr('Paused')}
                />
              )}
              <ChevronRight />
            </button>
          )
        })}
        <p>
          {tr(
            'The numbers indicate open alarms. The server evaluates the rules even in closed browsers.',
          )}
        </p>
      </aside>
      <form noValidate className="panel rule-form" onSubmit={submit}>
        <div className="rule-heading">
          <h2>{original ? tr('Edit rule') : tr('New rule')}</h2>
          <div className="line">
            <small>
              {draft.enabled ? tr('Active [feminine]') : tr('Paused')}
            </small>
            <Toggle
              value={draft.enabled}
              label={tr('Active rule')}
              change={(enabled) =>
                patch({
                  enabled,
                })
              }
            />
          </div>
        </div>
        <div className="rule-body">
          <label>
            {tr('Rule name')}
            <input
              required
              maxLength={90}
              className="avel-input"
              value={draft.name}
              onChange={(e) =>
                patch({
                  name: e.target.value,
                })
              }
              placeholder={tr('E.g. High memory in production')}
            />
          </label>
          <h3>
            <Radio />
            {tr('Resource')}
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
            label={tr('Specific resource')}
            value={draft.target}
            change={(target) =>
              patch({
                target,
              })
            }
            options={{
              ...Object.fromEntries(targets.map((r) => [r.id, r.name])),
              ...(draft.target && !targets.some((r) => r.id === draft.target)
                ? {
                    [draft.target]: tr('Resource not available'),
                  }
                : {}),
              '': tr('All Group Resources'),
            }}
          />
          <div className="rule-heading">
            <h3>
              <SlidersHorizontal />
              {tr('Conditions')}
            </h3>
            {draft.conditions.length > 1 && (
              <Select
                label={tr('Combination')}
                value={draft.join}
                change={(join) =>
                  patch({
                    join,
                  })
                }
                options={{
                  all: tr('All true'),
                  any: tr('At least one true'),
                }}
              />
            )}
          </div>
          {draft.conditions.map((c, i) => {
            const [, options, initial] = fields[draft.group][c.key]
            return (
              <div key={`${draft.group}-${c.key}-${i}`} className="clause">
                <Select
                  label={tr('Metric') + ' ' + (i + 1)}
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
                  label={tr('Operator') + ' ' + (i + 1)}
                  options={
                    initial == null
                      ? {
                          eq: tr('is'),
                          ne: tr('is not'),
                        }
                      : operators
                  }
                  value={c.op}
                  change={(op) =>
                    change(i, {
                      op,
                    })
                  }
                />
                {initial == null ? (
                  <Select
                    label={tr('Value') + ' ' + (i + 1)}
                    options={
                      c.key === 'status'
                        ? Object.fromEntries(
                            Object.entries(options).filter(
                              ([k]) => k !== 'conflict',
                            ),
                          )
                        : options
                    }
                    value={c.value}
                    change={(value) =>
                      change(i, {
                        value,
                      })
                    }
                  />
                ) : (
                  <div className="rule-number">
                    <input
                      aria-label={tr('Threshold') + ' ' + (i + 1)}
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
                    aria-label={tr('Remove condition') + ' ' + (i + 1)}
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
            {tr('Add condition')}
          </button>
          <label>
            {tr('Minimum duration in seconds')}
            <input
              type="number"
              className="avel-input"
              min="0"
              max="86400"
              required
              value={draft.duration ?? 0}
              onChange={(e) =>
                patch({
                  duration: e.target.value === '' ? '' : Number(e.target.value),
                })
              }
            />
            <small>
              {tr(
                'Zero to warn the first sample. A missing reading interrupts the count.',
              )}
            </small>
          </label>
          <h3>
            <Bell />
            {tr('Notification')}
          </h3>
          <div className="rule-pair">
            <label>
              {tr('Severity')}
              <Select
                label={tr('Severity')}
                options={{
                  Bassa: tr('Low'),
                  Media: tr('Medium'),
                  Alta: tr('High'),
                  Critica: tr('Critical'),
                }}
                value={draft.severity}
                change={(severity) =>
                  patch({
                    severity,
                  })
                }
              />
            </label>
            <label>
              {tr('Channel')}
              <Select
                label={tr('Channel')}
                options={{
                  Pannello: tr('Panel'),
                  ...(gotify || draft.channel === 'Gotify'
                    ? {
                        Gotify: 'Gotify',
                      }
                    : {}),
                  ...(webhook || draft.channel === 'Webhook'
                    ? {
                        Webhook: 'Webhook',
                      }
                    : {}),
                  ...(telegram || draft.channel === 'Telegram'
                    ? {
                        Telegram: 'Telegram',
                      }
                    : {}),
                }}
                value={draft.channel}
                change={(channel) =>
                  patch({
                    channel,
                  })
                }
              />
            </label>
          </div>
          <div className="rule-preview">
            <span className="rule-icon">
              <Bell />
            </span>
            <div>
              <b>{tr('Preview of the notification')}</b>
              <p>
                {notificationPreview(draft)
                  .split(/(\{(?:service|host|container|domain|rule)\})/)
                  .map((text, index) =>
                    index % 2 ? <code key={index}>{text}</code> : text,
                  )}
              </p>
              {!telegram && !webhook && !gotify && (
                <small>
                  {tr(
                    'No external channel configured. Alerts remain in the panel.',
                  )}
                </small>
              )}
            </div>
          </div>
        </div>
        {message && (
          <Alert tone={message === tr('Saved rule') ? 'success' : 'warning'}>
            {message}
          </Alert>
        )}
        <footer>
          {original && (
            <>
              <Button
                variant="ghost"
                type="button"
                aria-label={tr('Duplicate rule')}
                title={tr('Duplicate rule')}
                onClick={() => {
                  patch({
                    id: '',
                    name: (draft.name + (' ' + tr('· copy'))).slice(0, 90),
                  })
                }}
              >
                <Copy />
              </Button>
              <Button
                variant="ghost"
                type="button"
                aria-label={tr('Delete rule')}
                title={tr('Delete rule')}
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
                {tr('Cancel')}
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
                {tr('Confirm deletion')}
              </Button>
            </>
          ) : (
            <Button type="submit">
              <Check />
              {tr('Save rule')}
            </Button>
          )}
        </footer>
      </form>
    </div>
  )
}
