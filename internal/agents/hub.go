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
	"net"
	"slices"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
	pb "pilot/api/proto"
	"pilot/internal/inventory"
	"pilot/internal/logs"
	"pilot/internal/operations"
)

type Hub struct {
	BeforeDocker func(context.Context, string)
	streams      streamRegistry
	deployments  dispatch
	volumes      volumeDispatch
	files        fileRegistry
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
	chain := KeyPair{DER: der, Key: key}.TLS()
	chain.Certificate = append(chain.Certificate, ca.Raw)
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{chain}, ClientCAs: roots, ClientAuth: tls.VerifyClientCertIfGiven}
	s := grpc.NewServer(grpc.Creds(credentials.NewTLS(cfg)), grpc.MaxRecvMsgSize(4<<20))
	h := &Hub{LogsBroker: logs.New(nil), db: db, ca: ca, key: pair.Key}
	pb.RegisterAgentsServer(s, h)
	return h, s, nil
}

type Invitation struct {
	ID      string    `json:"id,omitempty"`
	Code    string    `json:"code"`
	Expires time.Time `json:"expires_at"`
}

func (h *Hub) InvitationCode(token string) string {
	pin := sha256.Sum256(h.ca.Raw)
	return base64.RawURLEncoding.EncodeToString(pin[:]) + "." + token
}

func (h *Hub) Invite(ctx context.Context) (Invitation, error) {
	token := rand.Text()
	digest := sha256.Sum256([]byte(token))
	var inv Invitation
	inv.Code = h.InvitationCode(token)
	err := h.db.QueryRowContext(ctx, `WITH expired AS (DELETE FROM enrollment_tokens WHERE expires_at<=now())
 INSERT INTO enrollment_tokens VALUES ($1,now()+interval '10 minutes') RETURNING expires_at`, digest[:]).Scan(&inv.Expires)
	return inv, err
}

var unavailable = status.Error(codes.Unavailable, "registrazione o database non disponibile")
var denied = status.Error(codes.Unauthenticated, "identità o codice non valido")

func (h *Hub) Register(ctx context.Context, r *pb.Registration) (*pb.Identity, error) {
	name := strings.TrimSpace(r.Hostname)
	csr, err := x509.ParseCertificateRequest(r.CsrDer)
	if err != nil || csr.CheckSignature() != nil || csr.PublicKeyAlgorithm != x509.Ed25519 || name == "" || strings.HasPrefix(name, ".") || len(name) > 255 || strings.ContainsRune(name, 0) {
		return nil, status.Error(codes.InvalidArgument, "richiesta non valida")
	}
	if net.ParseIP(name) == nil {
		name, _, _ = strings.Cut(name, ".")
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
		// Hold a shared lock until commit so rotation waits for in-flight enrollments.
		err = tx.QueryRowContext(ctx, "SELECT true FROM agent_registration_token WHERE digest=$1 FOR SHARE", digest[:]).Scan(&valid)
	}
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
	if _, err = tx.ExecContext(ctx, "UPDATE setup_invites SET agent_id=$1 WHERE digest=$2", id.AgentId, digest[:]); err != nil {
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
	ctx, release := h.streams.watch(ctx, leaf.Subject.CommonName)
	defer release()
	fingerprint := sha256.Sum256(leaf.Raw)
	var ip string
	if p, ok := peer.FromContext(ctx); ok {
		if addr, ok := p.Addr.(*net.TCPAddr); ok {
			ip = addr.IP.String()
		}
	}
	ack := &pb.Receipt{AgentId: leaf.Subject.CommonName}
	// Recv blocks between heartbeats. Let revocation end the RPC immediately.
	beats := make(chan *pb.Heartbeat)
	ended := make(chan error, 1)
	go func() {
		for {
			beat, err := stream.Recv()
			if err != nil {
				ended <- err
				return
			}
			select {
			case beats <- beat:
			case <-ctx.Done():
				return
			}
		}
	}()
	for {
		var beat *pb.Heartbeat
		select {
		case <-ctx.Done():
			return denied
		case err := <-ended:
			return err
		case beat = <-beats:
		}
		if time.Now().After(leaf.NotAfter) {
			return denied
		}
		if beat.Version == "" || len(beat.Version) > 64 || len(beat.Capabilities) > 32 {
			return status.Error(codes.InvalidArgument, "heartbeat non valido")
		}
		caps, _ := json.Marshal(append([]string{}, beat.Capabilities...))
		err := h.db.QueryRowContext(ctx, `UPDATE agents SET last_seen=now(), version=$1, peer_ip=NULLIF($5,'')::inet,
 capabilities=ARRAY(SELECT jsonb_array_elements_text($2::jsonb)),
 update_status=CASE
  WHEN update_status NOT IN ('queued','checking') THEN update_status
  WHEN update_until <= now() THEN 'expired'
  WHEN version <> $1 THEN 'updated'
  WHEN update_id=$6 AND $7::text IN ('checking','current','missing','failed') THEN $7
  ELSE update_status END
 WHERE id=$3 AND certificate_hash=$4 RETURNING host_id,
 CASE WHEN update_status IN ('queued','checking') THEN update_id ELSE '' END, update_repo`,
			beat.Version, string(caps), ack.AgentId, fingerprint[:], ip, beat.UpdateId, beat.UpdateStatus).Scan(&ack.HostId, &ack.UpdateId, &ack.AgentUpstream)
		if errors.Is(err, sql.ErrNoRows) {
			return denied
		}
		if err != nil {
			return unavailable
		}
		ack.Command = nil
		if ack.UpdateId == "" || !slices.Contains(beat.Capabilities, "agent.manual-update.v1") {
			ack.UpdateId, ack.AgentUpstream = "", ""
		}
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
			if ack.Command != nil && h.BeforeDocker != nil {
				h.BeforeDocker(ctx, ack.Command.Operation)
			}
		}
		ack.ScanRequested = 0
		if slices.Contains(beat.Capabilities, "docker.update.v1") && beat.Snapshot != nil {
			ack.ScanRequested, err = h.imageScan(ctx, ack.HostId, beat.ScanCompleted, ack.Command == nil)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return unavailable
			}
		}
		ack.Deployment = nil
		if ack.Command == nil && slices.Contains(beat.Capabilities, "compose.deploy.v1") {
			ack.Deployment = h.deployments.exchange(ack.AgentId, beat.Deployment, slices.Contains(beat.Capabilities, "compose.deploy.v3"))
		}
		ack.VolumeCommand = h.volumes.exchange(ack.AgentId, beat.VolumeResult, ack.Command == nil && ack.Deployment == nil && slices.Contains(beat.Capabilities, "docker.volumes.v1"))
		if ctx.Err() != nil {
			err = denied
		} else {
			err = stream.Send(ack)
		}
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
 SELECT a.id,i.id AS invitation_id,host_id,hostname,version,capabilities,last_seen,host(peer_ip) AS ip,`+UpdateFields+`,
 (SELECT available FROM docker_environments d WHERE d.host_id=a.host_id AND d.local_id='local') AS docker,
 coalesce(last_seen > now()-interval '30 seconds',false) AS online
 FROM agents a JOIN hosts ON hosts.id=host_id LEFT JOIN setup_invites i ON i.agent_id=a.id ORDER BY host_id) a`).Scan(&result)
	return result, err
}

// SetupInvite rotates just one unclaimed invitation. Registration and rotation
// lock the token first so they cannot both succeed.
func (h *Hub) SetupInvite(ctx context.Context, id string) (Invitation, error) {
	var inv Invitation
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return inv, err
	}
	defer tx.Rollback()
	if id != "" {
		if len(id) < 6 {
			return inv, sql.ErrNoRows
		}
		var old []byte
		if err = tx.QueryRowContext(ctx, "SELECT digest FROM setup_invites WHERE id=$1 AND agent_id IS NULL", id).Scan(&old); err != nil {
			return inv, err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM enrollment_tokens WHERE digest=$1", old); err != nil {
			return inv, err
		}
		var ok bool
		if err = tx.QueryRowContext(ctx, "DELETE FROM setup_invites WHERE id=$1 AND digest=$2 AND agent_id IS NULL RETURNING true", id, old).Scan(&ok); err != nil {
			return inv, err
		}
	} else {
		id = rand.Text()
	}
	token := rand.Text()
	digest := sha256.Sum256([]byte(token))
	inv.Code = h.InvitationCode(token)
	err = tx.QueryRowContext(ctx, `WITH issued AS (INSERT INTO enrollment_tokens VALUES($1,now()+interval '10 minutes') RETURNING expires_at)
 INSERT INTO setup_invites(id,label,digest,expires_at) SELECT $2,$3,$1,expires_at FROM issued RETURNING expires_at`, digest[:], id, "Invito "+id[:6]).Scan(&inv.Expires)
	if err != nil {
		return inv, err
	}
	inv.ID = id
	return inv, tx.Commit()
}
