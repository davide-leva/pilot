package server

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"pilot/internal/secrets"
)

//go:embed archer.py
var archerScript string

//go:embed archer_rules.py
var archerRules string

//go:embed fritz.py
var fritzScript string

const fritzModel = "avm-fritzbox"
const archerModel = "tplink-archer-nx200"

func supportedRouter(model string) bool {
	return model == archerModel || model == fritzModel
}

func (info routerInfo) matches(model string) bool {
	if len(info.Hardware)+len(info.Firmware) > 512 {
		return false
	}
	if model == fritzModel {
		return strings.HasPrefix(strings.ToUpper(info.Model), "FRITZ!BOX") && info.Firmware != ""
	}
	return model == archerModel && nx200Name.MatchString(info.Model+" "+info.Hardware)
}

type routerLogin struct {
	Model    string `json:"model"`
	URL      string `json:"url"`
	Username string `json:"username"`
	Password string `json:"password"`
	GCM      bool   `json:"gcm"`
}
type routerInfo struct {
	Failure   string          `json:"failure,omitempty"`
	Inventory json.RawMessage `json:"inventory,omitempty"`
	Model     string          `json:"model"`
	Hardware  string          `json:"hardware"`
	Firmware  string          `json:"firmware"`
	URL       string          `json:"url"`
	Username  string          `json:"username"`
	GCM       bool            `json:"gcm"`
	Checked   time.Time       `json:"checked_at"`
}

func routerOrigin(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, e := url.Parse(raw)
	if e != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") || strings.HasSuffix(u.Host, ":") {
		return ""
	}
	ip, e := netip.ParseAddr(u.Hostname())
	if e != nil || !ip.Is4() || !ip.IsPrivate() {
		return ""
	}
	if p := u.Port(); p != "" {
		n, e := strconv.ParseUint(p, 10, 16)
		if e != nil || n == 0 {
			return ""
		}
	}
	return u.Scheme + "://" + u.Host
}

func probeRouter(ctx context.Context, login routerLogin) (routerInfo, error) {
	return readRouter(ctx, login, false)
}
func readRouter(ctx context.Context, login routerLogin, collect bool) (routerInfo, error) {
	if login.Model == fritzModel {
		return runRouterScript(ctx, fritzScript, login, collect, nil, nil)
	}
	return runArcher(ctx, login, collect, nil, nil)
}
func runArcher(ctx context.Context, login routerLogin, collect bool, change *routerChange, previous json.RawMessage) (routerInfo, error) {
	return runRouterScript(ctx, archerRules+"\n"+archerScript, login, collect, change, previous)
}
func runRouterScript(ctx context.Context, script string, login routerLogin, collect bool, change *routerChange, previous json.RawMessage) (routerInfo, error) {
	var info routerInfo
	input, _ := json.Marshal(struct {
		routerLogin
		Collect  bool            `json:"collect"`
		Change   *routerChange   `json:"change,omitempty"`
		Previous json.RawMessage `json:"previous,omitempty"`
	}{login, collect, change, previous})
	defer clear(input)
	cmd := exec.CommandContext(ctx, "python3", "-I", "-B", "-c", script)
	cmd.Env = []string{"PATH=/usr/local/bin:/usr/bin:/bin"}
	cmd.Stdin = bytes.NewReader(input)
	out, e := cmd.Output()
	if e != nil {
		return info, e
	}
	return info, json.Unmarshal(out, &info)
}

var nx200Name = regexp.MustCompile(`(?i)\bNX200\b`)

var routerBusy = make(chan struct{}, 1)

func (a api) routerSetup(v *secrets.Vault, probe func(context.Context, routerLogin) (routerInfo, error)) http.HandlerFunc {
	busy := routerBusy
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			routerLogin
			Action   string
			Revision int64
		}
		if !bodyJSON(w, r, &in) || !supportedRouter(in.Model) || (in.Action != "connect" && in.Action != "refresh" && in.Action != "disconnect") {
			fail(w, 400, "Operazione o modello non supportato")
			return
		}
		select {
		case busy <- struct{}{}:
			defer func() { <-busy }()
		default:
			fail(w, 409, "Verifica del router già in corso")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		var previous []byte
		var sealed []byte
		if err := a.db.QueryRowContext(ctx, "SELECT router,router_login FROM pilot_setup WHERE revision=$1", in.Revision).Scan(&previous, &sealed); err != nil {
			fail(w, 409, "Configurazione cambiata. Ricarica la pagina.")
			return
		}
		var metadata []byte
		if in.Action == "disconnect" {
			sealed = nil
		} else {
			login := in.routerLogin
			if in.Action == "refresh" {
				var saved routerInfo
				if json.Unmarshal(previous, &saved) != nil || saved.Model != in.Model || len(sealed) == 0 {
					fail(w, 409, "Router non configurato")
					return
				}
				raw, e := v.OpenRouter(saved.URL, sealed)
				if e != nil {
					unavailable(w)
					return
				}
				login = routerLogin{saved.Model, saved.URL, saved.Username, string(raw), saved.GCM}
				clear(raw)
			}
			login.URL = routerOrigin(login.URL)
			login.Username = strings.TrimSpace(login.Username)
			if login.Model == fritzModel {
				login.GCM = false
				if login.Username == "" || len(login.Username) > 128 || strings.ContainsAny(login.Username, "\r\n\x00\"\\") {
					fail(w, 400, "Indica un nome utente FRITZ!Box valido")
					return
				}
				if u, err := url.Parse(login.URL); err == nil && login.URL != "" && u.Port() == "" {
					if u.Scheme == "https" {
						login.URL += ":49443"
					} else {
						login.URL += ":49000"
					}
				}
			} else if login.Username == "" {
				login.Username = "user"
			}
			if login.URL == "" || (login.Model == archerModel && login.Username != "admin" && login.Username != "user") || login.Password == "" || len(login.Password) > 256 || strings.ContainsAny(login.Password, "\r\n\x00") {
				fail(w, 400, "Indica un IPv4 privato e la password del pannello del router")
				return
			}
			info, err := probe(ctx, login)
			if errors.Is(err, exec.ErrNotFound) {
				fail(w, 503, "Connettore router non installato")
				return
			}
			if err != nil {
				fail(w, 422, routerConnectionError(err))
				return
			}
			if !info.matches(login.Model) {
				fail(w, 422, "Il dispositivo non corrisponde al modello selezionato")
				return
			}
			info.Model = login.Model
			info.URL, info.Username, info.GCM, info.Checked = login.URL, login.Username, login.GCM, time.Now().UTC()
			metadata, _ = json.Marshal(info)
			if in.Action == "connect" {
				sealed = v.SealRouter(login.URL, []byte(login.Password))
			}
		}
		result, e := a.db.ExecContext(ctx, `UPDATE pilot_setup SET revision=revision+1,router=$1,router_login=$2,
 router_snapshot=CASE WHEN router_login=$2 THEN router_snapshot END,
 router_attempt=CASE WHEN router_login=$2 THEN router_attempt END,
 router_error=NULL WHERE revision=$3`, metadata, sealed, in.Revision)
		if e != nil {
			unavailable(w)
			return
		}
		if n, _ := result.RowsAffected(); n != 1 {
			fail(w, 409, "Configurazione cambiata. Ricarica la pagina.")
			return
		}
		a.setupState(w, r)
	}
}

func routerConnectionError(err error) string {
	message := "Connessione al router non riuscita. Controlla indirizzo e disponibilità del pannello."
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		switch exit.ExitCode() {
		case 10:
			message = "Pannello non raggiungibile. Controlla indirizzo, porta e protocollo HTTP o HTTPS."
		case 11:
			message = "La pagina di accesso non corrisponde a un Archer NX200."
		case 12:
			message = "Il router ha rifiutato le credenziali locali."
		case 13:
			message = "Il router non ha aperto la sessione. Chiudi eventuali sessioni del pannello e verifica la compatibilità del firmware."
		case 14:
			message = "Accesso riuscito, ma il router non ha restituito i dati del firmware."
		case 16:
			message = "FRITZ!Box non riconosciuto. Verifica porta, accesso TR-064 e permessi utente."
		case 15:
			message = "Certificato HTTPS del router non verificabile."
		}
	}
	return message
}
