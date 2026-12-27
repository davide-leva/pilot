package agents

const DefaultUpstream = "https://github.com/davide-leva/pilot"
const UpstreamSQL = `coalesce((SELECT settings->>'agent_upstream' FROM pilot_setup),'` + DefaultUpstream + `')`

// Shared by the dashboard, setup and host inventory. Expiration also applies
// when the agent goes offline and can no longer acknowledge the request.
const UpdateFields = UpstreamSQL + ` AS agent_upstream,
 CASE WHEN a.update_status IN ('queued','checking') AND a.update_until <= now()
 THEN 'expired' ELSE a.update_status END AS update_status`
