package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"pilot/internal/agents"
	"pilot/internal/catalog"
	"pilot/internal/monitor"
	"pilot/internal/secrets"
	instance "pilot/internal/settings"
)

const setupStateSQL = `SELECT json_build_object('step',step,'mfa',EXISTS(SELECT FROM users WHERE username='admin' AND factor IS NOT NULL),'revision',revision,'deferred',deferred,'settings',settings,'router',router,
 'hosts',coalesce((SELECT json_agg(h ORDER BY h.label,h.id) FROM (
 SELECT i.id,i.label,i.expires_at,i.expires_at<=now() expired,a.id agent_id,a.host_id,host(a.peer_ip) ip,a.version,a.capabilities,a.last_seen,` + agents.UpdateFields + `,
 coalesce(a.last_seen>now()-interval '30 seconds',false) online,hosts.hostname,d.available docker
 FROM setup_invites i FULL JOIN agents a ON i.agent_id=a.id LEFT JOIN hosts ON hosts.id=a.host_id
 LEFT JOIN docker_environments d ON d.host_id=a.host_id AND d.local_id='local') h),'[]')) FROM pilot_setup`

func (a api) setupRoutes(r chi.Router, hub *agents.Hub, v *secrets.Vault) {
	admin := a.admin
	r.Get("/setup", admin(a.setupState))
	r.Post("/setup/mfa", admin(a.manageFactor(v)))
	r.Post("/setup/provider-check", admin(a.connectProvider(v)))
	r.Post("/network/router/change", admin(a.changeRouter(v, runRouterChange)))
	r.Get("/network/router", admin(a.routerStatus(v)))
	r.Post("/network/router", admin(a.routerStatus(v)))
	r.Post("/setup/router", admin(a.routerSetup(v, probeRouter)))
	r.Post("/setup", admin(a.advanceSetup))
	r.Post("/setup/options", admin(a.options(v)))
	r.Post("/setup/test", admin(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Channel, Destination string }
		if !bodyJSON(w, r, &in) || channelKeys[in.Channel] == "" || in.Destination == "" || instance.Get(channelKeys[in.Channel]) != in.Destination {
			fail(w, 400, "Controlla la destinazione salvata")
			return
		}
		result := monitor.TestChannel(r.Context(), v, in.Channel)
		if result != "sent" {
			fail(w, 422, "Consegna non confermata. Controlla il destinatario prima di riprovare.")
			return
		}
		w.WriteHeader(204)
	}))
	if hub != nil {
		registrationToken := admin(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			token, err := v.AgentRegistrationToken(r.Context(), r.Method == http.MethodPost)
			if err != nil {
				unavailable(w)
				return
			}
			json.NewEncoder(w).Encode(map[string]string{"code": hub.InvitationCode(token)})
		})
		r.Get("/agents/registration-token", registrationToken)
		r.Post("/agents/registration-token", registrationToken)
		r.Post("/setup/invitations", admin(func(w http.ResponseWriter, r *http.Request) {
			var in struct{ ID string }
			if !bodyJSON(w, r, &in) {
				fail(w, 400, "Richiesta di invito non valida")
				return
			}
			inv, err := hub.SetupInvite(r.Context(), in.ID)
			if errors.Is(err, sql.ErrNoRows) {
				fail(w, 409, "Invito già usato o sostituito")
				return
			}
			if err != nil {
				unavailable(w)
				return
			}
			json.NewEncoder(w).Encode(inv)
		}))
	}
}
func (a api) setupState(w http.ResponseWriter, r *http.Request) {
	var data []byte
	if a.db.QueryRowContext(r.Context(), setupStateSQL).Scan(&data) != nil {
		unavailable(w)
		return
	}
	var result map[string]json.RawMessage
	if json.Unmarshal(data, &result) != nil {
		unavailable(w)
		return
	}
	result["ai_limits"], _ = json.Marshal(aiLimits())
	json.NewEncoder(w).Encode(result)
}
func (a api) advanceSetup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Revision int64
		Next     int
		Skip     bool
	}
	if !bodyJSON(w, r, &in) || in.Next < 2 || in.Next > 7 {
		fail(w, 400, "Passaggio non valido")
		return
	}
	ctx := r.Context()
	var step int
	var online, configured bool
	if a.db.QueryRowContext(ctx, `SELECT step,EXISTS(SELECT FROM agents WHERE last_seen>now()-interval '30 seconds'),
 settings ? 'name' FROM pilot_setup WHERE revision=$1`, in.Revision).Scan(&step, &online, &configured) != nil || step < 2 || step >= 7 || in.Next > step+1 || in.Next == step || in.Skip && (in.Next != step+1 || step != 2 && step != 5) {
		fail(w, 409, "Configurazione cambiata. Ricarica la pagina.")
		return
	}
	if (in.Next > 3 && step == 3 || in.Next == 7) && !online {
		fail(w, 409, "Attendi il collegamento di almeno un agent")
		return
	}
	if in.Next > 4 && !configured {
		fail(w, 409, "Salva le informazioni dell’istanza")
		return
	}
	res, err := a.db.ExecContext(ctx, `UPDATE pilot_setup SET revision=revision+1,step=$1,
 deferred=CASE WHEN $3 THEN array_append(array_remove(deferred,step),step) WHEN $1>step THEN array_remove(deferred,step) ELSE deferred END WHERE revision=$2`, in.Next, in.Revision, in.Skip)
	if err != nil {
		unavailable(w)
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		fail(w, 409, "Ricarica la pagina")
		return
	}
	a.setupState(w, r)
}

var channelKeys = map[string]string{"Telegram": "PILOT_TELEGRAM_CHAT_ID", "Gotify": "PILOT_GOTIFY_URL", "Webhook": "PILOT_WEBHOOK_URL"}
var settingLock sync.Mutex
var hostname = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]*$`)

func validAddress(address string) bool {
	h, p, err := net.SplitHostPort(address)
	n, e := strconv.Atoi(p)
	return err == nil && e == nil && n > 0 && n <= 65535 && (hostname.MatchString(h) || net.ParseIP(h) != nil) && strconv.Itoa(n) == p
}
func secureEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && catalog.ValidEndpoint(raw) && (u.Scheme == "https" || u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback())
}

type setupOptions struct {
	Limits                                map[string]string
	Enabled                               bool
	Revision                              int64
	Section, Name, URL, Timezone, Address string
	Channel, Destination, Provider, Model string
	Token, Limit, InputRate, OutputRate   string
}

func (in setupOptions) changes() (map[string]string, error) {
	invalid := errors.New("Controlla i valori inseriti. Usa HTTPS per i servizi esterni.")
	switch in.Section {
	case "assistant-limits":
		return aiLimitChanges(in.Limits)
	case "instance":
		if _, err := time.LoadLocation(in.Timezone); err != nil || in.Timezone == "" || in.Timezone == "Local" || strings.TrimSpace(in.Name) == "" || len(in.Name) > 100 || !catalog.ValidEndpoint(in.URL) {
			return nil, invalid
		}
		return map[string]string{"name": in.Name, "url": in.URL, "timezone": in.Timezone}, nil
	case "proxy":
		ip, err := catalog.ProxyIP(in.Address)
		if err != nil {
			return nil, err
		}
		return map[string]string{"PILOT_PROXY_IP": ip}, nil
	case "agent-updates":
		if in.Enabled {
			return nil, errors.New("Gli aggiornamenti degli agent richiedono la conferma sul singolo host.")
		}
		repo := strings.TrimSuffix(strings.TrimSpace(in.URL), "/")
		if !agents.ValidUpstream(repo) {
			return nil, errors.New("Usa https://github.com/owner/repository")
		}
		return map[string]string{"agent_upstream": repo}, nil
	case "agent":
		if !validAddress(in.Address) {
			return nil, errors.New("Usa un indirizzo nella forma host:porta")
		}
		return map[string]string{"address": in.Address}, nil
	case "gitlab", "gitea":
		u, err := url.Parse(strings.TrimRight(in.URL, "/"))
		if err != nil || !secureEndpoint(in.URL) || u.String() != u.Scheme+"://"+u.Host {
			return nil, invalid
		}
		return map[string]string{"PILOT_GIT_PROVIDER": in.Section, "PILOT_" + strings.ToUpper(in.Section) + "_URL": u.String()}, nil
	case "npm":
		if !catalog.ValidEndpoint(in.URL) {
			return nil, invalid
		}
		return map[string]string{"PILOT_" + strings.ToUpper(in.Section) + "_URL": strings.TrimRight(in.URL, "/")}, nil
	case "channel":
		key := channelKeys[in.Channel]
		if key == "" || in.Channel == "Telegram" && !regexp.MustCompile(`^-?[0-9]{1,20}$`).MatchString(in.Destination) || in.Channel != "Telegram" && !secureEndpoint(in.Destination) {
			return nil, invalid
		}
		return map[string]string{key: in.Destination}, nil
	case "assistant":
		changes := map[string]string{"PILOT_AI_ENABLED": "1", "PILOT_AI_PROVIDER": in.Provider, "PILOT_AI_MODEL": in.Model}
		switch in.Provider {
		case "off":
			changes["PILOT_AI_ENABLED"] = "0"
			return changes, nil
		case "guided":
			return changes, nil
		case "ollama":
			u, e := url.Parse(in.URL)
			if e != nil || !catalog.ValidEndpoint(in.URL) || u.Path != "" && u.Path != "/" {
				return nil, invalid
			}
			changes["PILOT_OLLAMA_URL"] = strings.TrimRight(in.URL, "/")
		case "openai":
			for k, val := range map[string]string{"MAX_CENTS": in.Limit, "INPUT_CENTS_PER_MILLION": in.InputRate, "OUTPUT_CENTS_PER_MILLION": in.OutputRate} {
				n, e := strconv.Atoi(val)
				if e != nil || n < 1 || n > 100000000 || k == "MAX_CENTS" && n > 1000000 {
					return nil, invalid
				}
				changes["PILOT_AI_"+k] = val
			}
		default:
			return nil, invalid
		}
		if strings.TrimSpace(in.Model) == "" || len(in.Model) > 150 {
			return nil, invalid
		}
		return changes, nil
	}
	return nil, invalid
}

func (a api) options(v *secrets.Vault) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in setupOptions
		if !bodyJSON(w, r, &in) {
			fail(w, 400, "Richiesta non valida")
			return
		}
		changes, err := in.changes()
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		ctx := r.Context()
		settingLock.Lock()
		defer settingLock.Unlock()
		tx, err := a.db.BeginTx(ctx, nil)
		if err != nil {
			unavailable(w)
			return
		}
		defer tx.Rollback()
		var raw []byte
		if tx.QueryRowContext(ctx, "SELECT settings FROM pilot_setup WHERE revision=$1 FOR UPDATE", in.Revision).Scan(&raw) != nil {
			fail(w, 409, "Impostazioni cambiate. Ricarica la pagina.")
			return
		}
		var values map[string]string
		if json.Unmarshal(raw, &values) != nil {
			unavailable(w)
			return
		}
		if in.Section == "assistant" {
			// Older setup forms saved a read-only override on every provider change.
			delete(values, "PILOT_AI_MODE")
		}
		syncHooks := in.Section == "gitlab" || in.Section == "gitea" || in.Section == "instance" && values["url"] != changes["url"]
		for key, val := range changes {
			values[key] = val
		}
		if in.Section == "npm" {
			var bound bool
			if tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM providers WHERE kind='npm' AND endpoint<>$1)", values["PILOT_NPM_URL"]).Scan(&bound) != nil || bound {
				fail(w, 409, "Scollega il provider prima di cambiare indirizzo")
				return
			}
		}
		if err = checkIntegration(ctx, in); err != nil {
			fail(w, 422, err.Error())
			return
		}
		ref := ""
		switch {
		case in.Section == "channel":
			ref = "secret://monitor/" + strings.ToLower(in.Channel)
		case in.Section == "assistant" && in.Provider == "openai":
			ref = secrets.OpenAIRef
		case in.Section == "gitlab":
			ref = secrets.GitLabRef
		case in.Section == "gitea":
			ref = secrets.GiteaRef
		}
		user := ctx.Value(userKey{}).(int64)
		if ref != "" {
			if in.Token == "" {
				fail(w, 400, "Inserisci la credenziale per questa destinazione")
				return
			}
			if err = v.SaveIntegration(ctx, tx, user, ref, in.Token); err != nil {
				secretError(w, err)
				return
			}
		}
		data, _ := json.Marshal(values)
		if _, err = tx.ExecContext(ctx, "UPDATE pilot_setup SET settings=$1,revision=revision+1", data); err != nil {
			unavailable(w)
			return
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO catalog_events(actor_id,message) VALUES($1,$2)", user, "Settings · "+in.Section); err != nil || tx.Commit() != nil {
			unavailable(w)
			return
		}
		instance.Publish(values)
		if syncHooks {
			go a.syncImportedHooks(v)
		}
		a.setupState(w, r)
	}
}

// Metadata only. No chat, deployment or write request is sent by a check.
func checkIntegration(ctx context.Context, in setupOptions) error {
	var endpoint, auth string
	switch {
	case in.Section == "gitlab":
		endpoint = strings.TrimRight(in.URL, "/") + "/api/v4/user"
		auth = "Bearer " + in.Token
	case in.Section == "gitea":
		endpoint = strings.TrimRight(in.URL, "/") + "/api/v1/user/repos?limit=1"
		auth = "token " + in.Token
	case in.Section == "assistant" && in.Provider == "openai":
		endpoint = "https://api.openai.com/v1/models/" + url.PathEscape(in.Model)
		auth = "Bearer " + in.Token
	case in.Section == "assistant" && in.Provider == "ollama":
		endpoint = strings.TrimRight(in.URL, "/") + "/api/tags"
	default:
		return nil
	}
	if auth != "" && in.Token == "" {
		return errors.New("Inserisci il token")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return errors.New("Indirizzo non valido")
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	client := http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return errors.New("Destinazione irraggiungibile")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 401:
		return errors.New("Credenziali respinte")
	case 403:
		return errors.New("Permessi insufficienti")
	case 200:
	default:
		return errors.New("Verifica fallita. Controlla indirizzo e modello.")
	}
	dec := json.NewDecoder(http.MaxBytesReader(nil, res.Body, 2<<20))
	if in.Section == "gitlab" {
		var user struct {
			ID       int64
			Username string
		}
		if dec.Decode(&user) == nil && user.ID > 0 && user.Username != "" {
			return nil
		}
		return errors.New("Account GitLab non disponibile")
	}
	if in.Section == "gitea" {
		var repos []json.RawMessage
		if dec.Decode(&repos) == nil && repos != nil {
			return nil
		}
		return errors.New("Elenco repository non disponibile")
	}
	var data struct {
		ID     string
		Models []struct{ Name string }
	}
	if dec.Decode(&data) == nil {
		if in.Provider == "openai" && data.ID == in.Model {
			return nil
		}
		if in.Provider == "ollama" {
			for _, m := range data.Models {
				if m.Name == in.Model {
					return nil
				}
			}
		}
	}
	return errors.New("Modello non disponibile")
}

type providerProbe struct{ status int }

func (p *providerProbe) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := http.DefaultTransport.RoundTrip(r)
	p.status = 0
	if err == nil {
		p.status = res.StatusCode
	}
	return res, err
}
