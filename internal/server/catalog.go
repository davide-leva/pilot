package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	instance "pilot/internal/settings"

	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"golang.org/x/net/idna"
	"pilot/internal/catalog"
	"pilot/internal/operations"
	"pilot/internal/secrets"
)

func bodyJSON(w http.ResponseWriter, r *http.Request, out any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	d.DisallowUnknownFields()
	return d.Decode(out) == nil && d.Decode(new(any)) == io.EOF
}

const serviceSQL = `SELECT id,name,domain,upstream,tls,websocket,docker_env_id,host_id,
 coalesce(resolved_id,docker_container_id) docker_container_id,docker_name,container_state,
 json_build_object('code',CASE WHEN container_state='running' THEN 'running' WHEN container_state IS NOT NULL THEN 'down' ELSE 'unknown' END) status
 FROM service_targets ORDER BY name,id`
const activitiesSQL = `SELECT * FROM (
 SELECT message,occurred_at,'catalog' AS source FROM catalog_events
 UNION ALL SELECT o.action||' · '||e.message,e.occurred_at,'operation' FROM operation_events e JOIN operations o ON o.id=e.operation_id
 UNION ALL SELECT 'Secret · '||action||' · '||ref,occurred_at,'secret' FROM secret_events
 ) events ORDER BY occurred_at DESC LIMIT 25`
const currentProvider = `p.healthy AND p.checked_at>now()-interval '15 minutes'`
const providerSQL = `SELECT CASE WHEN k.kind='npm' THEN $3::boolean ELSE $4::boolean END writable,CASE WHEN k.kind='npm' THEN $5::boolean ELSE $6::boolean END service_writable,k.kind,p.secret_id,s.ref,p.zone,p.checked_at,p.revision,
 CASE WHEN k.kind='npm' THEN $1 ELSE $2 END endpoint,
 CASE WHEN p.kind IS NULL THEN 'unconfigured' WHEN ` + currentProvider + ` AND p.endpoint=CASE WHEN k.kind='npm' THEN $1 ELSE $2 END THEN 'ready' ELSE 'unknown' END status,
 CASE WHEN ` + currentProvider + ` AND p.endpoint=CASE WHEN k.kind='npm' THEN $1 ELSE $2 END THEN
 json_build_object('locations',jsonb_array_length(p.snapshot->'locations'),'redirects',jsonb_array_length(p.snapshot->'redirects'),'streams',jsonb_array_length(p.snapshot->'streams'),'records',jsonb_array_length(p.snapshot->'records'),'routes',jsonb_array_length(p.snapshot->'routes'),'certs',jsonb_array_length(p.snapshot->'certs')) END counts
 FROM (VALUES ('cloudflare'),('npm')) k(kind) LEFT JOIN providers p ON p.kind=k.kind LEFT JOIN secrets s ON s.id=p.secret_id ORDER BY k.kind`

func providerURL(kind string) string {
	if kind == "cloudflare" {
		return catalog.Cloudflare
	}
	if kind == "npm" {
		return strings.TrimRight(instance.Get("PILOT_NPM_URL"), "/")
	}
	return ""
}

func (a api) catalogRoutes(r chi.Router, v *secrets.Vault, engine *operations.Engine) {
	admin := func(f http.HandlerFunc) http.HandlerFunc {
		return a.authorized(func(w http.ResponseWriter, r *http.Request) {
			var ok bool
			if a.db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM users WHERE id=$1 AND username='admin')", r.Context().Value(userKey{})).Scan(&ok) != nil || !ok {
				fail(w, 403, "Accesso riservato all’amministratore")
				return
			}
			f(w, r)
		})
	}
	for path, query := range map[string]string{"/services": serviceSQL, "/activities": activitiesSQL, "/providers": providerSQL} {
		r.Get(path, admin(func(w http.ResponseWriter, r *http.Request) {
			var args []any
			if path == "/providers" {
				args = []any{providerURL("npm"), catalog.Cloudflare, catalog.StaticWritable(providerURL("npm")), catalog.StaticWritable(catalog.Cloudflare), catalog.Writable(providerURL("npm")), catalog.Writable(catalog.Cloudflare)}
			}
			var data []byte
			if a.db.QueryRowContext(r.Context(), "SELECT coalesce(json_agg(items),'[]') FROM ("+query+")items", args...).Scan(&data) != nil {
				unavailable(w)
				return
			}
			w.Write(data)
		}))
	}
	r.Get("/monitor", admin(a.monitoring))
	r.Put("/monitor", admin(a.monitorChange))
	r.Get("/reconcile", admin(a.reconcile))
	r.Get("/projects", admin(a.projectList(v)))
	r.Post("/projects", admin(a.addProject))
	r.Put("/projects/{project}", admin(a.projectEdit))
	r.Post("/projects/{project}/injection", admin(a.verifyInjection(v)))
	if engine != nil {
		r.Get("/operations/recovery", admin(a.recovery))
		r.Post("/operations/recovery", admin(a.recovery))
		r.Post("/projects/{project}/deploy", admin(executor{api: a, vault: v}.deployPlan(engine)))
	}
	r.Post("/projects/{project}/gitea", a.projectHook(v))
	if catalog.Lab {
		r.Post("/lab/gitea/push", a.labPush)
		r.Get("/lab/projects", admin(a.labProjects))
		r.Get("/lab/gitea", admin(func(w http.ResponseWriter, r *http.Request) { a.labGitStatus(w, r, v) }))
	}
	if catalog.StaticWritable(catalog.Cloudflare) {
		r.Post("/reconcile/resources/plan", admin(a.lifecycle(v, false)))
		r.Post("/reconcile/resources/confirm", admin(a.lifecycle(v, true)))
		r.Post("/reconcile/plan", admin(a.providerPlan(v, false)))
		r.Post("/reconcile/confirm", admin(a.providerPlan(v, true)))
		r.Post("/services/{id}/reconcile/plan", admin(a.providerPlan(v, false)))
		r.Post("/services/{id}/reconcile/confirm", admin(a.providerPlan(v, true)))
	}
	r.Put("/reconcile/static", admin(a.editStatic))
	r.Post("/services", admin(a.service))
	r.Post("/services/{id}/publish", admin(a.publishService(v)))
	r.Put("/services/{id}", admin(a.service))
	r.Delete("/services/{id}", admin(a.service))
	r.Put("/providers/{kind}", admin(func(w http.ResponseWriter, r *http.Request) { a.providerConfig(w, r, v) }))
	r.Delete("/providers/{kind}", admin(func(w http.ResponseWriter, r *http.Request) { a.providerConfig(w, r, v) }))
	r.Post("/providers/{kind}/sync", admin(func(w http.ResponseWriter, r *http.Request) { a.syncProvider(w, r, v) }))
	r.Get("/resources/{kind}", admin(a.resources))
	if catalog.Lab {
		r.Put("/lab/fixtures/{kind}", admin(a.resources))
	}
}

func finishCatalog(w http.ResponseWriter, r *http.Request, tx *sql.Tx, message string, id any) {
	if _, err := tx.ExecContext(r.Context(), "INSERT INTO catalog_events(actor_id,message) VALUES($1,$2)", r.Context().Value(userKey{}), message); err != nil || tx.Commit() != nil {
		unavailable(w)
		return
	}
	json.NewEncoder(w).Encode(map[string]any{"id": id})
}

var domainPattern = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?([.][a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$")

func (a api) service(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var id int64
	if r.Method != "POST" {
		id, _ = strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
		if id <= 0 {
			fail(w, 400, "Servizio non valido")
			return
		}
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback()
	var input struct {
		Name, Domain, Upstream string
		TLS, Websocket         bool
		Env                    int64  `json:"docker_env_id"`
		Container              string `json:"docker_container_id"`
	}
	if r.Method == "DELETE" {
		if tx.QueryRowContext(ctx, "DELETE FROM services WHERE id=$1 RETURNING name", id).Scan(&input.Name) != nil {
			fail(w, 404, "Servizio non trovato")
			return
		}
		finishCatalog(w, r, tx, "Servizio rimosso · "+input.Name, id)
		return
	}
	if !bodyJSON(w, r, &input) {
		fail(w, 400, "Dati del servizio non validi")
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	input.Domain = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(input.Domain)), ".")
	if input.Name == "" || len(input.Name) > 120 || len(input.Domain) > 253 || !domainPattern.MatchString(input.Domain) || !catalog.ValidEndpoint(input.Upstream) || (input.Env == 0) != (input.Container == "") {
		fail(w, 400, "Controlla nome, dominio e destinazione HTTP o HTTPS")
		return
	}
	var name, project, service string
	if input.Env != 0 {
		err = tx.QueryRowContext(ctx, `SELECT c->'names'->>0,coalesce(c->'labels'->>'com.docker.compose.project',''),coalesce(c->'labels'->>'com.docker.compose.service','') FROM docker_environments d JOIN agents a USING(host_id) CROSS JOIN jsonb_array_elements(d.containers)c
  WHERE d.id=$1 AND c->>'id'=$2 AND d.available AND d.collected_at>now()-interval '30 seconds' AND a.last_seen>now()-interval '30 seconds'`, input.Env, input.Container).Scan(&name, &project, &service)
		if err != nil {
			fail(w, 409, "Container non disponibile nell’inventario recente")
			return
		}
	}
	args := []any{input.Name, input.Domain, input.Upstream, input.TLS, input.Websocket, input.Env, input.Container, name, project, service}
	query := `INSERT INTO services(name,domain,upstream,tls,websocket,docker_env_id,docker_container_id,docker_name,project,compose_service) VALUES ($1,$2,$3,$4,$5,nullif($6::bigint,0),nullif($7,''),$8,$9,$10) RETURNING id`
	if id > 0 {
		query = `UPDATE services SET name=$1,domain=$2,upstream=$3,tls=$4,websocket=$5,docker_env_id=nullif($6::bigint,0),docker_container_id=nullif($7,''),docker_name=$8,project=$9,compose_service=$10 WHERE id=$11 AND (domain=$2 OR NOT EXISTS(SELECT 1 FROM resource_bindings WHERE service_id=$11)) RETURNING id`
		args = append(args, id)
	}
	if tx.QueryRowContext(ctx, query, args...).Scan(&id) != nil {
		fail(w, 409, "Dominio già presente o servizio con risorse associate. Verifica il catalogo.")
		return
	}
	finishCatalog(w, r, tx, "Servizio salvato · "+input.Name, id)
}

func zoneName(raw string) string {
	name, err := idna.Lookup.ToASCII(strings.TrimSuffix(strings.TrimSpace(raw), "."))
	if err != nil || len(name) > 253 || !strings.Contains(name, ".") || !domainPattern.MatchString(name) {
		return ""
	}
	if _, err := netip.ParseAddr(name); err == nil {
		return ""
	}
	return name
}

func (a api) providerConfig(w http.ResponseWriter, r *http.Request, v *secrets.Vault) {
	kind := chi.URLParam(r, "kind")
	endpoint := providerURL(kind)
	ctx := r.Context()
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback()
	if r.Method == "DELETE" {
		res, err := tx.ExecContext(ctx, "DELETE FROM providers WHERE kind=$1 AND revision=$2", kind, r.Header.Get("If-Match"))
		if err != nil {
			unavailable(w)
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			fail(w, 409, "Configurazione cambiata")
			return
		}
		finishCatalog(w, r, tx, "Provider scollegato · "+kind, kind)
		return
	}
	var input struct {
		Secret         string `json:"secret_id"`
		Zone, Revision string
	}
	if !bodyJSON(w, r, &input) || !catalog.ValidEndpoint(endpoint) || kind == "npm" && input.Zone != "" {
		fail(w, 400, "Controlla endpoint, zona e secret")
		return
	}
	if kind == "cloudflare" && (input.Revision == "" || input.Zone != "") {
		input.Zone = zoneName(input.Zone)
		if input.Zone == "" {
			fail(w, 400, "Inserisci il nome della zona, ad esempio example.com")
			return
		}
	}
	revision := rand.Text()
	query := `INSERT INTO providers(kind,endpoint,zone,secret_id,revision) VALUES($1,$2,$3,$4,$5)`
	args := []any{kind, endpoint, input.Zone, input.Secret, revision}
	if input.Revision != "" {
		query = `UPDATE providers SET secret_id=$4,revision=$5,healthy=false,checked_at=NULL WHERE kind=$1 AND endpoint=$2 AND zone=$3 AND revision=$6`
		args = append(args, input.Revision)
	}
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		fail(w, 409, "Controlla il secret o aggiorna i provider")
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		fail(w, 409, "Scollega il provider prima di cambiare destinazione")
		return
	}
	if kind == "cloudflare" && input.Revision == "" {
		// Resolve against the pending binding. A failed lookup rolls back the
		// connection, leaving no half-configured provider or orphaned secret link.
		token, err := v.ProviderToken(ctx, ctx.Value(userKey{}).(int64), kind, endpoint, revision, tx)
		if err != nil {
			secretError(w, err)
			return
		}
		defer clear(token)
		adapter := catalog.Adapter{Endpoint: endpoint, Token: string(token)}
		id, err := adapter.ResolveZone(ctx, input.Zone)
		if err != nil {
			fail(w, 422, err.Error())
			return
		}
		if _, err = tx.ExecContext(ctx, "UPDATE providers SET zone_id=$1 WHERE kind='cloudflare' AND revision=$2", id, revision); err != nil {
			unavailable(w)
			return
		}
	}
	finishCatalog(w, r, tx, "Provider collegato · "+kind, kind)
}

func (a api) syncProvider(w http.ResponseWriter, r *http.Request, v *secrets.Vault) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	kind := chi.URLParam(r, "kind")
	endpoint := providerURL(kind)
	var zone, zoneID, revision string
	if a.db.QueryRowContext(ctx, "SELECT zone,zone_id,revision FROM providers WHERE kind=$1 AND endpoint=$2", kind, endpoint).Scan(&zone, &zoneID, &revision) != nil {
		fail(w, 409, "Configura il provider")
		return
	}
	token, err := v.ProviderToken(ctx, ctx.Value(userKey{}).(int64), kind, endpoint, revision, nil)
	defer clear(token)
	var snapshot catalog.Snapshot
	if err == nil {
		adapter := catalog.Adapter{Endpoint: endpoint, Token: string(token)}
		if kind == "cloudflare" {
			snapshot, err = adapter.Cloudflare(ctx, zoneID)
			if err == nil && zone == "" {
				zone = zoneName(adapter.ZoneName(ctx, zoneID))
			}
		} else {
			snapshot, err = adapter.NPM(ctx)
		}
	}
	data, _ := json.Marshal(snapshot)
	tx, e := a.db.BeginTx(r.Context(), nil)
	if e != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback()
	res, e := tx.ExecContext(r.Context(), `UPDATE providers SET healthy=$1,checked_at=now(),snapshot=CASE WHEN $1 THEN $2::jsonb ELSE snapshot END,revision=$3,zone=$6 WHERE kind=$4 AND revision=$5`, err == nil, data, rand.Text(), kind, revision, zone)
	if e != nil {
		unavailable(w)
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		fail(w, 409, "Configurazione o inventario cambiato")
		return
	}
	msg := "Inventario aggiornato · "
	if err != nil {
		msg = "Inventario non verificabile · "
	}
	finishCatalog(w, r, tx, msg+kind, kind)
}

func (a api) resources(w http.ResponseWriter, r *http.Request) {
	kind := chi.URLParam(r, "kind")
	provider := "npm"
	switch kind {
	case "records":
		provider = "cloudflare"
	case "certs", "routes", "locations", "redirects", "streams":
	default:
		fail(w, 404, "Risorsa non valida")
		return
	}
	ctx := r.Context()
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback()
	var rev string
	err = tx.QueryRowContext(ctx, `SELECT revision FROM providers p WHERE kind=$1 AND endpoint=$2 AND `+currentProvider+` FOR SHARE`, provider, providerURL(provider)).Scan(&rev)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 409, "Inventario sconosciuto. Verifica il provider e aggiorna i dati.")
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	if r.Method == "GET" {
		var data []byte
		err = tx.QueryRowContext(ctx, `SELECT coalesce(json_agg(item||jsonb_build_object('type',CASE WHEN b.resource IS NULL THEN 'external' WHEN b.service_id IS NULL THEN 'static' ELSE 'managed' END,'service_id',b.service_id,'desired',CASE WHEN b.service_id IS NULL THEN b.desired END,'revision',p.revision)),'[]')
   FROM providers p CROSS JOIN jsonb_array_elements(p.snapshot->$2::text) item LEFT JOIN resource_bindings b ON b.provider=p.kind AND b.kind=$2 AND b.resource=item->>'key' WHERE p.kind=$1`, provider, kind).Scan(&data)
		if err != nil {
			unavailable(w)
			return
		}
		w.Write(data)
		return
	}
	// The isolated laboratory seeds known fixtures before the first exercise.
	if !catalog.Lab {
		fail(w, 403, "La provenienza è assegnata da Pilot")
		return
	}
	var input struct {
		Key, Revision string
		Service       int64 `json:"service_id"`
	}
	if !bodyJSON(w, r, &input) || input.Revision != rev || input.Key == "" || input.Service < 0 {
		fail(w, 409, "Fixture non valida")
		return
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO resource_bindings(provider,kind,resource,service_id,desired)
 SELECT p.kind,$2,$3,nullif($4::bigint,0),item FROM providers p CROSS JOIN jsonb_array_elements(p.snapshot->$2::text) item
 WHERE p.kind=$1 AND item->>'key'=$3 AND (
 ($4=0 AND (($2='locations' AND item->>'domain'='studio.pilot.test') OR ($2='redirects' AND item->>'domain'='www.pilot.test') OR ($2='streams' AND item->>'upstream' LIKE 'studio:%')))
 OR EXISTS(SELECT FROM services s WHERE s.id=$4 AND ((s.domain=coalesce(item->>'domain',item->>'name') AND s.domain LIKE '%.pilot.test') OR ($2='streams' AND item->>'upstream'='gitea:2222' AND s.domain='gitea.pilot.test'))))
 ON CONFLICT DO NOTHING`, provider, kind, input.Key, input.Service)
	if err != nil {
		unavailable(w)
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		fail(w, 409, "Fixture non disponibile")
		return
	}
	finishCatalog(w, r, tx, "Risorsa laboratorio · "+kind, kind)
}
