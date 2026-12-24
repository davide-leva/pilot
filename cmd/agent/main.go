package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"pilot/internal/agents"
	"syscall"
	"time"
)

func main() {
	address := flag.String("server", "127.0.0.1:8091", "Indirizzo gRPC di Pilot")
	path := flag.String("identity", ".pilot-agent/identity.json", "File di identità privato")
	assistant := flag.Bool("assistant-console", false, "Abilita il terminale limitato dell’account pilot-ai")
	shell := flag.String("assistant-shell", "", "Account Linux locale per Full Access. Consente comandi shell su questo host")
	console := flag.Bool("console", false, "Abilita la console interattiva con autenticazione Linux")
	register := flag.Bool("register", false, "Leggi il codice monouso da stdin")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pair, err := agents.Load(*path)
	if errors.Is(err, os.ErrNotExist) && *register {
		if e := os.MkdirAll(filepath.Dir(*path), 0700); e != nil {
			log.Fatal(e)
		}
		name, e := os.Hostname()
		if e != nil {
			log.Fatal(e)
		}
		if info, e := os.Stdin.Stat(); e == nil && info.Mode()&os.ModeCharDevice != 0 {
			log.Print("Incolla il codice di registrazione e premi Invio")
		}
		input := bufio.NewScanner(os.Stdin)
		if !input.Scan() {
			log.Fatal("codice mancante")
		}
		timeout, cancel := context.WithTimeout(ctx, 15*time.Second)
		pair, err = agents.Enroll(timeout, *address, input.Text(), name)
		cancel()
		if err == nil {
			err = pair.Save(*path)
		}
	}
	if err != nil {
		log.Fatal(err)
	}
	conn, err := agents.Dial(*address, pair)
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()
	for ctx.Err() == nil {
		err = agents.Stream(ctx, conn, *console, *assistant, *shell)
		if ctx.Err() != nil {
			return
		}
		log.Printf("Stream interrotto (%v), riconnessione tra 3 secondi", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}
