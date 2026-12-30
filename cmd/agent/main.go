package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"pilot/internal/agents"
	"strings"
	"syscall"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func main() {
	address := flag.String("server", "127.0.0.1:8091", "Indirizzo gRPC di Pilot")
	path := flag.String("identity", ".pilot-agent/identity.json", "File di identità privato")
	assistant := flag.Bool("assistant-console", false, "Abilita il terminale limitato dell’account pilot-ai")
	shell := flag.String("assistant-shell", "", "Account Linux locale per Full Access. Consente comandi shell su questo host")
	console := flag.Bool("console", false, "Abilita la console interattiva con autenticazione Linux")
	root := flag.String("deploy-root", "/docker", "Directory assoluta degli stack alla registrazione")
	register := flag.Bool("register", false, "Registra una nuova identità con il codice da stdin e conserva una copia della precedente")
	systemd := flag.Bool("systemd", false, "Registra o esegui il servizio systemd del pacchetto Debian")
	flag.Parse()
	if *systemd {
		if os.Geteuid() != 0 || *path != ".pilot-agent/identity.json" {
			log.Fatal("--systemd richiede root e gestisce automaticamente il percorso dell’identità")
		}
		*path = "/var/lib/pilot-agent/identity.json"
		if *register {
			if err := checkService(); err != nil {
				log.Fatalf("Registrazione non avviata, invito non utilizzato: %v", err)
			}
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var pair agents.KeyPair
	var err error
	if *register {
		if !agents.ValidDeployRoot(*root) {
			log.Fatal("Directory di deploy non valida")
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
		pair, err = registerIdentity(*path, func() (agents.KeyPair, error) {
			p, e := agents.Enroll(timeout, *address, input.Text(), name)
			p.DeployRoot = *root
			if *systemd {
				p.Service = &agents.ServiceConfig{Server: *address, Console: *console, AssistantConsole: *assistant, AssistantShell: *shell}
			}
			return p, e
		})
		cancel()
		if status.Code(err) == codes.Unauthenticated {
			log.Fatal("Invito non valido, scaduto o già usato. Genera un nuovo comando da Pilot.")
		}
	} else {
		pair, err = agents.Load(*path)
	}
	if err != nil {
		log.Fatal(err)
	}
	if *systemd {
		if pair.Service == nil || pair.Service.Server == "" {
			log.Fatal("Configurazione del servizio mancante, registrare con --systemd --register")
		}
		if *register {
			if err := activateService(systemctl); err != nil {
				log.Fatalf("Identità salvata. Avvio fallito (%v). Riprova con sudo systemctl enable pilot-agent && sudo systemctl restart pilot-agent", err)
			}
			// Type=exec only confirms that systemd executed the binary. Catch
			// immediate exits (invalid flags, unreadable identity) before reporting success.
			time.Sleep(time.Second)
			if err := systemctl("is-active", "--quiet", "pilot-agent.service"); err != nil {
				log.Fatal("Identità salvata, servizio non attivo. Controlla sudo journalctl -u pilot-agent -n 30. Non è necessario registrare di nuovo l’agent.")
			}
			log.Print("Agent registrato. Servizio attivo, connessione a Pilot da verificare al primo heartbeat.")
			return
		}
		*address, *console = pair.Service.Server, pair.Service.Console
		*assistant, *shell = pair.Service.AssistantConsole, pair.Service.AssistantShell
	}
	conn, err := agents.Dial(*address, pair)
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()
	updates := agents.NewUpdater(*systemd)
	for ctx.Err() == nil {
		err = agents.Stream(ctx, conn, *console, *assistant, *shell, pair.DeployRoot, updates)
		if ctx.Err() != nil {
			return
		}
		if status.Code(err) == codes.Unauthenticated {
			log.Fatalf("Identità %s non accettata. Controlla il server o genera un nuovo invito e usa --register.", *path)
		}
		log.Printf("Stream interrotto (%v), riconnessione tra 3 secondi", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

// Only explicit registration can replace an identity. Stage the new key in
// the same directory so a failed enrollment never invalidates the old file.
func registerIdentity(path string, enroll func() (agents.KeyPair, error)) (agents.KeyPair, error) {
	var empty agents.KeyPair
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return empty, err
	}
	info, err := os.Lstat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return empty, err
	}
	if info != nil && !info.Mode().IsRegular() {
		return empty, fmt.Errorf("usa --identity con un file regolare: %s", path)
	}
	pair, err := enroll()
	if err != nil {
		return empty, err
	}
	if info == nil {
		return pair, pair.Save(path)
	}
	staged := path + ".new-" + rand.Text()
	if err = pair.Save(staged); err != nil {
		return empty, err
	}
	backup := path + ".bak-" + rand.Text()
	if err = os.Link(path, backup); err != nil {
		return empty, fmt.Errorf("nuova identità salvata in %s, copia della precedente non riuscita: %w", staged, err)
	}
	if err = os.Rename(staged, path); err != nil {
		return empty, fmt.Errorf("nuova identità salvata in %s, sostituzione non riuscita: %w", staged, err)
	}
	log.Printf("Identità precedente conservata in %s", backup)
	return pair, nil
}

// Check the effective command, including local overrides and drop-ins.
// Never log ExecStart: an older service may include credentials.
func checkService() error {
	out, err := exec.Command("/usr/bin/systemctl", "show", "--property=ExecStart", "--value", "pilot-agent.service").Output()
	if err != nil {
		return fmt.Errorf("verifica systemd e il pacchetto pilot-agent: %w", err)
	}
	return validateServiceCommand(string(out))
}

func validateServiceCommand(value string) error {
	const expected = "/usr/bin/pilot-agent --systemd"
	if strings.Count(value, "argv[]=") == 1 && strings.Contains(value, "argv[]="+expected+" ;") {
		return nil
	}
	return errors.New("unità pilot-agent.service mancante o incompatibile. Verifica sudo systemctl cat pilot-agent.service e gli override in /etc/systemd/system. Il pacchetto richiede ExecStart=" + expected)
}

func systemctl(args ...string) error {
	cmd := exec.Command("/usr/bin/systemctl", args...)
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func activateService(run func(...string) error) error {
	if err := run("enable", "pilot-agent.service"); err != nil {
		return err
	}
	// A re-registration replaces credentials even when the unit is already active.
	return run("restart", "pilot-agent.service")
}
