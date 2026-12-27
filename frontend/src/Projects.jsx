import { tr } from './i18n.js'
import React, { useState } from 'react'
import { Button } from '@avel/ui'
import {
  ArrowLeft,
  Box,
  ChevronRight,
  FileCode2,
  GitBranch,
  KeyRound,
  Plus,
  Server,
} from 'lucide-react'
import { projectLink } from './projects'
import './projects.css'
const short = (sha) => sha?.slice(0, 8) || '—'
export const sections = {
  overview: tr('Summary'),
  files: 'Manifest',
  secrets: 'Secrets',
  history: tr('History [timeline]'),
  settings: tr('Permissions'),
}
export function ProjectIndex({ projects, add, getPlan, badge }) {
  return (
    <div className="project-index">
      <div className="mg-title">
        <h2>
          {tr('Projects ·')} {projects.length}
        </h2>
        <Button onClick={add}>
          <Plus />
          {tr('New project')}
        </Button>
      </div>
      {projects.map((p) => {
        const b = p.builds[0],
          plan = getPlan(p)
        return (
          <article className="project-row" key={p.id}>
            <a className="project-name" href={projectLink(p)}>
              <span className="project-mark">
                <Box />
              </span>
              <div>
                <strong>{p.name}</strong>
                <small>{p.repo.replace(/^https:\/\//, '')}</small>
              </div>
            </a>
            <div>
              <small>
                <Server />
                {tr('Destination')}
              </small>
              {plan.host?.name} / {p.stack}
            </div>
            <div>
              <small>
                <GitBranch />
                {p.branch}
              </small>
              {b ? '#' + b.number + ' · ' + short(b.sha) : tr('No builds')}
            </div>
            <a href={projectLink(p, 'secrets')} className="host-link">
              <KeyRound />
              {plan.refs.length - plan.missing.length}/{plan.refs.length}{' '}
              Secrets
            </a>
            <a href={projectLink(p)} className="project-state">
              {badge(p, plan)}
              <ChevronRight />
            </a>
          </article>
        )
      })}
    </div>
  )
}
export function ProjectNav({ p, tab, badge, host, missing }) {
  return (
    <>
      {' '}
      <a className="host-link" href="#/deployment/projects">
        <ArrowLeft />
        {tr('All projects')}
      </a>
      <div className="mg-title project-head">
        <div className="mg-line">
          <h2>{p.name}</h2>
          {badge}
        </div>
        <div className="mg-line">
          <GitBranch />
          {p.branch}
          <span>·</span>
          <Server />
          {host} / {p.stack}
        </div>
      </div>
      <div className="project-tabs">
        {Object.entries(sections).map(([id, label]) => (
          <a
            key={id}
            href={projectLink(p, id)}
            aria-current={tab === id ? 'page' : undefined}
          >
            {label}
            {id === 'secrets' && missing > 0 ? ' (' + missing + ')' : ''}
          </a>
        ))}
      </div>
    </>
  )
}
export function ManifestTabs({ files }) {
  const [selected, open] = useState('pilot.yml')
  const file = Object.hasOwn(files, selected) ? selected : 'pilot.yml'
  return (
    <div className="project-files">
      <div>
        {Object.keys(files).map((name) => (
          <button
            key={name}
            aria-pressed={name === file}
            onClick={() => open(name)}
          >
            <FileCode2 />
            {name}
          </button>
        ))}
      </div>
      <pre>{files[file]}</pre>
    </div>
  )
}
