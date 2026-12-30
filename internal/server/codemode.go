package server

import (
	"context"
	_ "embed"
	"encoding/json"
	"io"
	"strings"
	"time"

	"github.com/fastschema/qjs"
)

//go:embed codemode.js
var planLibrary string

// Advertise signatures, not full descriptions or JSON schemas. Group the
// common inventory arguments to avoid repeating them across dozens of tools.
func codeInstructions(catalog []object) string {
	var plain, paged, other []string
	names := map[string]bool{}
	for _, entry := range catalog {
		name := entry["name"].(string)
		names[name] = true
		fields, _ := entry["parameters"].(object)["required"].([]string)
		sig := strings.Join(fields, ",")
		switch sig {
		case "resource":
			plain = append(plain, name)
		case "resource,offset":
			paged = append(paged, name)
		default:
			other = append(other, name+"("+sig+")")
		}
	}
	s := `
Usa direttamente execute con una sola funzione JS sincrona () => ... che combina controlli, filtri e piano esplicitamente richiesto. Evita round intermedi. search solo per dettagli mancanti. I metodi pilot.nome({campo:valore}) restituiscono {items,partial,recovery}. resource è stringa, "" elenca. Conserva stale, partial e recovery. Un piano o permesso sospende lo script. Non ripetere scritture.
`
	if len(plain) > 0 {
		s += "(resource): " + strings.Join(plain, " ") + "\n"
	}
	if len(paged) > 0 {
		s += "(resource,offset): " + strings.Join(paged, " ") + "\n"
	}
	s += strings.Join(other, " ")
	if names["host_status"] && names["host_check_plan"] {
		s += `
Per piani inventario usa subito () => plan.refresh(host) che verifica stato e prepara la nuova verifica. host = ID numerico o nome esatto.`
	}
	if names["host_status"] && names["docker_status"] && names["stack_plan"] {
		s += `
Per piani Compose usa direttamente () => plan.stack(action,host,stack). Fa tutte le letture host_status e docker_status necessarie, controlla online, freschezza, unicità e stato prima del piano. action "restart"/"stop" richiede stack in esecuzione, "start" fermo. host = ID numerico, nome esatto o {max:"running"} per il maggior numero di container attivi (min/max, running/total, solo online, parità bloccata). stack = nome esatto o {state:"stopped"} / {state:"running"} per l'unico stack in quello stato. Se bloccato non aggirare il controllo.`
	}
	return s
}

func codeTools() []object {
	schema := object{"type": "object", "properties": object{"code": object{"type": "string"}}, "required": []string{"code"}, "additionalProperties": false}
	return []object{
		{"name": "search", "description": `Run a JS function over authorized tools [{name,description,parameters}]. Example: () => tools.filter(t=>/host|docker/.test(t.name)).map(t=>t.name). Return only relevant schemas. No execution.`, "parameters": schema},
		{"name": "execute", "description": `Run an async JS function in isolation. Example: async () => { const r = await pilot.host_status({resource:""}); return r.items.map(x=>x.name) }. Use pilot.<name>(args) with schemas from search. No network or files. Plans stop execution. Return JSON up to 32 KiB.`, "parameters": schema},
	}
}

type codeDispatch func(modelCall) (observation, bool, error)

// All authority stays in Go. Only JSON crosses the VM boundary. A stopped
// dispatch remains stopped even if JS catches an exception or queues more work.
func runCode(ctx context.Context, call modelCall, catalog []object, dispatch codeDispatch) (out json.RawMessage, stop bool, err error) {
	if call.name != "search" && call.name != "execute" {
		return nil, false, deniedRead
	}
	var args map[string]string
	if json.Unmarshal(call.args, &args) != nil || len(args) != 1 || len(args["code"]) > 16384 || strings.TrimSpace(args["code"]) == "" {
		return nil, false, badRead
	}
	failure := json.RawMessage(`{"error":"JavaScript failed or timed out. Use () => expression or async () => { return value }. Check previous effects before retrying."}`)
	out = failure
	defer func() {
		if recover() != nil {
			out = failure
		}
	}()
	life, cancel := context.WithCancel(ctx)
	defer cancel()
	rt, e := qjs.New(qjs.Option{Context: life, CloseOnContextDone: true, DisableFilesystem: true, Stdout: io.Discard, Stderr: io.Discard, MemoryLimit: 16 << 20, MaxStackSize: 256 << 10})
	if e != nil {
		return nil, false, missingRead
	}
	defer rt.Close()
	vm := rt.Context()
	remaining := 2 * time.Second
	start := time.Now()
	timer := time.AfterFunc(remaining, cancel)
	defer timer.Stop()
	prefix := ""
	if call.name == "search" {
		data, _ := json.Marshal(catalog)
		prefix = "const tools=" + string(data) + ";\n"
	} else {
		allowed := map[string]bool{}
		for _, t := range catalog {
			allowed[t["name"].(string)] = true
		}
		vm.SetFunc("__pilot", func(this *qjs.This) (*qjs.Value, error) {
			a := this.Args()
			if stop || err != nil || life.Err() != nil || len(a) != 2 || !a[0].IsString() || !a[1].IsString() {
				return nil, badRead
			}
			name, raw := a[0].String(), json.RawMessage(a[1].String())
			if !allowed[name] {
				err = deniedRead
				return nil, err
			}
			if len(raw) > 65536 || !json.Valid(raw) {
				return nil, badRead
			}
			// Exclude time spent in Pilot from the JS deadline. The parent
			// context and individual tool deadlines still apply to the call.
			remaining -= time.Since(start)
			if !timer.Stop() || remaining <= 0 {
				cancel()
				return nil, badRead
			}
			var obs observation
			obs, stop, err = dispatch(modelCall{name: name, args: raw})
			start = time.Now()
			timer.Reset(remaining)
			if err != nil || stop {
				return nil, badRead
			}
			data, _ := json.Marshal(obs)
			return vm.NewString(string(data)), nil
		})
		prefix = `const pilot=new Proxy(Object.create(null),{get:(_,name)=>args=>JSON.parse(__pilot(name,JSON.stringify(args)))});` + "\n"
		if allowed["host_check_plan"] || allowed["stack_plan"] {
			prefix += planLibrary
		}
	}
	code := strings.TrimSuffix(strings.TrimSpace(args["code"]), ";")
	val, e := vm.Eval("pilot.js", qjs.Code(prefix+"(async()=>JSON.stringify((await ("+code+"\n)()) ?? null))()"))
	if e != nil || stop || err != nil {
		return
	}
	if val.IsPromise() {
		val, e = val.Await()
	}
	if e != nil || stop || err != nil || !val.IsString() {
		return
	}
	raw := json.RawMessage(val.String())
	if len(raw) > 32768 {
		return json.RawMessage(`{"error":"Result exceeds 32 KiB. Filter or aggregate. Do not repeat writes."}`), false, nil
	}
	if json.Valid(raw) {
		out = raw
	}
	return
}
