package agents

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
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
	"google.golang.org/grpc/peer"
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

// During enrollment the invitation pins the CA. Verify both the pin and
// the server certificate before gRPC can transmit the one-time token.
func enrollmentTLS(pin [sha256.Size]byte) *tls.Config {
	return &tls.Config{ServerName: ServerName, MinVersion: tls.VersionTLS13,
		InsecureSkipVerify: true, // Trust only the pinned CA, never system roots.
		VerifyConnection: func(cs tls.ConnectionState) error {
			chain := cs.PeerCertificates
			if len(chain) != 2 || sha256.Sum256(chain[1].Raw) != pin {
				return errors.New("certificato di Pilot non riconosciuto")
			}
			roots := x509.NewCertPool()
			roots.AddCert(chain[1])
			_, err := chain[0].Verify(x509.VerifyOptions{Roots: roots, DNSName: ServerName})
			return err
		},
	}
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
	var conn *grpc.ClientConn
	compact := len(pair.CA) == sha256.Size
	if compact {
		cfg := enrollmentTLS([sha256.Size]byte(pair.CA))
		conn, err = grpc.NewClient(address, grpc.WithTransportCredentials(credentials.NewTLS(cfg)))
	} else {
		conn, err = Dial(address, pair) // Invitations issued before the upgrade.
	}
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
	var server peer.Peer
	id, err := pb.NewAgentsClient(conn).Register(ctx, &pb.Registration{Hostname: hostname, Token: token, CsrDer: csr}, grpc.Peer(&server))
	if err != nil {
		return pair, err
	}
	if compact {
		info, ok := server.AuthInfo.(credentials.TLSInfo)
		if !ok || len(info.State.PeerCertificates) != 2 {
			return KeyPair{}, errors.New("certificato di Pilot mancante")
		}
		pair.CA = info.State.PeerCertificates[1].Raw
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

func Stream(parent context.Context, conn *grpc.ClientConn, console, assistant bool, shell, deployRoot string, updates *Updater) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	stream, err := pb.NewAgentsClient(conn).Connect(ctx)
	if err != nil {
		return err
	}
	go logClient(ctx, conn)
	go fileClient(ctx, conn)
	caps := []string{"heartbeat.v1", "inventory.v1", "network.v1", "docker.control.v1", "docker.update.v1", "logs.v1", "docker.volumes.v1", "files.v1"}
	if exec.CommandContext(ctx, "docker", "compose", "version").Run() == nil {
		caps = append(caps, "compose.deploy.v1", "compose.deploy.v2", "compose.deploy.v3", "compose.deploy.v4")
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
			if len(caps) >= 27 {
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
			// A missing optional account must never prevent the first heartbeat.
			log.Printf("Shell AI disabilitata per l’account %q: %v", shell, err)
			shell = ""
		} else {
			caps = append(caps, "console.shell.v1")
			if _, err := exec.LookPath("/bin/bash"); err == nil {
				caps = append(caps, "console.shell.pty.v1")
			}
		}
	}
	if console || assistant || shell != "" {
		go consoleClient(ctx, conn, console, assistant, shell)
	}
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	var collector inventory.Collector
	var result *pb.DockerResult
	var volume *pb.VolumeResult
	var updateDigest string
	var commandDone chan *pb.DockerResult
	var scanDone chan map[string]inventory.ImageUpdate
	var requested, completed int64
	const socket = "/var/run/docker.sock"
	first := true
	for {
		watchdog := time.AfterFunc(15*time.Second, cancel)
		snapshot := collector.Collect(ctx)
		err = stream.Send(&pb.Heartbeat{VolumeResult: volume, UpdateId: updates.requestID, UpdateStatus: updates.status, Deployment: deployment, Result: result, Version: updates.version, Capabilities: updates.capabilities(caps), Snapshot: snapshot, ScanCompleted: completed})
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
		volume = nil
		if ack.VolumeCommand != nil {
			if deployed != nil || commandDone != nil {
				volume = &pb.VolumeResult{Id: ack.VolumeCommand.Id, Error: "busy"}
			} else {
				volume = inventory.VolumeAction(ctx, socket, ack.VolumeCommand)
			}
			continue
		}
		if ack.Deployment != nil {
			if deployed != nil || commandDone != nil {
				deployment = &pb.DeployResult{Id: ack.Deployment.Id}
			} else {
				done := make(chan *pb.DeployResult, 1)
				deployed = done
				go func() { done <- compose(ctx, ack.Deployment, deployRoot) }()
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
		updates.request(ack.UpdateId)
		if updates.poll(ctx, ack.AgentUpstream, deployed == nil && commandDone == nil && scanDone == nil) {
			return errors.New("aggiornamento agent in corso")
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
