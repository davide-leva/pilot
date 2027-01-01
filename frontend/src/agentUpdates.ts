type Agent = {
  agent_id?: string
  hostname?: string
  name?: string
  agent_upstream?: string
  capabilities?: string[]
  online?: boolean
  update_status?: string
}

export function canUpdateAgent(host: Agent) {
  return !!(host.agent_id && host.online && host.agent_upstream &&
    host.capabilities?.includes('agent.manual-update.v1') &&
    !['queued', 'checking'].includes(host.update_status))
}

// Keep the exact IDs and repositories shown at confirmation even if the list refreshes.
export function updateTargets(hosts: Agent[]) {
  const seen = new Set<string>()
  return hosts.filter((host) => {
    if (!canUpdateAgent(host) || seen.has(host.agent_id)) return false
    seen.add(host.agent_id)
    return true
  }).map((host) => ({
    id: host.agent_id,
    name: host.hostname || host.name || host.agent_id,
    repo: host.agent_upstream,
  }))
}

export async function queueUpdates(
  targets: ReturnType<typeof updateTargets>,
  send: (id: string, repo: string) => Promise<unknown>,
) {
  const failed: string[] = []
  for (const { id, name, repo } of targets) {
    try {
      await send(id, repo)
    } catch (error) {
      failed.push(error instanceof Error ? name + ' · ' + error.message : name)
    }
  }
  return { queued: targets.length - failed.length, failed }
}
