export const day = 86400000
export function observe(previous, services, now) {
  const series = { ...previous }
  for (const s of services) {
    const code =
      s.maintenance || s.enabled === false ? 'unknown' : s.status?.code
    const state =
      code === 'up'
        ? 1
        : ['down', 'error', 'conflict'].includes(code)
          ? 0
          : null
    const items = (series[s.id] || []).filter((p) => p.end >= now - 30 * day)
    const last = items.at(-1)
    if (
      last &&
      last.state === state &&
      now - last.end < 90000 &&
      Math.floor(last.end / 3600000) === Math.floor(now / 3600000)
    ) {
      items[items.length - 1] = { ...last, end: now, count: last.count + 1 }
    } else items.push({ start: now, end: now, count: 1, state })
    series[s.id] = items.slice(-1500)
  }
  return series
}
export function availability(items, from, to) {
  let good = 0,
    total = 0
  for (const p of items || []) {
    if (p.state == null || p.end < from || p.start >= to) continue
    const n =
      p.end === p.start
        ? p.count
        : (p.count * (Math.min(to, p.end) - Math.max(p.start, from))) /
          (p.end - p.start)
    total += n
    good += p.state * n
  }
  return total ? (good * 100) / total : null
}
export function demoSeries(s, now) {
  const result = []
  for (let i = 720; i > 0; i--) {
    const start = now - i * 3600000,
      fail = (i + Number(s.id) * 13) % 167 === 0
    result.push({
      start,
      end: start + 3599000,
      state: 1,
      count: fail ? 54 : 60,
    })
    if (fail)
      result.push({
        start: start + 120000,
        end: start + 420000,
        state: 0,
        count: 6,
      })
  }
  return result
}
