package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"
	pb "pilot/api/proto"
	"pilot/internal/agents"
)

type consoleHello struct {
	Conversation, View, Grant, Terminal string
	Token                               string `json:"token"`
	Cols                                uint32 `json:"cols"`
	Rows                                uint32 `json:"rows"`
}

func size(cols, rows uint32) bool { return cols >= 2 && cols <= 1000 && rows >= 1 && rows <= 500 }

func (a api) console(hub *agents.Hub, chats *consoleRegistry) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		host, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
		if err != nil || host <= 0 {
			fail(w, 400, "Host non valido")
			return
		}
		origin, err := url.Parse(r.Header.Get("Origin"))
		if err != nil || !strings.EqualFold(origin.Host, r.Host) || (origin.Scheme != "https" && !(origin.Scheme == "http" && (origin.Hostname() == "localhost" || origin.Hostname() == "127.0.0.1" || origin.Hostname() == "::1"))) {
			fail(w, 403, "Origine non consentita")
			return
		}
		socket, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer socket.CloseNow()
		socket.SetReadLimit(16384)
		ctx, cancel := context.WithTimeout(r.Context(), time.Hour)
		defer cancel()
		write := func(kind websocket.MessageType, data []byte) error {
			deadline, stop := context.WithTimeout(ctx, 5*time.Second)
			defer stop()
			return socket.Write(deadline, kind, data)
		}
		notify := func(key string, value any) error {
			data, _ := json.Marshal(map[string]any{key: value})
			return write(websocket.MessageText, data)
		}
		// Browser WebSockets cannot send an Authorization header. Authenticate in
		// the first frame, before reserving an agent, never in the request URL.
		first, stop := context.WithTimeout(ctx, 5*time.Second)
		kind, data, err := socket.Read(first)
		stop()
		var hello consoleHello
		if err != nil || kind != websocket.MessageText || json.Unmarshal(data, &hello) != nil || hello.Token == "" || !size(hello.Cols, hello.Rows) {
			return
		}
		digest := sha256.Sum256([]byte(hello.Token))
		hello.Token = ""
		var user int64
		valid := func() bool {
			err := a.db.QueryRowContext(ctx, `SELECT u.id FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.token_hash=$1 AND s.expires_at>now() AND u.username='admin'`, digest[:]).Scan(&user)
			return err == nil
		}
		if !valid() {
			notify("expired", true)
			return
		}
		var terminal *agents.Terminal
		if hello.Terminal != "" {
			p := principal{client: "chat", conversation: hello.Conversation, view: hello.View, user: user, session: digest}
			g := chats.lookup(p)
			if g == nil || g.id != hello.Grant || !g.valid(p) {
				notify("error", "Sessione AI non disponibile.")
				return
			}
			terminal, err = g.attach(ctx, host, hello.Terminal)
			if err != nil {
				notify("error", "La console AI è stata chiusa.")
				return
			}
		} else {
			var enabled bool
			err = a.db.QueryRowContext(ctx, `SELECT 'console.v1'=ANY(capabilities) FROM agents WHERE host_id=$1 AND last_seen>now()-interval '30 seconds'`, host).Scan(&enabled)
			if errors.Is(err, sql.ErrNoRows) {
				notify("error", "Host offline o non disponibile.")
				return
			}
			if err != nil {
				notify("error", "Impossibile verificare l’host.")
				return
			}
			if !enabled {
				notify("error", "Console disabilitata. Avvia l’agent sull’host con --console.")
				return
			}
			terminal, err = hub.OpenConsole(ctx, host)
			// An enabled agent may still be reconnecting after a server restart.
			for i := 0; i < 30 && errors.Is(err, agents.ErrConsolePending); i++ {
				select {
				case <-ctx.Done():
					return
				case <-time.After(200 * time.Millisecond):
				}
				terminal, err = hub.OpenConsole(ctx, host)
			}
			if err != nil {
				notify("error", err.Error())
				return
			}
		}
		if !valid() {
			notify("expired", true)
			return
		}
		log.Printf("Console aperta · host=%d amministratore=%d", host, user)
		defer log.Printf("Console chiusa · host=%d amministratore=%d", host, user)
		opening := time.NewTimer(8 * time.Second)
		defer opening.Stop()
		select {
		case terminal.Input <- &pb.TerminalInput{Cols: hello.Cols, Rows: hello.Rows}:
		case <-terminal.Done:
			return
		case <-opening.C:
			return
		case <-ctx.Done():
			return
		}
		input := make(chan *pb.TerminalInput)
		go func() {
			defer close(input)
			for {
				kind, data, err := socket.Read(ctx)
				if err != nil {
					return
				}
				frame := &pb.TerminalInput{}
				if kind == websocket.MessageBinary {
					if len(data) == 0 {
						continue
					}
					frame.Input = data
				} else {
					var resize struct{ Cols, Rows uint32 }
					if json.Unmarshal(data, &resize) != nil || !size(resize.Cols, resize.Rows) {
						return
					}
					frame.Cols, frame.Rows = resize.Cols, resize.Rows
				}
				select {
				case input <- frame:
				case <-ctx.Done():
					return
				}
			}
		}()
		check := time.NewTicker(2 * time.Second)
		defer check.Stop()
		idle := time.NewTimer(15 * time.Minute)
		defer idle.Stop()
		ready := false
		for {
			select {
			case <-ctx.Done():
				return
			case <-opening.C:
				notify("error", "L’agent non ha aperto il terminale.")
				return
			case <-idle.C:
				notify("error", "Sessione chiusa per inattività.")
				return
			case <-terminal.Done:
				socket.Close(websocket.StatusNormalClosure, "")
				return
			case <-check.C:
				if !valid() {
					notify("expired", true)
					return
				}
			case frame, ok := <-input:
				if !ok || !ready {
					return
				}
				if len(frame.Input) > 0 {
					idle.Reset(15 * time.Minute)
				}
				select {
				case terminal.Input <- frame:
				case <-terminal.Done:
					return
				case <-ctx.Done():
					return
				case <-time.After(5 * time.Second):
					return
				}
			case frame := <-terminal.Output:
				if frame.Failed {
					notify("error", "Accesso Linux non disponibile sull’host.")
					return
				}
				if frame.Ready {
					opening.Stop()
					ready = true
					payload, _ := json.Marshal(map[string]any{"ready": true, "account": frame.Account})
					if write(websocket.MessageText, payload) != nil {
						return
					}
				} else if ready && write(websocket.MessageBinary, frame.Output) != nil {
					return
				}
			}
		}
	}
}
