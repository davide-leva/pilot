function traffic(current, previous, selected) {
  if (!previous || current.agent_id !== previous.agent_id) return {}
  const seconds = (current.time - previous.time) / 1000
  if (
    seconds <= 0 ||
    seconds > Math.max(60, (current.interval_seconds || 0) * 3)
  )
    return {}
  const net = current.metrics?.network
  const physical = new Set(
    net?.interfaces?.filter((i) => i.physical).map((i) => i.name),
  )
  const old = new Map(previous.metrics?.network?.io?.map((i) => [i.name, i]))
  let rx = 0,
    tx = 0,
    count = 0
  for (const port of net?.io || []) {
    if (selected ? port.name !== selected : !physical.has(port.name)) continue
    const baseline = old.get(port.name)
    const received = port.bytes_recv - baseline?.bytes_recv,
      sent = port.bytes_sent - baseline?.bytes_sent
    if (
      !Number.isFinite(received) ||
      !Number.isFinite(sent) ||
      received < 0 ||
      sent < 0
    )
      continue
    rx += received
    tx += sent
    count++
  }
  return count
    ? { down: (rx * 8) / seconds / 1e6, up: (tx * 8) / seconds / 1e6 }
    : {}
}
export function samples(history, nodeId, selected) {
  const byTime = new Map()
  for (const snapshot of history) {
    const time = Date.parse(snapshot.collected_at)
    if (
      !Number.isFinite(time) ||
      !snapshot.metrics ||
      (snapshot.node_id && String(snapshot.node_id) !== String(nodeId))
    )
      continue
    byTime.set(time, { ...snapshot, time })
  }
  const sorted = [...byTime.values()].sort((a, b) => a.time - b.time)
  return sorted.map((s, i) => {
    const { cpu, memory, disk } = s.metrics
    const files = disk?.filesystems || []
    const volume = files.find((f) => f.mountpoint === '/') || files[0]
    return {
      ...s,
      cpu: cpu?.usage_percent,
      ram: memory?.used_percent,
      disk: volume?.used_percent,
      volume,
      ...traffic(s, sorted[i - 1], selected),
    }
  })
}

export function uptime(seconds) {
  if (!Number.isFinite(seconds) || seconds < 0) return '—'
  const days = Math.floor(seconds / 86400),
    hours = Math.floor(seconds / 3600) % 24,
    minutes = Math.floor(seconds / 60) % 60
  return days ? days + ' g ' + hours + ' h' : hours + ' h ' + minutes + ' min'
}
