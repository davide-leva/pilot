// Synchronous helpers in the same isolate as the caller. Each access still
// crosses the normal audited, budgeted Pilot bridge.
const plan = (() => {
  function hosts(target) {
    if (!(Number.isSafeInteger(target) && target > 0) && !(typeof target === "string" && target.length) &&
        !(target && typeof target === "object" && !Array.isArray(target))) return {blocked:"Invalid host"};
    const resource = typeof target === "number" ? String(target) : "";
    const data = pilot.host_status({resource});
    if (data.partial || data.recovery) return {blocked:"Incomplete host inventory"};
    const rows = data.items.filter(h => typeof target !== "string" || h.name === target);
    if (!resource && typeof target === "string" && rows.length !== 1)
      return {blocked:"Missing or ambiguous hostname"};
    const online = rows.filter(h => h.online);
    if (!online.length || online.some(h => h.stale !== false))
      return {blocked:"Missing, offline or stale host"};
    return online;
  }

  function stack(action, target, selector) {
    if (!["start","stop","restart"].includes(action)) return {blocked:"Invalid action"};
    const rows = hosts(target);
    if (rows.blocked) return rows;
    const rank = target && typeof target === "object";
    if (!rank && rows.length !== 1) return {blocked:"Ambiguous host"};
    const data = pilot.docker_status({resource:rank ? "" : rows[0].resource});
    if (data.partial || data.recovery) return {blocked:"Incomplete Docker inventory"};
    const candidates = [];
    for (const host of rows) {
      const inventory = data.items.filter(x => x.resource === host.resource);
      if (!inventory.length || inventory.some(x => x.stale !== false))
        return {blocked:"Missing or stale Docker inventory"};
      const containers = inventory.filter(x => x.container_id);
      const running = containers.filter(x => x.state === "running").length;
      candidates.push({host, containers, running, total:containers.length});
    }
    let chosen = candidates[0];
    if (rank) {
      const [op] = Object.keys(target);
      const field = target[op];
      if (Object.keys(target).length !== 1 || !["min","max"].includes(op) || !["running","total"].includes(field))
        return {blocked:"Invalid ranking"};
      const value = Math[op](...candidates.map(x => x[field]));
      const winners = candidates.filter(x => x[field] === value);
      if (winners.length !== 1) return {blocked:"Tied hosts"};
      chosen = winners[0];
    }
    const stacks = new Map();
    for (const c of chosen.containers) {
      if (!c.stack) continue;
      if (!stacks.has(c.stack)) stacks.set(c.stack, []);
      stacks.get(c.stack).push(c.state);
    }
    const matches = [];
    for (const [name, states] of stacks) {
      const state = states.every(s => s === "running") ? "running"
        : states.every(s => ["exited","created"].includes(s)) ? "stopped" : "mixed";
      const selected = typeof selector === "string" ? selector === name
        : selector && Object.keys(selector).length === 1 && selector.state === state;
      if (selected) matches.push({name,state});
    }
    if (matches.length !== 1) return {blocked:"Missing or ambiguous stack"};
    if (matches[0].state !== (action === "start" ? "stopped" : "running"))
      return {blocked:"Unexpected stack state"};
    return pilot.stack_plan({resource:chosen.host.resource,action:"docker."+action,stack:matches[0].name,container:""});
  }

  function refresh(target) {
    if (typeof target === "object") return {blocked:"Invalid host"};
    const rows = hosts(target);
    if (rows.blocked) return rows;
    if (rows.length !== 1) return {blocked:"Ambiguous host"};
    return pilot.host_check_plan({resource:rows[0].resource});
  }
  return {refresh,stack};
})();
