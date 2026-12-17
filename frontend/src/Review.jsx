import React from 'react'
import { Button, Badge } from '@avel/ui'
import { confirmProvider, deployProject, rejectReview } from './api'

function Changes({ changes }) {
  return changes?.map((change) => (
    <p key={change.field}>
      {change.field} · {change.actual} → <strong>{change.expected}</strong>
    </p>
  ))
}

export function Review({ review, submit, busy, selected }) {
  const { id, scope, resource, preview, state } = review
  const deploy = scope === 'deploy:plan'
  return (
    <article className="panel plan" style={{ overflowWrap: 'anywhere' }}>
      {selected && <strong className="server-note">Piano selezionato</strong>}
      <div className="plan-row">
        <h2>
          {deploy ? 'Deploy' : scope === 'dns:plan' ? 'DNS' : 'Proxy'} ·{' '}
          {resource}
        </h2>
        <Badge>{state === 'planned' ? 'Da confermare' : state}</Badge>
      </div>
      <p>
        Proposto da {review.client} · {id.slice(0, 8)}{' '}
        {review.job_id && ' · Job #' + review.job_id}
      </p>
      {deploy ? (
        <>
          <p>
            {preview.host} · {preview.stack} · Build #{preview.run} ·{' '}
            {preview.sha}
          </p>
          <p>
            {preview.before || 'Prima installazione'} → {preview.target}
          </p>
          {preview.resources?.map((step) => (
            <div key={step.change.kind}>
              <strong>
                {step.change.kind} · {step.change.status}
              </strong>
              <Changes changes={step.change.changes} />
            </div>
          ))}
          <p>
            {preview.irreversible
              ? 'Migrazione irreversibile.'
              : preview.rollback
                ? 'Ripristino subordinato alla disponibilità di una release sana.'
                : 'Ripristino manuale.'}
          </p>
        </>
      ) : (
        <>
          <Changes changes={preview.changes} />
          <p>
            La modifica può interrompere il traffico. Pilot rilegge il provider
            per verificare il risultato.
          </p>
        </>
      )}
      {state === 'planned' && (
        <>
          <p>Scade il {new Date(review.expires_at).toLocaleString('it-IT')}</p>
          <div className="plan-row">
            <Button
              variant="secondary"
              disabled={busy}
              onClick={() => submit(() => rejectReview(id))}
            >
              Rifiuta
            </Button>
            <Button
              disabled={busy}
              onClick={() =>
                submit(() =>
                  deploy
                    ? deployProject(resource, { id })
                    : confirmProvider(id),
                )
              }
            >
              Conferma {deploy ? 'deploy' : 'modifica'}
            </Button>
          </div>
        </>
      )}
    </article>
  )
}
