// Service writes need the service-specific endpoint and a separate permission.
export function applicableChanges(reports, includeServices: boolean) {
  return reports.flatMap((p) =>
    p.ready && p.writable
      ? p.items
          .filter((row) =>
            row.status === 'changed' && row.kind !== 'certs' &&
            (row.service || row.service_id
              ? includeServices && p.service_writable && row.service_id > 0
              : true),
          )
          .map((row) => ({ row, revision: p.revision, provider: p.kind }))
      : [],
  )
}

// After a verified write the next plan on that provider needs its new revision.
export async function applyBatch(plans, comparison, planProvider, confirmProvider, verified, messages) {
  for (const plan of plans) {
    if (Date.parse(plan.expires_at) <= Date.now()) throw Error(messages.expired)
    const row = plan.comparison
    const report = (await comparison()).find((p) => p.kind === plan.provider)
    if (!report?.ready || !report.writable || (row.service_id && !report.service_writable))
      throw Error(messages.unavailable)
    const now = await planProvider(row.kind, row.desired.key, report.revision, row.service_id)
    if (
      now.provider !== plan.provider ||
      now.writes !== 1 ||
      JSON.stringify(now.comparison) !== JSON.stringify(row) ||
      now.certificate !== plan.certificate
    ) throw Error(messages.changed)
    await confirmProvider(now.id, row.service_id)
    verified()
  }
}
