import { tr, locale } from './i18n.ts'
import ipaddr from 'ipaddr.js'
import { parseSubnet } from './subnets.ts'

export const categories = {
  physical: tr('Ethernet and Wi-Fi'),
  vpn: tr('VPN and Tunnel'),
  vlan: 'VLAN',
  bond: 'Bond',
  docker: 'Bridge Docker',
  virtual: tr('Virtualization and bridge'),
  veth: 'Veth',
  loopback: 'Loopback',
  other: tr('Other interfaces'),
}
export const defaults = {
  ipv4: true,
  ipv6: false,
  physical: true,
  vpn: true,
  vlan: true,
  bond: true,
  docker: false,
  virtual: false,
  veth: false,
  loopback: false,
  other: false,
  inactive: false,
  overrides: {},
}

export function discoveredPorts(graph, snapshots = [], filters = defaults) {
  const latest = new Map()
  for (const s of snapshots) {
    const id = String(s.node_id)
    if (
      !latest.has(id) ||
      Date.parse(latest.get(id).collected_at) < Date.parse(s.collected_at)
    )
      latest.set(id, s)
  }
  return graph.nodes.flatMap(({ id, label }) =>
    (latest.get(id)?.metrics?.network?.interfaces || []).map((port) => {
      const key = JSON.stringify([id, port.name])
      const detected = port.category || (port.physical ? 'physical' : 'other')
      return {
        ...port,
        key,
        host: id,
        label,
        detected,
        category: filters.overrides[key] || detected,
      }
    }),
  )
}

function visibleIP(raw, filters) {
  if (!ipaddr.isValid(raw)) return
  const ip = ipaddr.parse(raw)
  if (
    !filters[ip.kind()] ||
    ['linkLocal', 'multicast', 'unspecified'].includes(ip.range())
  )
    return
  return ip
}

// The same prefix can belong to unrelated LANs or VPNs. Only explicit
// membership can associate another host with a discovered network.
export function discoveredViews(ports, manual = [], filters = defaults) {
  const views = new Map()
  for (const port of ports) {
    if (
      !filters[port.category] ||
      (!filters.inactive && port.link_up === false)
    )
      continue
    for (const raw of port.addrs || []) {
      const ip = visibleIP(raw.split('/')[0], filters)
      const net = parseSubnet(raw)
      if (!ip || !net) continue
      const tunnel = port.category === 'vpn'
      const key = JSON.stringify([
        port.host,
        port.name,
        tunnel ? ip.kind() : net.cidr,
      ])
      if (!views.has(key)) {
        const routes = (port.routes || []).filter(
          (route) =>
            parseSubnet(route) &&
            ipaddr.parse(route.split('/')[0]).kind() === ip.kind(),
        )
        const name = tunnel ? port.name : net.cidr
        views.set(key, {
          ...net,
          key,
          name,
          port,
          routes,
          tunnel,
          members: new Map(),
          family: ip.kind(),
        })
      }
      const view = views.get(key)
      const ips = view.members.get(port.host) || []
      if (!ips.includes(ip.toString())) ips.push(ip.toString())
      view.members.set(port.host, ips)
    }
  }
  for (const entry of manual) {
    const net = parseSubnet(entry.cidr)
    if (!net || !filters[ipaddr.parse(net.cidr.split('/')[0]).kind()]) continue
    let view = views.get(entry.key)
    if (!entry.key) {
      const matches = [...views.values()].filter((v) => v.cidr === entry.cidr)
      if (matches.length === 1) view = matches[0]
    }
    if (!view) {
      if (entry.source === 'agent') continue
      const key = entry.key || entry.cidr
      view = { ...net, key, members: new Map() }
      views.set(key, view)
    }
    view.name = entry.name
    view.manual = entry
    for (const [id, value] of Object.entries(entry.ips || {})) {
      const ip = visibleIP(value, filters)
      if (ip && net.contains(ip))
        view.members.set(id, [
          ...new Set([...(view.members.get(id) || []), ip.toString()]),
        ])
    }
  }
  const ordered = [...views.values()].sort(
    (a, b) =>
      Number(!!a.tunnel) - Number(!!b.tunnel) ||
      a.name.localeCompare(b.name, locale, { numeric: true }),
  )
  return ordered
}

export function visibleTopology(graph, views) {
  return {
    ...graph,
    nodes: graph.nodes.map((n) => {
      const ips = views.flatMap((v) => v.members.get(n.id) || [])
      const address = ips.includes(n.data.address)
        ? n.data.address
        : ips[0] || ''
      return { ...n, data: { ...n.data, address } }
    }),
  }
}
