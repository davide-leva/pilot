// A node name is unique only within its source. Preserve guests even when
// the token cannot see their parent node's metrics.
export function pveNodes(sources) {
  return sources.flatMap(({ id, name, stale, checked_at, resources }) => {
    const groups = new Map()
    for (const r of resources) {
      if (r.template) continue
      if (!groups.has(r.node))
        groups.set(r.node, {
          key: id + ':' + r.node,
          name: r.node,
          origin: name,
          stale,
          checked_at,
          guests: [],
          storage: [],
        })
      const group = groups.get(r.node)
      if (r.type === 'node') group.host = r
      if (r.type === 'qemu' || r.type === 'lxc') group.guests.push(r)
      if (r.type === 'storage') group.storage.push(r)
    }
    return [...groups.values()]
  })
}
