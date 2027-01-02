export function repositoriesOf(projects, index) {
  const rows = new Map()
  for (const item of index?.items || []) {
    const repo = index.origin + '/' + item.full_name
    rows.set(JSON.stringify([repo, item.id, !!index.gitlab]), {
      gitlab: !!index.gitlab,
      available: true,
      repo,
      repo_id: item.id,
      branch: item.default_branch,
      private: item.private,
      projects: [],
    })
  }
  for (const p of projects) {
    const repo = p.repo.replace(/\.git$/, '')
    const key = JSON.stringify([repo, p.repo_id, !!p.gitlab])
    if (!rows.has(key))
      rows.set(key, {
        gitlab: !!p.gitlab,
        repo,
        repo_id: p.repo_id,
        projects: [],
      })
    rows.get(key).projects.push(p)
  }
  return [...rows.values()].sort((a, b) => a.repo.localeCompare(b.repo))
}
