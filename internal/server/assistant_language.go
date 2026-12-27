package server

import (
	"embed"
	"encoding/json"
	"strings"
)

// Chat language is scoped to one request, including asynchronous work.
// Only registered language names may enter model instructions.
type chatLanguage string

var chatLanguages = map[chatLanguage]string{"en": "English", "it": "Italian", "de": "German", "fr": "French", "es": "Spanish"}

func selectChatLanguage(code string) chatLanguage {
	base, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(code)), "-")
	if _, ok := chatLanguages[chatLanguage(base)]; ok {
		return chatLanguage(base)
	}
	return "en"
}

func (l chatLanguage) instructions() string {
	return "\nWrite all user-facing text in " + chatLanguages[selectChatLanguage(string(l))] + ", including titles, summaries, UI labels and permission requests. Follow this language even when the question, examples, tool output or previous turns use another language. Preserve identifiers, code, commands and literal output."
}

//go:embed locales/*.json
var chatCatalogs embed.FS

var chatMessages = map[chatLanguage]map[string]string{}
var italianMessages = map[string]string{}

func init() {
	for code := range chatLanguages {
		if code == "en" {
			continue
		}
		data, err := chatCatalogs.ReadFile("locales/" + string(code) + ".json")
		if err != nil {
			panic(err)
		}
		var messages map[string]string
		if err := json.Unmarshal(data, &messages); err != nil {
			panic(err)
		}
		chatMessages[code] = messages
	}
	for key, text := range chatMessages["it"] {
		italianMessages[text] = key
	}
}

func (l chatLanguage) text(key string) string {
	if value, ok := chatMessages[l][key]; ok {
		return value
	}
	return key
}

// Existing provider and service checks return Italian diagnostic strings.
func (l chatLanguage) diagnostic(value string) string {
	if key, ok := italianMessages[value]; ok {
		return l.text(key)
	}
	return value
}

// UI summaries are independent from the full model tool definitions.
var chatToolHelp = map[string]string{
	"agent_status":           "Check agent connectivity and versions.",
	"build_history":          "List project builds.",
	"certificate_inventory":  "List NPM certificates.",
	"certificate_issue_plan": "Prepare a certificate request.",
	"certificate_renew_plan": "Prepare certificate renewal.",
	"certificate_status":     "Check TLS certificate status and expiry.",
	"deploy_plan":            "Prepare a deployment plan.",
	"dns_create_plan":        "Prepare a new Cloudflare DNS record.",
	"dns_delete_plan":        "Prepare DNS record deletion.",
	"dns_plan":               "Prepare DNS reconciliation.",
	"dns_records":            "List DNS records and their settings.",
	"dns_status":             "Compare DNS with the expected configuration.",
	"docker_environments":    "List Docker environments.",
	"docker_health":          "Check Docker container health.",
	"docker_metrics":         "Show Docker CPU and memory usage.",
	"docker_mounts":          "List Docker volumes and bind mounts.",
	"docker_networks":        "List Docker networks.",
	"docker_ports":           "Show published Docker ports.",
	"docker_stacks":          "List Docker Compose stacks.",
	"docker_status":          "Check Docker containers on a host.",
	"docker_updates":         "Check for Docker image updates.",
	"gitea_branches":         "List Gitea branches and commits.",
	"gitea_repositories":     "List accessible Gitea repositories.",
	"host_capacity":          "Check available memory and disk space.",
	"host_check_plan":        "Request a new host inventory check.",
	"host_console":           "Run shell commands on an enabled host.",
	"host_history":           "Show historical host metrics.",
	"host_status":            "Check host connectivity and status.",
	"host_system":            "Show operating system details.",
	"logs_search":            "Search logs.",
	"network_interfaces":     "List network interfaces and traffic.",
	"network_status":         "Check host addresses and network connections.",
	"operation_status":       "Check operation progress and outcomes.",
	"path_create_plan":       "Prepare a custom proxy path.",
	"path_delete_plan":       "Prepare proxy path deletion.",
	"pilot_validate":         "Validate the repository’s .pilot configuration.",
	"port_lookup":            "Check TCP or UDP port usage on a host.",
	"project_config":         "Show project configuration.",
	"project_services":       "List project services.",
	"project_status":         "Check deployments and the latest healthy release.",
	"provider_health":        "Check provider health and inventory freshness.",
	"proxy_create_plan":      "Prepare a new NPM proxy.",
	"proxy_delete_plan":      "Prepare proxy deletion.",
	"proxy_paths":            "List custom proxy paths and targets.",
	"proxy_plan":             "Prepare proxy reconciliation.",
	"proxy_redirects":        "List proxy redirects and status codes.",
	"proxy_routes":           "List proxy hosts and targets.",
	"proxy_status":           "Check proxy configuration.",
	"proxy_streams":          "List TCP and UDP proxy streams.",
	"push_history":           "List project push events.",
	"redirect_create_plan":   "Prepare a redirect.",
	"redirect_delete_plan":   "Prepare redirect deletion.",
	"release_history":        "List previous releases.",
	"secret_history":         "List secret changes without exposing values.",
	"secret_inventory":       "List secret names and versions.",
	"secret_usage":           "Check where secrets are used.",
	"service_availability":   "Show service availability.",
	"service_catalog":        "List registered services.",
	"service_check":          "Run a service check.",
	"service_create":         "Create and publish a service.",
	"service_diagnose":       "Diagnose a service using current checks.",
	"service_events":         "List service alerts and delivery status.",
	"service_history":        "Show recent HTTP checks for a service.",
	"service_monitor":        "Show service monitoring settings.",
	"service_recovery_plan":  "Prepare a startup plan for a stopped service container.",
	"service_target":         "Show the service target, host and container.",
	"stack_plan":             "Prepare a Docker container or Compose stack operation.",
	"stream_create_plan":     "Prepare a new TCP or UDP stream.",
	"stream_delete_plan":     "Prepare stream deletion.",
	"webhook_status":         "Check webhook registration and activity.",
}

func (l chatLanguage) toolDescription(tool readTool) string {
	if l == "it" {
		return tool.description
	}
	if description, ok := chatToolHelp[tool.name]; ok {
		return l.text(description)
	}
	return tool.description
}
