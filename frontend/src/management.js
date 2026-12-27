export function sharedNetworks(host) {
  const groups = new Map()
  for (const c of host.containers) {
    const match = /^(service|container):(.+)$/.exec(c.network_mode)
    if (!match) continue
    const [, mode, ref] = match
    const owners = host.containers.filter((o) =>
      mode === 'service'
        ? o.labels?.['com.docker.compose.project'] ===
            c.labels?.['com.docker.compose.project'] &&
          o.labels?.['com.docker.compose.service'] === ref
        : o.id.startsWith(ref) || o.names?.includes('/' + ref),
    )
    const owner = owners.length === 1 ? owners[0] : null
    const key = owner?.id || c.id
    if (!groups.has(key))
      groups.set(key, {
        host,
        owner,
        ref,
        members: [],
      })
    groups.get(key).members.push(c)
  }
  return [...groups.values()]
}
export function dependencies(stack) {
  return sharedNetworks(stack.host).filter(
    (g) =>
      stack.containers.includes(g.owner) ||
      g.members.some((c) => stack.containers.includes(c)),
  )
}
