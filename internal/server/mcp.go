package server

import (
	"encoding/json"
	"errors"
	"github.com/go-chi/chi/v5"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"
)

var versions = []string{"2025-11-25", "2025-06-18"}

func (o observer) mcpRoutes(r chi.Router, c *mcpConfig) {
	if c == nil {
		r.Handle("/mcp", http.NotFoundHandler())
		return
	}
	r.Get("/.well-known/oauth-protected-resource/mcp", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		scopes := []string{}
		for _, tool := range allTools() {
			scopes = append(scopes, tool.scope)
		}
		json.NewEncoder(w).Encode(object{"resource": c.origin + "/mcp", "authorization_servers": []string{c.issuer}, "scopes_supported": scopes, "bearer_methods_supported": []string{"header"}})
	})
	r.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		if origins := r.Header.Values("Origin"); len(origins) > 1 || len(origins) == 1 && origins[0] != c.origin || !strings.EqualFold("https://"+r.Host, c.origin) {
			w.WriteHeader(403)
			return
		}
		p, status := c.identity(o, r)
		if status != 200 {
			challenge := `Bearer resource_metadata="` + c.origin + `/.well-known/oauth-protected-resource/mcp"`
			if status == 403 {
				challenge += `, error="insufficient_scope"`
			}
			w.Header().Set("WWW-Authenticate", challenge)
			w.WriteHeader(status)
			return
		}
		if r.Method != "POST" {
			w.Header().Set("Allow", "POST")
			w.WriteHeader(405)
			return
		}
		if v := r.Header.Get("MCP-Protocol-Version"); v != "" && !slices.Contains(versions, v) {
			w.WriteHeader(400)
			return
		}
		if typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); typ != "application/json" {
			w.WriteHeader(415)
			return
		}
		var input struct {
			JSONRPC, Method           string
			ID, Params, Result, Error json.RawMessage
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536))
		rpcError := func(code int, msg string) {
			json.NewEncoder(w).Encode(object{"jsonrpc": "2.0", "id": input.ID, "error": object{"code": code, "message": msg}})
		}
		if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF {
			input.ID = nil
			rpcError(-32700, "JSON non valido")
			return
		}
		if input.JSONRPC != "2.0" {
			input.ID = nil
			rpcError(-32600, "Richiesta non valida")
			return
		}
		if input.Method == "" && (input.Result != nil || input.Error != nil) || input.ID == nil && strings.HasPrefix(input.Method, "notifications/") {
			w.WriteHeader(202)
			return
		}
		var id any
		json.Unmarshal(input.ID, &id)
		switch id.(type) {
		case string, float64:
		default:
			input.ID = nil
			rpcError(-32600, "Identificativo non valido")
			return
		}
		var result object
		switch input.Method {
		case "initialize":
			var params struct{ ProtocolVersion string }
			if json.Unmarshal(input.Params, &params) != nil || params.ProtocolVersion == "" {
				rpcError(-32602, "Versione richiesta")
				return
			}
			v := params.ProtocolVersion
			if !slices.Contains(versions, v) {
				v = versions[0]
			}
			result = object{"protocolVersion": v, "capabilities": object{"tools": object{"listChanged": false}}, "serverInfo": object{"name": "pilot-observer", "version": "1.0.0"}}
		case "ping":
			result = object{}
		case "tools/list":
			list := []object{}
			plans := slices.ContainsFunc(p.tools(), func(t readTool) bool { return strings.HasSuffix(t.name, "_plan") })
			for _, t := range codeTools() {
				list = append(list, object{"name": t["name"], "description": t["description"], "inputSchema": t["parameters"], "annotations": object{"readOnlyHint": !plans || t["name"] == "search", "destructiveHint": false, "openWorldHint": false}})
			}
			result = object{"tools": list}
		case "tools/call":
			var params struct {
				Name      string
				Arguments json.RawMessage
			}
			if json.Unmarshal(input.Params, &params) != nil || params.Name == "" {
				rpcError(-32602, "Strumento mancante")
				return
			}
			var catalog []object
			for _, t := range p.tools() {
				catalog = append(catalog, object{"name": t.name, "description": t.description, "parameters": t.schema()})
			}
			left := numberEnv("PILOT_AI_MAX_CALLS", 100, 500)
			var receipt observation
			raw, stopped, err := runCode(r.Context(), modelCall{name: params.Name, args: params.Arguments}, catalog, func(call modelCall) (observation, bool, error) {
				if left == 0 {
					return observation{}, true, toolLimit
				}
				left--
				obs, e := o.read(r.Context(), p, call.name, call.args)
				if strings.HasSuffix(call.name, "_plan") {
					receipt = obs
					return obs, true, e
				}
				return obs, false, e
			})
			if stopped && err == nil {
				raw, _ = json.Marshal(receipt)
			}
			if errors.Is(err, badRead) || errors.Is(err, deniedRead) {
				rpcError(-32602, err.Error())
				return
			}
			if err != nil {
				result = object{"isError": true, "content": []object{{"type": "text", "text": missingRead.Error()}}}
			} else {
				// Keep large numeric IDs intact and wrap non-object JS results for MCP.
				if len(raw) > 0 && raw[0] != '{' {
					raw, _ = json.Marshal(object{"result": raw})
				}
				var status struct{ Error string }
				_ = json.Unmarshal(raw, &status)
				result = object{"isError": status.Error != "", "content": []object{{"type": "text", "text": string(raw)}}, "structuredContent": raw}
			}
		default:
			rpcError(-32601, "Metodo non disponibile")
			return
		}
		json.NewEncoder(w).Encode(object{"jsonrpc": "2.0", "id": input.ID, "result": result})
	})
}
