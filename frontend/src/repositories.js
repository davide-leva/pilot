export function repositoriesOf(projects, index) {
  const rows = new Map()
  for (const item of index?.items || []) {
    const repo = index.origin + '/' + item.full_name
    rows.set(repo, {
      repo,
      repo_id: item.id,
      branch: item.default_branch,
      private: item.private,
      projects: [],
    })
  }
  for (const p of projects) {
    const repo = p.repo.replace(/\.git$/, '')
    let key = repo
    if (rows.has(key) && rows.get(key).repo_id !== p.repo_id)
      key += '#' + p.repo_id
    if (!rows.has(key))
      rows.set(key, { repo, repo_id: p.repo_id, projects: [] })
    rows.get(key).projects.push(p)
  }
  return [...rows.values()].sort((a, b) => a.repo.localeCompare(b.repo))
}
