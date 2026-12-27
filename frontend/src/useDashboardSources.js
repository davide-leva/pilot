import { useEffect, useState } from 'react'
import { pveNodes } from './pveMetrics'
import { catalogResources, list, routerStatus, pveSources } from './api'
import { useAgentRows } from './ServerHome'
import { cardSource, dashboardSources } from './dashboardFilters'

// Fetch a detailed inventory only for cards that need it. Keep the last
// snapshot during refresh, and share it between the selector and preview.
function useInventory(data, kind, enabled) {
  const [result, set] = useState(null)
  useEffect(() => {
    if (!enabled) return
    let active = true
    const request =
      kind === 'router'
        ? routerStatus()
        : kind === 'pve'
          ? pveSources().then(pveNodes)
          : kind === 'network'
            ? list('network')
            : catalogResources(kind, true)
    request.then(
      (rows) => {
        if (active) set(rows)
      },
      () => {
        if (active) set(kind === 'router' ? { failed: true } : undefined)
      },
    )
    return () => {
      active = false
    }
  }, [data, kind, enabled])
  return enabled ? result : null
}

export function useDashboardSources(data, cards, layout) {
  const needs = (id) =>
    cards.includes(id) &&
    ((layout.order && layout.editing === id) || !!layout.settings[id])
  const agents = useAgentRows(cards.includes('agents'))
  const network = useInventory(
    data,
    'network',
    cards.some((id) => cardSource[id] === 'network'),
  )
  const pve = useInventory(
    data,
    'pve',
    cards.some((id) => cardSource[id] === 'pve'),
  )
  const router = useInventory(data, 'router', cards.includes('router'))
  const certs = useInventory(
    data,
    'certs',
    cards.includes('expiry') || needs('certs'),
  )
  const records = useInventory(data, 'records', needs('dns'))
  const routes = useInventory(data, 'routes', needs('proxy'))
  return dashboardSources(data, {
    agents: agents.failure && !agents.rows ? undefined : agents.rows,
    agentError: agents.failure,
    pve,
    network,
    router,
    certs,
    records,
    routes,
  })
}
