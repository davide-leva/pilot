import { tr, locale } from './i18n.ts'
import ipaddr from 'ipaddr.js'
import { address } from './dockerData.ts'

function parseIP(value) {
  const text = value?.trim()
  if (!text) return
  if (ipaddr.IPv4.isValidFourPartDecimal(text) || ipaddr.IPv6.isValid(text))
    return ipaddr.parse(text)
}

export function parseSubnet(value) {
  const [raw, prefix, ...rest] = value.trim().split('/')
  const ip = parseIP(raw)
  if (
    !ip ||
    rest.length ||
    !/^\d+$/.test(prefix) ||
    Number(prefix) > (ip.kind() === 'ipv4' ? 32 : 128)
  )
    return
  const family = ip.kind() === 'ipv4' ? ipaddr.IPv4 : ipaddr.IPv6
  const network = family.networkAddressFromCIDR(
    ip.toString() + '/' + Number(prefix),
  )
  return {
    cidr: network.toString() + '/' + Number(prefix),
    contains(ip) {
      return ip.kind() === network.kind() && ip.match(network, Number(prefix))
    },
  }
}

export function manualNetwork(
  name: string,
  range: string,
  addresses: Record<string, string>,
) {
  const network = parseSubnet(range)
  if (!network)
    throw Error(tr('Indicates an IPv4 or IPv6 subnet with the CIDR prefix.'))
  const ips = {}
  for (const [id, value] of Object.entries(addresses)) {
    if (!value.trim()) continue
    const ip = parseIP(value)
    if (!ip || !network.contains(ip))
      throw Error(value + (' ' + tr('does not belong to') + ' ') + network.cidr)
    ips[id] = ip.toString()
  }
  return { name: name.trim() || network.cidr, cidr: network.cidr, ips }
}

// Each host has one identity in the inventory and one or more addresses per subnet.
export function networkViews(graph, snapshots = [], manual = []) {
  const networks = new Map()
  const add = (cidr) => {
    const network = parseSubnet(cidr)
    if (!network) return
    if (!networks.has(network.cidr))
      networks.set(network.cidr, {
        ...network,
        name: network.cidr,
        members: new Map(),
      })
    return networks.get(network.cidr)
  }
  const latest = new Map()
  for (const snapshot of snapshots) {
    const key = String(snapshot.node_id)
    const old = latest.get(key)
    if (
      !old ||
      Date.parse(snapshot.collected_at) > Date.parse(old.collected_at)
    )
      latest.set(key, snapshot)
  }
  const entries = graph.nodes.map(({ data }) => {
    const interfaces = latest.get(data.id)?.metrics?.network?.interfaces || []
    const explicit = new Map(),
      plain = []
    const inputs = [
      data.address,
      ...data.envs.map(address),
      ...interfaces.flatMap((i) => i.addrs || []),
    ]
    for (const value of inputs) {
      if (!value) continue
      const ip = parseIP(value.split('/')[0])
      if (
        !ip ||
        ['loopback', 'linkLocal', 'multicast', 'unspecified'].includes(
          ip.range(),
        )
      )
        continue
      if (value.includes('/')) {
        const network = add(value)
        if (network) {
          if (!explicit.has(ip.toString()))
            explicit.set(ip.toString(), new Set())
          explicit.get(ip.toString()).add(network.cidr)
        }
      } else plain.push(ip)
    }
    return { id: data.id, explicit, plain }
  })
  for (const entry of manual) {
    const view = add(entry.cidr)
    if (view) {
      view.name = entry.name
      view.manual = entry
    }
  }
  for (const view of networks.values()) {
    for (const { id, explicit, plain } of entries) {
      const ips = new Set()
      for (const [ip, cidrs] of explicit) if (cidrs.has(view.cidr)) ips.add(ip)
      for (const ip of plain)
        if (!explicit.has(ip.toString()) && view.contains(ip))
          ips.add(ip.toString())
      if (view.manual?.ips[id]) ips.add(view.manual.ips[id])
      if (ips.size) view.members.set(id, [...ips])
    }
  }
  return [...networks.values()].sort((a, b) =>
    a.cidr.localeCompare(b.cidr, locale, { numeric: true }),
  )
}

export function filterGraph(graph, view) {
  if (!view) return graph
  const visible = new Map()
  const nodes = graph.nodes
    .filter((n) => view.members.has(n.id))
    .map((node) => {
      const data = {
        ...node.data,
        address: view.members.get(node.id).join(', '),
        neighbors: new Set(),
      }
      visible.set(node.id, data)
      return { ...node, data }
    })
  const edges = graph.edges.filter((edge) => {
    const a = visible.get(edge.source),
      b = visible.get(edge.target)
    if (!a || !b) return false
    a.neighbors.add(b)
    b.neighbors.add(a)
    return true
  })
  return { nodes, edges }
}

export function configure(entry, values) {
  const network = parseSubnet(entry.cidr)
  const gateway = values.get('gateway')?.trim() || ''
  const ip = parseIP(gateway)
  if (gateway && (!ip || !network.contains(ip)))
    throw Error(tr('Gateway out of the subnet or invalid.'))
  for (const addr of [...Object.values(entry.ips), gateway].filter(Boolean)) {
    const [base, prefix] = entry.cidr.split('/')
    if (
      +prefix < 31 &&
      ipaddr.IPv4.isValid(base) &&
      (addr === base ||
        addr === ipaddr.IPv4.broadcastAddressFromCIDR(entry.cidr).toString())
    )
      throw Error(tr('Non-assignable network or broadcast address'))
  }
  const dns = (values.get('dns') || '')
    .split(',')
    .map((v) => v.trim())
    .filter(Boolean)
    .map((v) => {
      const addr = parseIP(v)
      if (!addr) throw Error(tr('Non- Valid DNS Server'))
      return addr.toString()
    })
    .join(', ')
  return {
    ...entry,
    gateway: ip?.toString() || '',
    dns,
    type: values.get('type'),
    vlan: values.get('vlan'),
    mtu: values.get('mtu'),
  }
}
