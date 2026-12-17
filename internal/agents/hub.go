package agents

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"
	pb "pilot/api/proto"
	"pilot/internal/inventory"
	"pilot/internal/logs"
	"pilot/internal/operations"
)

type Hub struct {
	deployments dispatch
	pb.UnimplementedAgentsServer
	LogsBroker *logs.Broker
	consoles   consoleRegistry
	db         *sql.DB
	ca         *x509.Certificate
	key        ed25519.PrivateKey
}

func New(db *sql.DB, path string) (*Hub, *grpc.Server, error) {
	pair, err := authority(path)
	if err != nil {
		return nil, nil, err
	}
	ca, err := x509.ParseCertificate(pair.DER)
	if err != nil {
		return nil, nil, err
	}
	if len(pair.Key) != ed25519.PrivateKeySize {
		return nil, nil, errors.New("invalid CA key")
	}
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	cert := template(ServerName)
	cert.DNSNames = []string{ServerName}
	cert.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
	der, err := x509.CreateCertificate(rand.Reader, cert, ca, pub, pair.Key)
	if err != nil {
		return nil, nil, err
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{KeyPair{DER: der, Key: key}.TLS()}, ClientCAs: roots, ClientAuth: tls.VerifyClientCertIfGiven}
	s := grpc.NewServer(grpc.Creds(credentials.NewTLS(cfg)), grpc.MaxRecvMsgSize(4<<20))
	h := &Hub{LogsBroker: logs.New(nil), db: db, ca: ca, key: pair.Key}
	pb.RegisterAgentsServer(s, h)
	return h, s, nil
}

type Invitation struct {
	Code    string    `json:"code"`
	Expires time.Time `json:"expires_at"`
}

func (h *Hub) Invite(ctx context.Context) (Invitation, error) {
	token := rand.Text()
	digest := sha256.Sum256([]byte(token))
	var inv Invitation
	inv.Code = base64.RawURLEncoding.EncodeToString(h.ca.Raw) + "." + token
	err := h.db.QueryRowContext(ctx, `WITH expired AS (DELETE FROM enrollment_tokens WHERE expires_at<=now())
 INSERT INTO enrollment_tokens VALUES ($1,now()+interval '10 minutes') RETURNING expires_at`, digest[:]).Scan(&inv.Expires)
	return inv, err
}

var unavailable = status.Error(codes.Unavailable, "registrazione o database non disponibile")
var denied = status.Error(codes.Unauthenticated, "identità o codice non valido")

func (h *Hub) Register(ctx context.Context, r *pb.Registration) (*pb.Identity, error) {
	name := strings.TrimSpace(r.Hostname)
	csr, err := x509.ParseCertificateRequest(r.CsrDer)
	if err != nil || csr.CheckSignature() != nil || csr.PublicKeyAlgorithm != x509.Ed25519 || name == "" || len(name) > 255 || strings.ContainsRune(name, 0) {
		return nil, status.Error(codes.InvalidArgument, "richiesta non valida")
	}
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, unavailable
	}
	defer tx.Rollback()
	digest := sha256.Sum256([]byte(r.Token))
	var valid bool
	err = tx.QueryRowContext(ctx, "DELETE FROM enrollment_tokens WHERE digest=$1 AND expires_at>now() RETURNING true", digest[:]).Scan(&valid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, denied
	}
	if err != nil {
		return nil, unavailable
	}
	id := &pb.Identity{AgentId: rand.Text()}
	leaf := template(id.AgentId)
	leaf.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
	id.CertificateDer, err = x509.CreateCertificate(rand.Reader, leaf, h.ca, csr.PublicKey, h.key)
	if err != nil {
		return nil, unavailable
	}
	fingerprint := sha256.Sum256(id.CertificateDer)
	if err = tx.QueryRowContext(ctx, "INSERT INTO hosts(hostname) VALUES($1) RETURNING id", name).Scan(&id.HostId); err != nil {
		return nil, unavailable
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO agents(id,host_id,certificate_hash) VALUES($1,$2,$3)", id.AgentId, id.HostId, fingerprint[:]); err != nil {
		return nil, unavailable
	}
	if tx.Commit() != nil {
		return nil, unavailable
	}
	return id, nil
}

func (h *Hub) Connect(stream grpc.BidiStreamingServer[pb.Heartbeat, pb.Receipt]) error {
	ctx := stream.Context()
	leaf := certificate(ctx)
	if leaf == nil {
		return denied
	}
	fingerprint := sha256.Sum256(leaf.Raw)
	ack := &pb.Receipt{AgentId: leaf.Subject.CommonName}
	for {
		beat, err := stream.Recv()
		if err != nil {
			return err
		}
		if time.Now().After(leaf.NotAfter) {
			return denied
		}
		if beat.Version == "" || len(beat.Version) > 64 || len(beat.Capabilities) > 32 {
			return status.Error(codes.InvalidArgument, "heartbeat non valido")
		}
		caps, _ := json.Marshal(append([]string{}, beat.Capabilities...))
		err = h.db.QueryRowContext(ctx, `UPDATE agents SET last_seen=now(), version=$1,
 capabilities=ARRAY(SELECT jsonb_array_elements_text($2::jsonb))
 WHERE id=$3 AND certificate_hash=$4 RETURNING host_id`, beat.Version, string(caps), ack.AgentId, fingerprint[:]).Scan(&ack.HostId)
		if errors.Is(err, sql.ErrNoRows) {
			return denied
		}
		if err != nil {
			return unavailable
		}
		ack.Command = nil
		if beat.Snapshot != nil {
			if err := inventory.Save(ctx, h.db, ack.HostId, beat.Snapshot); err != nil {
				return status.Error(codes.Internal, "snapshot non salvato")
			}
		}
		if beat.Snapshot != nil && slices.Contains(beat.Capabilities, "logs.v1") {
			h.LogsBroker.Track(ack.HostId, beat.Snapshot)
		}
		if beat.Snapshot != nil && slices.Contains(beat.Capabilities, "docker.control.v1") {
			ack.Command, err = operations.Exchange(ctx, h.db, ack.HostId, ack.AgentId, beat.Result)
			if err != nil {
				return unavailable
			}
		}
		ack.ScanRequested = 0
		if slices.Contains(beat.Capabilities, "docker.update.v1") && beat.Snapshot != nil {
			err = h.db.QueryRowContext(ctx, `UPDATE docker_environments SET scan_completed=CASE WHEN scan_requested=$2 AND available THEN $2 ELSE scan_completed END
   WHERE host_id=$1 AND local_id='local' AND scan_requested>scan_completed AND scan_requested_at>now()-interval '2 minutes'
   RETURNING CASE WHEN scan_requested>scan_completed THEN scan_requested ELSE 0 END`, ack.HostId, beat.ScanCompleted).Scan(&ack.ScanRequested)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return unavailable
			}
		}
		ack.Deployment = nil
		if ack.Command == nil && slices.Contains(beat.Capabilities, "compose.deploy.v1") {
			ack.Deployment = h.deployments.exchange(ack.AgentId, beat.Deployment)
		}
		err = stream.Send(ack)
		if ack.Deployment != nil {
			for _, entry := range ack.Deployment.Environment {
				clear(entry)
			}
		}
		if err != nil {
			return err
		}
	}
}

func (h *Hub) List(ctx context.Context) (json.RawMessage, error) {
	var result json.RawMessage
	err := h.db.QueryRowContext(ctx, `SELECT coalesce(json_agg(row_to_json(a)), '[]') FROM (
 SELECT agents.id,host_id,hostname,version,capabilities,last_seen,
 coalesce(last_seen > now()-interval '30 seconds',false) AS online
 FROM agents JOIN hosts ON hosts.id=host_id ORDER BY host_id) a`).Scan(&result)
	return result, err
}
