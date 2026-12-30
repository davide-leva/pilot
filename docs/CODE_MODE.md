# Pilot Code Mode

The chat model (OpenAI or tool-capable Ollama) and the MCP endpoint expose two functions. The human-facing catalog, slash commands, guided reads and access levels keep their existing behavior.

* `search` runs a JavaScript function with an array named `tools`. Each entry has a name, description and parameters schema. Only authorized operations appear. This runtime has no dispatch bridge.
* `execute` runs JavaScript against `pilot.<name>(args)`. Calls run serially, including calls inside `Promise.all`. Use `await` and return a small JSON result. Code cannot grant itself access. Each method still goes through Pilot validation, resource grants, auditing and the normal proposal flow.

For example, discover the relevant schemas with `() => tools.filter(t => /^(host_status|docker_status)$/.test(t.name))`. Then run the following function.

```js
async () => {
  const hosts = await pilot.host_status({resource: ""})
  if (hosts.partial || hosts.recovery) return hosts
  const rows = []
  for (const host of hosts.items.filter(h => h.online && !h.stale)) {
    const docker = await pilot.docker_status({resource: host.resource})
    if (docker.partial || docker.recovery) return docker
    rows.push({
      host: host.name,
      stale: docker.items.some(c => c.stale),
      running: docker.items.filter(c => c.state === "running").length
    })
  }
  return rows
}
```

Every call creates a fresh QuickJS runtime in WebAssembly via wazero. The runtime has no filesystem mount, inherited environment or direct networking. The JS heap limit is 16 MiB, the stack limit is 256 KiB and the script deadline is two seconds excluding Pilot calls. The request context still applies. Source is limited to 16 KiB and returned JSON to 32 KiB. Each search or execution consumes one call from the configured budget. The first nested operation is included, each additional operation costs one more call. The MCP budget applies per request. A script is not a transaction. Effects can survive errors and timeouts.

A pending permission request or a created plan stops the script. Pilot returns the review or receipt directly. Existing Full Access rules still govern automatic confirmation. MCP cannot confirm plans or access the shell. Refresh MCP tool discovery on upgrade. Set the server environment variable `PILOT_AI_CODE_MODE=0` for direct tools in **chat** during comparison. MCP always uses the new interface.

## Compact discovery and planning

The chat prompt groups authorized methods by argument signature. Full descriptions, types and constraints remain available via `search`. In `execute`, use the methods synchronously or with `await`. The [planning library](../internal/server/codemode.js) composes existing calls inside the same isolate, with the same per-operation budget. The helpers take positional arguments.

* `() => plan.refresh(12)` checks the host and requests a fresh inventory plan.
* `() => plan.stack("restart","edge","gateway")` resolves a unique online host, checks that the stack is fully running, then proposes its restart.
* `() => plan.stack("start",{min:"total"},{state:"stopped"})` selects the online host with the fewest containers and proposes starting its only stopped stack. Only use dynamic selection when explicitly requested.

Host targets accept numeric IDs or exact names. For stacks, min/max selection supports running and total counts. The helper rejects ties, incomplete results, stale inventory and ambiguous matches. A stop or restart requires all containers running. A start requires every container to be exited or created. Mixed states require separate diagnosis. Each helper uses the ordinary Pilot bridge and respects the current permission level. It does not confirm a plan independently.

## Optimized comparison, 2026-12-28

The registered OpenAI model `gpt-6.2-sol` ran the original three prompts with fresh synthetic inventories, three times per mode. Run 2 reversed the order. The direct baseline was measured again in the same sessions. All 18 trials produced the expected single plan, verified by the test before confirmation, and a single queued job. Workers did not run. The [raw data](code-mode-optimized.csv) records provider usage and elapsed milliseconds around the model request including tool execution, excluding database setup, confirmation and cleanup.

| Scenario, three runs each | Direct tokens | Optimized tokens | Reduction | Direct time | Optimized time |
| --- | ---: | ---: | ---: | ---: | ---: |
| Inventory refresh | 42,801 | 5,898 | 86.2% | 5.906 s | 4.664 s |
| Restart by hostname and stack | 81,009 | 5,988 | 92.6% | 11.232 s | 3.095 s |
| Rank hosts and start the unique stopped stack | 68,901 | 6,054 | 91.2% | 10.290 s | 3.330 s |
| Total | 192,711 | 17,940 | 90.7% | 27.428 s | 11.089 s |

| Across nine requests per mode | Direct | Optimized | Reduction |
| --- | ---: | ---: | ---: |
| Model rounds | 26 | 9 | 65.4% |
| Input | 192,030 | 17,679 | 90.8% |
| Uncached input | 37,390 | 17,679 | 52.7% |
| Output | 681 | 261 | 61.7% |
| Request time | 27.428 s | 11.089 s | 59.6% |

Direct input included 154,640 cached tokens. Optimized input included zero cached tokens. All three billable token categories decreased. No invoice or provider-specific price was used. This is a small sample of planning workflows with dedicated helpers. Other tasks may require schema discovery, more model rounds or a final natural-language answer. The first comparison below used a different timing window.

## Initial comparison before optimization, 2026-12-28

The registered OpenAI model was `gpt-6.2-sol`. Three runs per scenario and mode used fresh conversations with identical prompts, synthetic inventories and Operations permissions (68 underlying operations). The first run measured the original direct path before integration, followed by Code Mode. The second started each pair with Code Mode and the third with direct tools. Each run used an isolated PostgreSQL schema. The test confirmed the model's single plan after checking action, target, conversation and receipt, then verified one River job. No worker ran against a managed machine. All 18 trials passed.

| Scenario | Direct tokens | Code Mode tokens | Reduction |
| --- | ---: | ---: | ---: |
| Check host 1 and request an inventory refresh | 42,801 | 25,448 | 40.5% |
| Locate beta, check web, plan a stack restart | 81,459 | 35,074 | 56.9% |
| Rank online hosts by running containers, find the unique stopped stack on the leader and plan its start | 68,901 | 23,528 | 65.9% |
| Total | 193,161 | 84,050 | 56.5% |

Totals include all provider rounds, including cached input. The [individual measurements](code-mode-results.csv) use the usage reported by OpenAI. Times are subtest durations including fixture setup. These counts exclude a preliminary configuration check with a different catalog (56 tools, 60,083 tokens, two of three plans succeeded). The preliminary check plus the measured runs consumed 337,294 reported tokens.

| Metric across nine requests | Direct | Code Mode |
| --- | ---: | ---: |
| Model rounds | 26 | 38 |
| Input | 192,408 | 82,288 |
| Cached input (subset) | 148,665 | 8,831 |
| Uncached input | 43,743 | 73,457 |
| Output | 753 | 1,762 |
| Total elapsed seconds | 39.06 | 58.66 |

The smaller catalog reduced total context but required more discovery rounds. Uncached input and output both increased. Billing depends on cached-input pricing. These measurements do not establish a cost reduction. Three samples per scenario are indicative and model behavior varies.

## Reproduce

Run `sh deploy/code-mode-test.sh` from the repository root with the local Pilot Compose database running, the server image built and OpenAI configured in the vault. This sends six live tasks and consumes provider quota. For reversed order use `PILOT_AB_REVERSE=1 sh deploy/code-mode-test.sh`. The test enables Operations only inside its process. It leaves the instance access mode unchanged. The prompts and database assertions are in [codemode_live_test.go](../internal/server/codemode_live_test.go). Regular tests skip the live benchmark.
