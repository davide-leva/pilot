# Frontend test report

On December 18, 2026, we opened 19 views and all five project tabs in the local lab at 1366 × 850. We checked headings, content, visible actions, HTTP requests, JavaScript errors, native dialogs and horizontal scrolling. These navigation checks did not exercise write operations.

| Area | Observations | Limitations and follow-up |
| --- | --- | --- |
| Dashboard and services | Views displayed inventory, status and details. The server also provides service configuration. | Stale sources show an unknown status. |
| Docker, network and shared networks | All pages opened in the lab. | Only one of the two agents had Docker. The dedicated console had no socket access. |
| Resources | The server separates proxies, routes, redirects and streams and lists DNS, TLS and provider resources. | Refresh manually after 15 minutes. External writes are optional. |
| Reconciliation | The server supports individual and bulk previews. | Add server-side search and status filters. Bulk previews include only visible differences. External objects appear under Resources. |
| Monitoring | Charts and notifications loaded. The server stores status, samples, maintenance windows and rules. | Telegram, webhook and Gotify delivery require configuration. |
| Logs and updates | Filters, sources and image selection were available. | The views queried a missing Docker daemon. Loading now skips daemons marked unreachable in the inventory. |
| Projects and secrets | The summary, manifest, secrets, history and permissions tabs opened. | Deployment uses Gitea, image digests, the vault and an agent. We did not run a production deployment. |
| Operations and assistant | The server provides plans, jobs, chat, reviews and delegated consoles. | Earlier tests covered temporary container startup, diagnostics, HTTP failure and revocation. External infrastructure still needs verification. |

After syncing both lab providers and fixing Docker loading, we saw no HTTP errors, JavaScript exceptions, native dialogs or horizontal scrolling. Remaining checks include destructive operations on dedicated resources, public certificates, real notification destinations and other device types. At the time of the audit, the roadmap listed B15 without a dedicated section.
