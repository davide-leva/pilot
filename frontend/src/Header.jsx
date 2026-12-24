import React, { useEffect, useRef, useState } from 'react'
import { AvelMark, Button } from '@avel/ui'
import {
  Activity,
  Boxes,
  Check,
  ChevronDown,
  Container,
  Download,
  GitBranch,
  GitCompareArrows,
  Globe,
  KeyRound,
  LayoutDashboard,
  Link2,
  LogOut,
  Menu,
  Moon,
  Network,
  ScrollText,
  ShieldCheck,
  Settings,
  Sun,
  Waypoints,
  X,
} from 'lucide-react'
import { demo, lab, standalone, switchMode } from './api'
import { Assistant } from './Assistant'
import './header.css'

const groups = demo
  ? [
      [
        'Infrastruttura',
        [
          ['services', 'Servizi', Boxes],
          ['docker', 'Docker', Container],
          ['network', 'Rete', Network],
        ],
      ],
      [
        'Risorse',
        [
          ['resources/records', 'Record DNS', Globe],
          [
            'resources/routes',
            demo ? 'Proxy e stream' : 'Record proxy',
            Waypoints,
          ],
          ['resources/certs', 'Certificati', ShieldCheck],
          ['reconcile', 'Riconciliazione', GitCompareArrows],
        ],
      ],
      [
        'Operazioni',
        [
          ['monitor', 'Monitoraggio', Activity],
          ['logs', 'Log', ScrollText],
          ['updates', 'Aggiornamenti', Download],
        ],
      ],
      ...(demo
        ? [
            [
              'Deployment',
              [
                ['deployment/projects', 'Progetti', GitBranch],
                ['deployment/secrets', 'Secrets', KeyRound],
              ],
            ],
          ]
        : []),
    ]
  : [
      [
        'Infrastruttura',
        [
          ['services', 'Servizi', Boxes],
          ['docker', 'Docker', Container],
          ['network', 'Rete', Network],
        ],
      ],
      [
        'Risorse',
        [
          ['resources/records', 'Record DNS', Globe],
          ['resources/routes', 'Record proxy', Waypoints],
          ['resources/locations', 'Percorsi', Waypoints],
          ['resources/redirects', 'Redirect', Waypoints],
          ['resources/streams', 'Stream TCP/UDP', Network],
          ['resources/certs', 'Certificati', ShieldCheck],
          ['providers', 'Provider', Link2],
          ['reconcile', 'Riconciliazione', GitCompareArrows],
        ],
      ],
      [
        'Operazioni',
        [
          ['operations', 'Piani e job', Activity],
          ['settings', 'Impostazioni', Settings],
          ['monitor', 'Monitoraggio', Activity],
          ['logs', 'Log', ScrollText],
          ['updates', 'Aggiornamenti', Download],
        ],
      ],
      [
        'Deployment',
        [
          ['deployment/projects', 'Progetti', GitBranch],
          ['deployment/secrets', 'Secrets', KeyRound],
        ],
      ],
    ]
export function Header({
  auth,
  page,
  category,
  tab,
  dark,
  toggleTheme,
  logout,
  inspect,
}) {
  const [open, setOpen] = useState(null)
  const root = useRef(null)
  const active =
    page === 'resources'
      ? page + '/' + category
      : page === 'deployment'
        ? 'deployment/' + (tab === 'secrets' ? 'secrets' : 'projects')
        : page
  const close = () => setOpen(null)
  useEffect(() => {
    if (!open) return
    const outside = (e) => {
      if (!root.current?.contains(e.target)) close()
    }
    const escape = (e) => {
      if (e.key === 'Escape') {
        root.current?.querySelector('button[aria-expanded=true]')?.focus()
        close()
      }
    }
    const media = window.matchMedia('(max-width: 1030px)')
    document.addEventListener('pointerdown', outside)
    document.addEventListener('focusin', outside)
    document.addEventListener('keydown', escape)
    window.addEventListener('hashchange', close)
    media.addEventListener('change', close)
    return () => {
      document.removeEventListener('pointerdown', outside)
      document.removeEventListener('focusin', outside)
      document.removeEventListener('keydown', escape)
      window.removeEventListener('hashchange', close)
      media.removeEventListener('change', close)
    }
  }, [open])
  function link([path, label, Icon]) {
    const current = active === path
    return (
      <a
        key={path}
        className="pilot-link"
        href={'#/' + path}
        onClick={close}
        aria-current={current ? 'page' : undefined}
      >
        <Icon />
        {label}
        {current && <Check className="pilot-check" />}
      </a>
    )
  }
  return (
    <header className="pilot-header">
      <div className="wrap">
        <a
          className="brand"
          href="#/dashboard"
          onClick={close}
          aria-label="Pilot · Panoramica"
        >
          <AvelMark decorative />
          Pilot
        </a>
        {auth && (
          <nav ref={root} aria-label="Navigazione principale">
            <a
              className="pilot-section pilot-home"
              href="#/dashboard"
              onClick={close}
              aria-current={page === 'dashboard' ? 'page' : undefined}
            >
              Panoramica
            </a>
            {groups.map(([label, items], i) => {
              const current = items.some(([path]) => path === active)
              const expanded = open === label
              const id = 'pilot-section-' + i
              return (
                <div key={label} className="pilot-group">
                  <button
                    className="pilot-section"
                    aria-expanded={expanded}
                    aria-controls={expanded ? id : undefined}
                    data-current={current || undefined}
                    onClick={() => setOpen(expanded ? null : label)}
                    onKeyDown={(e) => {
                      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
                        e.preventDefault()
                        setOpen(label)
                        const first = e.key === 'ArrowDown'
                        requestAnimationFrame(() =>
                          document
                            .getElementById(id)
                            ?.querySelector(
                              first ? 'a:first-child' : 'a:last-child',
                            )
                            ?.focus(),
                        )
                      }
                    }}
                  >
                    {label}
                    <ChevronDown />
                  </button>
                  {expanded && (
                    <div
                      className="pilot-menu"
                      id={id}
                      onKeyDown={(e) => {
                        const links = [...e.currentTarget.querySelectorAll('a')]
                        if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
                          e.preventDefault()
                          links[
                            (links.indexOf(e.target) +
                              (e.key === 'ArrowDown' ? 1 : -1) +
                              links.length) %
                              links.length
                          ].focus()
                        }
                      }}
                    >
                      {items.map(link)}
                    </div>
                  )}
                </div>
              )
            })}
            <button
              className="pilot-toggle"
              aria-label={open === 'mobile' ? 'Chiudi menu' : 'Apri menu'}
              aria-expanded={open === 'mobile'}
              aria-controls={open === 'mobile' ? 'pilot-mobile' : undefined}
              onClick={() => setOpen(open === 'mobile' ? null : 'mobile')}
            >
              {open === 'mobile' ? <X /> : <Menu />}
            </button>
            {open === 'mobile' && (
              <div className="pilot-mobile" id="pilot-mobile">
                {link(['dashboard', 'Panoramica', LayoutDashboard])}
                <div className="pilot-links">
                  {groups.map(([label, items]) => (
                    <section key={label}>
                      <h2>{label}</h2>
                      {items.map(link)}
                    </section>
                  ))}
                </div>
              </div>
            )}
          </nav>
        )}
        <div className="account">
          {lab ? (
            <span className="demo">Laboratorio</span>
          ) : standalone ? (
            <span className="demo">Demo locale</span>
          ) : (
            <button
              type="button"
              className="demo"
              onClick={switchMode}
              title={demo ? 'Passa al server reale' : 'Torna alla demo locale'}
              aria-label={
                demo
                  ? 'Demo locale · Passa al server reale'
                  : 'Server reale · Torna alla demo locale'
              }
            >
              {demo ? (
                <>
                  Demo<span> locale</span>
                </>
              ) : (
                <>
                  Server<span> reale</span>
                </>
              )}
            </button>
          )}
          {auth && <Assistant inspect={inspect} />}
          <Button
            variant="ghost"
            aria-label="Cambia tema"
            onClick={toggleTheme}
          >
            {dark ? <Sun /> : <Moon />}
          </Button>
          {auth && !demo && (
            <Button variant="ghost" aria-label="Esci" onClick={logout}>
              <LogOut />
            </Button>
          )}
        </div>
      </div>
    </header>
  )
}
