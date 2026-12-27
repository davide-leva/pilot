package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"pilot/internal/secrets"
)

type routerChange struct {
	Kind     string `json:"kind"`
	Action   string `json:"action"`
	ID       string `json:"id"`
	Checked  string `json:"checked_at"`
	Confirm  bool   `json:"confirm"`
	IP       string `json:"ip"`
	MAC      string `json:"mac"`
	Enabled  bool   `json:"enabled"`
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	External string `json:"external"`
	Internal string `json:"internal"`
}

var routerFailures = map[string]string{
	"unchanged":   "Il router non mostra la modifica dopo tre letture. Controlla la regola nel pannello.",
	"uncertain":   "Richiesta inviata, ma la rilettura del router non è riuscita. Aggiorna i dati prima di riprovare.",
	"refused":     "Il router ha rifiutato la modifica. Verifica le regole del pannello.",
	"unavailable": "Impossibile leggere la configurazione dal router.",
	"stale":       "La regola è cambiata. Aggiorna i dati prima di riprovare.",
	"occupied":    "IP o MAC già assegnato a un altro dispositivo.",
	"subnet":      "Scegli un IP della LAN diverso da router, rete e broadcast.",
	"pool":        "Pool DHCP non identificato in modo univoco.",
	"invalid":     "Controlla IP, MAC, nome e porte della regola.",
	"range":       "Per un intervallo usa le stesse porte esterne e interne.",
	"port":        "Le porte esterne si sovrappongono a una regola attiva per lo stesso protocollo.",
}

type archerCommand func(context.Context, routerLogin, bool, *routerChange, json.RawMessage) (routerInfo, error)

func (a api) changeRouter(v *secrets.Vault, run archerCommand) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var c routerChange
		if !bodyJSON(w, r, &c) || !c.Confirm || c.Checked == "" || (c.Kind != "nat" && c.Kind != "reservations") ||
			!(c.Action == "add" && c.ID == "" || (c.Action == "update" || c.Action == "delete") && c.ID != "") {
			fail(w, 400, "Operazione non valida o non confermata")
			return
		}
		if c.Action != "delete" {
			ip, e := netip.ParseAddr(c.IP)
			if e != nil || !ip.Is4() || !ip.IsPrivate() || (c.Kind == "nat" && (c.Protocol != "TCP" && c.Protocol != "UDP" && c.Protocol != "TCP or UDP" || c.External == "" || c.Internal == "")) || c.Kind == "reservations" && c.MAC == "" {
				fail(w, 400, "Controlla indirizzo privato e parametri della regola")
				return
			}
		}
		select {
		case routerBusy <- struct{}{}:
			defer func() { <-routerBusy }()
		default:
			fail(w, 409, "Lettura del router in corso. Riprova tra poco.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 50*time.Second)
		defer cancel()
		var config, sealed, list []byte
		err := a.db.QueryRowContext(ctx, `SELECT router,router_login,router_snapshot->'data'->$1::text
 FROM pilot_setup WHERE router_error IS NULL AND router_snapshot->>'checked_at'=$2
 AND (router_snapshot->>'checked_at')::timestamptz>now()-interval '5 minutes'`, c.Kind, c.Checked).Scan(&config, &sealed, &list)
		var saved routerInfo
		var items []json.RawMessage
		if err != nil || json.Unmarshal(config, &saved) != nil || !supportedRouter(saved.Model) || (saved.Model == fritzModel && c.Kind != "nat") || (saved.Model == archerModel && c.Kind == "nat" && c.Action == "add") || routerOrigin(saved.URL) == "" || json.Unmarshal(list, &items) != nil || items == nil {
			fail(w, 409, "Dati del router non aggiornati. Aggiorna e riprova.")
			return
		}
		var previous json.RawMessage
		if c.Action != "add" {
			for _, item := range items {
				var row struct{ ID string }
				if json.Unmarshal(item, &row) == nil && row.ID == c.ID {
					previous = item
					break
				}
			}
			if previous == nil {
				fail(w, 409, routerFailures["stale"])
				return
			}
		}
		raw, err := v.OpenRouter(saved.URL, sealed)
		if err != nil {
			unavailable(w)
			return
		}
		login := routerLogin{saved.Model, saved.URL, saved.Username, string(raw), saved.GCM}
		clear(raw)
		info, err := run(ctx, login, true, &c, previous)
		if err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) && exit.ExitCode() >= 10 && exit.ExitCode() <= 15 {
				fail(w, 422, routerConnectionError(err))
				return
			}
			fail(w, 502, "Il connettore non ha completato la richiesta. Aggiorna i dati del router prima di riprovare.")
			return
		}
		if code, ok := strings.CutPrefix(info.Failure, "refused:"); ok {
			if _, e := strconv.ParseInt(code, 10, 32); e == nil {
				fail(w, 422, "Il router ha rifiutato la modifica (codice TP-Link "+code+").")
				return
			}
		}
		if msg := routerFailures[info.Failure]; msg != "" {
			fail(w, 422, msg)
			return
		}
		if info.Failure != "" || !info.matches(saved.Model) || len(info.Inventory) <= 4 || len(info.Inventory) > 2<<20 {
			fail(w, 502, "Esito non verificato. Aggiorna i dati prima di ripetere l’operazione.")
			return
		}
		if storeRouterReading(ctx, a.db, sealed, info) != nil {
			fail(w, 502, "Modifica verificata sul router. Pilot non ha salvato la rilevazione. Aggiorna i dati senza ripetere la modifica.")
			return
		}
		a.sendRouterStatus(w, r)
	}
}

func runRouterChange(ctx context.Context, login routerLogin, collect bool, c *routerChange, previous json.RawMessage) (routerInfo, error) {
	if login.Model == fritzModel {
		return runRouterScript(ctx, fritzScript, login, collect, c, previous)
	}
	return runArcher(ctx, login, collect, c, previous)
}
