import { tr } from './i18n.js'
import React, { useState } from 'react'
import { Badge, Button } from '@avel/ui'
import { BookMarked, RefreshCw } from 'lucide-react'
import { projectLink } from './projects'
import { repositoriesOf } from './repositories'

export function Repositories({
  projects,
  index,
  connect,
  disconnect,
  refresh,
  busy,
}) {
  const [query, search] = useState('')
  const rows = repositoriesOf(projects, index).filter((row) =>
    [
      row.repo,
      row.branch,
      ...row.projects.flatMap((p) => [p.name || p.id, p.branch]),
    ]
      .join(' ')
      .toLowerCase()
      .includes(query.trim().toLowerCase()),
  )
  return (
    <div className="repository-index">
      <div className="repository-bar">
        <h2>Repository</h2>
        <input
          type="search"
          className="avel-input"
          value={query}
          aria-label={tr('Search repositories')}
          placeholder={tr('Search repositories, branch or project')}
          onChange={(e) => search(e.target.value)}
        />
        {refresh && (
          <Button
            size="sm"
            variant="ghost"
            aria-label={tr('Update repository')}
            disabled={busy}
            onClick={refresh}
          >
            <RefreshCw />
          </Button>
        )}
      </div>
      {index?.origin === '' && (
        <p>
          {tr(
            'Configure Gitea with URL and token reading to see also available repositories.',
          )}
        </p>
      )}
      {index?.partial && (
        <p>
          {tr('Partial Gitea list. The first')} {index.items.length} repository.
        </p>
      )}
      {busy && <p role="status">{tr('Repository update…')}</p>}
      {!busy && !rows.length && (
        <p>
          {query
            ? tr('No results for this search.')
            : tr('No repositories available.')}
        </p>
      )}
      {rows.map((row) => (
        <div className="repository-row" key={row.repo + '#' + row.repo_id}>
          <div>
            <strong>
              <BookMarked size={16} /> {row.repo.replace(/^https?:\/\//, '')}
            </strong>
            <small>
              {row.repo_id && 'ID ' + row.repo_id}
              {row.private != null &&
                (row.private ? ' ' + tr('· Private') : ' ' + tr('· Public'))}
              {row.branch && ' ' + tr('· Default branch') + ' ' + row.branch}
            </small>
          </div>
          <div className="actions">
            {row.projects.map((p) => (
              <div className="actions" key={p.id}>
                <a className="host-link" href={projectLink(p)}>
                  {[p.name || p.id, p.branch, p.environment]
                    .filter(Boolean)
                    .join(' · ')}
                </a>
                {disconnect && p.scope && (
                  <Button
                    size="sm"
                    variant="secondary"
                    disabled={busy}
                    onClick={() => disconnect(p)}
                  >
                    {tr('Disconnect')}
                  </Button>
                )}
              </div>
            ))}
            {!row.projects.length &&
              (row.repo.startsWith('https://') ? (
                <Button
                  size="sm"
                  variant="secondary"
                  disabled={busy}
                  onClick={() => connect(row)}
                >
                  {index ? tr('Import') : tr('Create a project')}
                </Button>
              ) : (
                <Badge tone="warning">{tr('Requires HTTPS')}</Badge>
              ))}
          </div>
        </div>
      ))}
    </div>
  )
}
