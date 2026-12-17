package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Resolve only the catalog's exact local target. A model cannot supply an
// alternative host, image or stack. Operations rechecks the Docker baseline.
func (o observer) serviceTarget(ctx context.Context, p principal, key string) (string, string, string, bool) {
	if p.client != "chat" || !p.allow.permits("services:read", key) || key == "" {
		return "", "", "", false
	}
	var host, id, state string
	var maintenance bool
	err := o.db.QueryRowContext(ctx, `SELECT t.host_id::text,t.resolved_id,t.container_state,coalesce(s.maintenance_until>now(),false)
 FROM service_targets t JOIN services s USING(id) JOIN docker_environments d ON d.id=t.docker_env_id
 WHERE t.id::text=$1 AND d.local_id='local'`, key).Scan(&host, &id, &state, &maintenance)
	if err != nil || !p.allow.permits("docker:read", host) {
		return "", "", "", false
	}
	return host, id, state, !maintenance && (state == "exited" || state == "created") && p.allow.permits("docker:plan", host)
}

func (o observer) servicePlan(ctx context.Context, p principal, key string, r observation) (observation, error) {
	host, id, _, ok := o.serviceTarget(ctx, p, key)
	if !ok {
		r.Items = []object{{"resource": key, "state": "blocked", "reason": "Serve un container locale fermo, con inventario recente, fuori manutenzione e autorizzato."}}
		return r, nil
	}
	return o.stackPlan(ctx, p, host, key, object{"resource": host, "action": "docker.start", "container": id, "stack": ""}, r)
}

func (o observer) serviceQuestion(ctx context.Context, p principal, parts []string) (chatReply, error) {
	r := chatReply{Model: "guided", Sources: []source{}}
	if len(parts) != 2 || p.client != "chat" {
		r.Answer = "Indica l’ID del servizio, per esempio `/diagnosi 1`."
		return r, nil
	}
	key := parts[1]
	n, e := strconv.ParseInt(key, 10, 64)
	if e != nil || n < 1 || strconv.FormatInt(n, 10) != key {
		r.Answer = "Usa l’identificativo numerico del servizio."
		return r, nil
	}
	args, _ := json.Marshal(object{"resource": key})
	if parts[0] == "/ripristina" {
		if !p.allow.permits("docker:plan", "") {
			r.Answer = "Passa a Copilot per preparare un intervento."
			return r, nil
		}
		obs, e := o.read(ctx, p, "service_recovery_plan", args)
		if e != nil {
			return r, e
		}
		if obs.Items[0]["state"] == "blocked" {
			r.Answer = fmt.Sprint(obs.Items[0]["reason"])
			return r, nil
		}
		r.cite(obs)
		r.Answer = "Ho preparato l’avvio del container associato al servizio #" + key + ". Controlla l’impatto con **Esamina piano**. Nessun comando è stato inviato."
		return r, nil
	}
	current, e := o.read(ctx, p, "service_diagnose", args)
	if e != nil {
		return r, e
	}
	r.cite(current)
	if len(current.Items) == 0 {
		r.Answer = "Il servizio non è disponibile."
		return r, nil
	}
	data := current.Items[0]
	history, e := o.read(ctx, p, "service_history", args)
	if e != nil {
		return r, e
	}
	r.cite(history)
	lines := []string{"**Servizio #" + key + "**"}
	if data["http_probe"] == true && data["stale"] == false {
		lines = append(lines, "Ultimo controllo HTTP · "+stateLabel(data["status"]))
	} else {
		lines = append(lines, "Nessuna misura HTTP recente confermata per la destinazione corrente.")
	}
	if len(history.Items) > 0 {
		h := history.Items[0]
		line := fmt.Sprintf("Ultima ora · %v controlli HTTP, %v errori", h["http_samples"], h["failed_http"])
		if h["p95_ms"] != nil {
			line += fmt.Sprintf(", latenza p95 %v ms", h["p95_ms"])
		}
		lines = append(lines, line+".")
	}
	for _, k := range []string{"dns_status", "proxy_status", "certificate_status"} {
		facts, _ := data[k].([]map[string]any)
		for _, f := range facts {
			if f["stale"] == true {
				continue
			}
			switch {
			case f["enabled"] == false:
				lines = append(lines, "La regola proxy è disattivata. Verifica la configurazione in Risorse.")
			case f["aligned"] == false:
				label := "DNS"
				if k == "proxy_status" {
					label = "proxy"
				}
				lines = append(lines, "La configurazione "+label+" differisce da quella prevista. Controlla la riconciliazione.")
			case k == "certificate_status":
				expiry, e := time.Parse(time.RFC3339, fmt.Sprint(f["expires_at"]))
				if e == nil && time.Until(expiry) < 7*24*time.Hour {
					lines = append(lines, "Controlla il rinnovo del certificato con scadenza "+expiry.Format("02/01/2006")+".")
				}
			}
		}
	}
	host, _, state, canStart := o.serviceTarget(ctx, p, key)
	if state != "" {
		lines = append(lines, "Container sull’host #"+host+" · "+state+".")
	}
	if canStart {
		r.Sources[0].Recovery = key
		lines = append(lines, "Il container è fermo. Posso preparare un piano di avvio per questa destinazione.")
	}
	if state == "running" && (data["status"] == "down" || data["status"] == "error") {
		lines = append(lines, "Il container è in esecuzione. Verifica i log applicativi e la porta esposta prima di riavviarlo.")
	}
	r.Answer = strings.Join(lines, "\n\n")
	return r, nil
}
