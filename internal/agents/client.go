package agents

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	pb "pilot/api/proto"
	"pilot/internal/inventory"
)

func Dial(address string, pair KeyPair) (*grpc.ClientConn, error) {
	ca, err := x509.ParseCertificate(pair.CA)
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	cfg := &tls.Config{ServerName: ServerName, MinVersion: tls.VersionTLS13, RootCAs: roots}
	if pair.DER != nil {
		cfg.Certificates = []tls.Certificate{pair.TLS()}
	}
	return grpc.NewClient(address, grpc.WithTransportCredentials(credentials.NewTLS(cfg)))
}

func Enroll(ctx context.Context, address, code, hostname string) (KeyPair, error) {
	var pair KeyPair
	root, token, ok := strings.Cut(strings.TrimSpace(code), ".")
	if !ok || token == "" {
		return pair, errors.New("codice non valido")
	}
	var err error
	pair.CA, err = base64.RawURLEncoding.DecodeString(root)
	if err != nil {
		return pair, err
	}
	conn, err := Dial(address, pair)
	if err != nil {
		return pair, err
	}
	defer conn.Close()
	_, pair.Key, err = ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return pair, err
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, pair.Key)
	if err != nil {
		return pair, err
	}
	id, err := pb.NewAgentsClient(conn).Register(ctx, &pb.Registration{Hostname: hostname, Token: token, CsrDer: csr})
	if err != nil {
		return pair, err
	}
	pair.DER = id.CertificateDer
	return pair, nil
}

func Load(path string) (KeyPair, error) {
	var pair KeyPair
	data, err := os.ReadFile(path)
	if err != nil {
		return pair, err
	}
	if err = json.Unmarshal(data, &pair); err != nil {
		return pair, err
	}
	if len(pair.Key) != ed25519.PrivateKeySize || len(pair.DER) == 0 {
		return pair, errors.New("identità non valida")
	}
	return pair, nil
}

func Stream(parent context.Context, conn *grpc.ClientConn, console, assistant bool, shell string) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	stream, err := pb.NewAgentsClient(conn).Connect(ctx)
	if err != nil {
		return err
	}
	go logClient(ctx, conn)
	caps := []string{"heartbeat.v1", "inventory.v1", "network.v1", "docker.control.v1", "docker.update.v1", "logs.v1"}
	if exec.CommandContext(ctx, "docker", "compose", "version").Run() == nil {
		caps = append(caps, "compose.deploy.v1")
	}
	var deployment *pb.DeployResult
	var deployed chan *pb.DeployResult
	if console {
		caps = append(caps, "console.v1")
	}
	if assistant && assistantCommand() != nil {
		caps = append(caps, "console.assistant.v1")
		entries, _ := os.ReadDir("/usr/local/lib/pilot-console")
		for _, entry := range entries {
			if len(caps) >= 28 {
				break
			}
			if ConsoleTool.MatchString(entry.Name()) && consoleProgram(entry.Name()) {
				caps = append(caps, "console.tool."+entry.Name())
			}
		}
		if consoleProgram("journal-test") {
			caps = append(caps, "console.journal-test.v1")
		}
	} else {
		assistant = false
	}
	if shell != "" {
		if _, err := shellAccount(shell); err != nil {
			return err
		}
		caps = append(caps, "console.shell.v1")
	}
	if console || assistant || shell != "" {
		go consoleClient(ctx, conn, console, assistant, shell)
	}
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	var collector inventory.Collector
	var result *pb.DockerResult
	var updateDigest string
	var commandDone chan *pb.DockerResult
	var scanDone chan map[string]inventory.ImageUpdate
	var requested, completed int64
	const socket = "/var/run/docker.sock"
	first := true
	for {
		watchdog := time.AfterFunc(15*time.Second, cancel)
		snapshot := collector.Collect(ctx)
		err = stream.Send(&pb.Heartbeat{Deployment: deployment, Result: result, Version: "0.8.0", Capabilities: caps, Snapshot: snapshot, ScanCompleted: completed})
		if err != nil {
			watchdog.Stop()
			return err
		}
		ack, err := stream.Recv()
		watchdog.Stop()
		if err != nil {
			return err
		}
		if first {
			log.Printf("Connesso a Pilot, host %d", ack.HostId)
			first = false
		}
		result = nil
		deployment = nil
		if ack.Deployment != nil {
			if deployed != nil || commandDone != nil {
				deployment = &pb.DeployResult{Id: ack.Deployment.Id}
			} else {
				done := make(chan *pb.DeployResult, 1)
				deployed = done
				go func() { done <- compose(ctx, ack.Deployment) }()
			}
		}
		if ack.Command != nil && commandDone == nil {
			var plan inventory.UpdatePlan
			json.Unmarshal(ack.Command.UpdatePlan, &plan)
			updateDigest = plan.Digest
			done := make(chan *pb.DockerResult, 1)
			commandDone = done
			go func() { done <- inventory.Execute(ctx, socket, ack.Command) }()
		}
		if ack.ScanRequested > completed && scanDone == nil && commandDone == nil {
			requested = ack.ScanRequested
			done := make(chan map[string]inventory.ImageUpdate, 1)
			scanDone = done
			go func() { done <- inventory.ScanImages(ctx, socket, snapshot) }()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case deployment = <-deployed:
			deployed = nil
		case result = <-commandDone:
			commandDone = nil
			if result.Success && updateDigest != "" {
				if collector.Images == nil {
					collector.Images = map[string]inventory.ImageUpdate{}
				}
				collector.Images[result.Replacement] = inventory.ImageUpdate{Checked: time.Now(), Current: updateDigest, Latest: updateDigest}
			}
		case collector.Images = <-scanDone:
			completed = requested
			scanDone = nil
		case <-tick.C:
		}
	}
}
