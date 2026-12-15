package peerlink

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"math/big"
	"time"
)

// ALPN is the application protocol negotiated on every peerlink TLS 1.3 connection (decision 0048).
const ALPN = "rift/1"

// EphemeralCert builds a fresh 1-hour self-signed Ed25519 certificate containing only the public key.
func EphemeralCert(priv ed25519.PrivateKey, now time.Time) (*tls.Certificate, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return nil, errors.New("invalid Ed25519 private key")
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return nil, fmt.Errorf("serial: %w", err)
	}
	pub := priv.Public().(ed25519.PublicKey)
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		return nil, fmt.Errorf("create cert: %w", err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, fmt.Errorf("parse cert: %w", err)
	}
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv, Leaf: leaf}, nil
}

// verifyPeerCert enforces decision 0048: TLS 1.3, ALPN rift/1, single valid self-signed Ed25519 certificate.
func verifyPeerCert(cs tls.ConnectionState, now time.Time) (ed25519.PublicKey, error) {
	if cs.Version != tls.VersionTLS13 {
		return nil, errors.New("peerlink requires TLS 1.3")
	}
	if cs.NegotiatedProtocol != ALPN {
		return nil, errors.New("peerlink ALPN mismatch")
	}
	if len(cs.PeerCertificates) != 1 {
		return nil, errors.New("peer must present exactly one certificate")
	}
	cert := cs.PeerCertificates[0]
	pub, ok := cert.PublicKey.(ed25519.PublicKey)
	if !ok || len(pub) != ed25519.PublicKeySize {
		return nil, errors.New("peer certificate key must be Ed25519")
	}
	if now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
		return nil, errors.New("peer certificate is outside its validity window")
	}
	if !bytes.Equal(cert.RawIssuer, cert.RawSubject) {
		return nil, errors.New("peer certificate issuer does not match subject")
	}
	if err := cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature); err != nil {
		return nil, fmt.Errorf("peer certificate is not self-signed: %w", err)
	}
	return pub, nil
}

// PeerPubkey extracts the verified Ed25519 public key from a completed TLS 1.3 connection state.
func PeerPubkey(cs *tls.ConnectionState) (ed25519.PublicKey, bool) {
	if cs == nil || !cs.HandshakeComplete || cs.Version != tls.VersionTLS13 || cs.NegotiatedProtocol != ALPN {
		return nil, false
	}
	if len(cs.PeerCertificates) != 1 {
		return nil, false
	}
	pub, ok := cs.PeerCertificates[0].PublicKey.(ed25519.PublicKey)
	if !ok || len(pub) != ed25519.PublicKeySize {
		return nil, false
	}
	return pub, true
}

// ServerTLS returns the hardened mutual TLS 1.3 server configuration (decision 0048).
func ServerTLS(priv ed25519.PrivateKey, nowFn func() time.Time) *tls.Config {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &tls.Config{
		MinVersion:             tls.VersionTLS13,
		MaxVersion:             tls.VersionTLS13,
		CurvePreferences:       []tls.CurveID{tls.X25519MLKEM768, tls.X25519},
		NextProtos:             []string{ALPN},
		ClientAuth:             tls.RequireAnyClientCert,
		SessionTicketsDisabled: true,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			return EphemeralCert(priv, nowFn())
		},
		VerifyConnection: func(cs tls.ConnectionState) error {
			_, err := verifyPeerCert(cs, nowFn())
			return err
		},
	}
}

// ClientTLS returns the hardened mutual TLS 1.3 client configuration bound to expectedPeer (decision 0048).
func ClientTLS(priv ed25519.PrivateKey, expectedPeer ed25519.PublicKey, nowFn func() time.Time) *tls.Config {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &tls.Config{
		MinVersion:             tls.VersionTLS13,
		MaxVersion:             tls.VersionTLS13,
		CurvePreferences:       []tls.CurveID{tls.X25519MLKEM768, tls.X25519},
		NextProtos:             []string{ALPN},
		SessionTicketsDisabled: true,
		ClientSessionCache:     nil,
		// System CAs are deliberately unused; VerifyConnection pins the peer's exact Ed25519 key (decision 0048).
		InsecureSkipVerify: true,
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			return EphemeralCert(priv, nowFn())
		},
		VerifyConnection: func(cs tls.ConnectionState) error {
			pub, err := verifyPeerCert(cs, nowFn())
			if err != nil {
				return err
			}
			if len(expectedPeer) != ed25519.PublicKeySize || subtle.ConstantTimeCompare(pub, expectedPeer) != 1 {
				return errors.New("peer public key mismatch")
			}
			return nil
		},
	}
}
