import { useInvaders } from './useInvaders'
import { tr } from './i18n.ts'
import { QuickTools } from './QuickTools'
import React, { useEffect, useRef, useState } from 'react'
import { AvelMark, Button } from '@avel/ui'
import {
  Activity,
  Boxes,
  Check,
  ChevronDown,
  Container,
  Download,
  FlaskConical,
  GitBranch,
  GitCompareArrows,
  Globe,
  LayoutDashboard,
  LogOut,
  Menu,
  Moon,
  Network,
  ScrollText,
  Server,
  ShieldCheck,
  Settings,
  Sun,
  Waypoints,
  X,
} from 'lucide-react'
import { Assistant } from './Assistant'
import { resourceGroup } from './resources'
import './header.css'
type MenuLink = [
  path: string,
  label: string,
  icon: import('lucide-react').LucideIcon,
]
const groups: [string, MenuLink[]][] = [
  [
    tr('Infrastructure'),
    [
      ['services', tr('Services'), Boxes],
      ['docker', 'Docker', Container],
      ['pve', 'Proxmox VE', Server],
      ['network', tr('Network'), Network],
    ],
  ],
  [
    tr('Resources'),
    [
      ['resources/records', tr('DNS records'), Globe],
      ['resources/routes', 'Proxy', Waypoints],
      ['resources/certs', tr('Certificates'), ShieldCheck],
      ['reconcile', tr('Reconciliation'), GitCompareArrows],
    ],
  ],
  [
    tr('Operations'),
    [
      ['operations', tr('Activity'), Activity],
      ['monitor', tr('Monitoring'), Activity],
      ['logs', tr('Log'), ScrollText],
      ['updates', tr('Updates'), Download],
    ],
  ],
]
export function Header({ auth, page, category, dark, toggleTheme, logout }) {
  // Easter egg: only the authenticated dashboard can unlock the lazy-loaded game.
  const brand = useInvaders(!!auth && page === 'dashboard')
  const [open, setOpen] = useState(null)
  const root = useRef(null)
  const active =
    page === 'resources'
      ? page + '/' + resourceGroup(category)
      : page === 'deployment'
        ? 'deployment/projects'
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
  function link([path, label, Icon]: MenuLink) {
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
          ref={brand}
          className="brand"
          href="#/dashboard"
          onClick={close}
          aria-label={tr('Pilot · Overview')}
        >
          <AvelMark decorative />
          Pilot
        </a>
        {auth && (
          <nav ref={root} aria-label={tr('Main navigation')}>
            <a
              className="pilot-section"
              href="#/dashboard"
              onClick={close}
              aria-current={page === 'dashboard' ? 'page' : undefined}
            >
              {tr('Overview')}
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
                            ?.querySelector<HTMLAnchorElement>(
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
                            (links.findIndex((link) => link === e.target) +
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
            <a
              className="pilot-section"
              href="#/deployment/projects"
              onClick={close}
              aria-current={page === 'deployment' ? 'page' : undefined}
            >
              {tr('Deployment')}
            </a>
            <button
              className="pilot-toggle"
              aria-label={
                open === 'mobile' ? tr('Close menu') : tr('Open menu')
              }
              aria-expanded={open === 'mobile'}
              aria-controls={open === 'mobile' ? 'pilot-mobile' : undefined}
              onClick={() => setOpen(open === 'mobile' ? null : 'mobile')}
            >
              {open === 'mobile' ? <X /> : <Menu />}
            </button>
            {open === 'mobile' && (
              <div className="pilot-mobile" id="pilot-mobile">
                {link(['dashboard', tr('Overview'), LayoutDashboard])}
                {link(['deployment/projects', tr('Deployment'), GitBranch])}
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
          {__PILOT_VERSION__ ? (
            <span
              className="pilot-version"
              title={tr('Pilot version') + ' ' + __PILOT_VERSION__}
            >
              {__PILOT_VERSION__}
            </span>
          ) : (
            <span
              className="pilot-version dev"
              title={tr('Development version')}
            >
              <FlaskConical aria-hidden="true" /> DEV
            </span>
          )}
          {auth && <QuickTools groups={groups} />}
          {auth && <Assistant />}
          {auth && (
            <a
              className="pilot-settings"
              href="#/settings"
              title={tr('Settings')}
              aria-label={tr('Settings')}
              aria-current={active === 'settings' ? 'page' : undefined}
              onClick={close}
            >
              <Settings />
            </a>
          )}
          <Button
            variant="ghost"
            aria-label={tr('Toggle theme')}
            onClick={toggleTheme}
          >
            {dark ? <Sun /> : <Moon />}
          </Button>
          {auth && (
            <Button
              variant="ghost"
              aria-label={tr('Sign out')}
              onClick={logout}
            >
              <LogOut />
            </Button>
          )}
        </div>
      </div>
    </header>
  )
}
