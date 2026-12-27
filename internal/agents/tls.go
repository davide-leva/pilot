package agents

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"math/big"
	"os"
	"time"
)

const ServerName = "pilot.internal"

type ServiceConfig struct {
	Server           string
	Console          bool
	AssistantConsole bool
	AssistantShell   string
}

type KeyPair struct {
	Service    *ServiceConfig `json:"service,omitempty"`
	DeployRoot string         `json:"deploy_root,omitempty"`
	DER        []byte
	CA         []byte
	Key        ed25519.PrivateKey
}

func (p KeyPair) TLS() tls.Certificate {
	return tls.Certificate{Certificate: [][]byte{p.DER}, PrivateKey: p.Key}
}

func (p KeyPair) Save(path string) error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func template(name string) *x509.Certificate {
	return &x509.Certificate{
		SerialNumber: new(big.Int).SetBytes([]byte(rand.Text()[:18])),
		Subject:      pkix.Name{CommonName: name},
		NotBefore:    time.Now().Add(-time.Minute), NotAfter: time.Now().AddDate(1, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature,
	}
}

func authority(path string) (KeyPair, error) {
	var ca KeyPair
	data, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &ca)
		return ca, err
	}
	if !os.IsNotExist(err) {
		return ca, err
	}
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return ca, err
	}
	t := template("Pilot Agent CA")
	t.IsCA = true
	t.BasicConstraintsValid = true
	t.KeyUsage = x509.KeyUsageCertSign
	t.NotAfter = time.Now().AddDate(10, 0, 0)
	ca.Key = key
	ca.DER, err = x509.CreateCertificate(rand.Reader, t, t, pub, key)
	if err != nil {
		return ca, err
	}
	return ca, ca.Save(path)
}
