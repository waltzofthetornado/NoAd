package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

type CAInfo struct {
	Exists            bool   `json:"exists"`
	Trusted           bool   `json:"trusted"`
	FingerprintSHA256 string `json:"fingerprint_sha256"`
	Subject           string `json:"subject"`
	SubjectHash       string `json:"subject_hash"`
	NotBefore         int64  `json:"not_before"`
	NotAfter          int64  `json:"not_after"`
	CertPath          string `json:"cert_path"`
	KeyPath           string `json:"key_path"`
}

func caCertPath(dataDir string) string { return filepath.Join(dataDir, "certs", "ca.crt") }
func caKeyPath(dataDir string) string  { return filepath.Join(dataDir, "certs", "ca.key") }

// subjectHashOld returns the OpenSSL legacy X509_NAME_hash_old used by
// Android's TrustedCertificateStore for system CA filenames. Subtree hashes
// are MD5 over the canonical DER encoding of the subject, interpreted as four
// little-endian bytes.
func subjectHashOld(der []byte) string {
	sum := md5.Sum(der)
	v := uint32(sum[0]) | uint32(sum[1])<<8 | uint32(sum[2])<<16 | uint32(sum[3])<<24
	return fmt.Sprintf("%08x", v)
}

func parseCertPEM(data []byte) (*x509.Certificate, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, fmt.Errorf("no PEM block")
	}
	return x509.ParseCertificate(block.Bytes)
}

func parseKeyPEM(data []byte) (any, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, fmt.Errorf("no PEM block")
	}
	switch block.Type {
	case "RSA PRIVATE KEY":
		return x509.ParsePKCS1PrivateKey(block.Bytes)
	case "PRIVATE KEY":
		return x509.ParsePKCS8PrivateKey(block.Bytes)
	case "EC PRIVATE KEY":
		return x509.ParseECPrivateKey(block.Bytes)
	default:
		return nil, fmt.Errorf("unsupported key type %s", block.Type)
	}
}

func newSerial() (*big.Int, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	b[0] &= 0x7f
	n := new(big.Int).SetBytes(b)
	if n.Sign() == 0 {
		n.SetInt64(1)
	}
	return n, nil
}

func createCA(dataDir string) (*CAInfo, error) {
	dir := filepath.Join(dataDir, "certs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	serial, err := newSerial()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "NoAd Root CA", Organization: []string{"NoAd"}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	if err := atomicWrite(caCertPath(dataDir), certPEM, 0644); err != nil {
		return nil, err
	}
	if err := atomicWrite(caKeyPath(dataDir), keyPEM, 0600); err != nil {
		return nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	hash := subjectHashOld(cert.RawSubject)
	_ = atomicWrite(filepath.Join(dir, "ca.hash"), []byte(hash+"\n"), 0600)
	info := caInfoFromCert(dataDir, cert)
	return &info, nil
}

func caInfoFromCert(dataDir string, cert *x509.Certificate) CAInfo {
	sum := sha256.Sum256(cert.Raw)
	hash := subjectHashOld(cert.RawSubject)
	return CAInfo{
		Exists:            true,
		Trusted:           caStoreHasCert(cert),
		FingerprintSHA256: hex.EncodeToString(sum[:]),
		Subject:           cert.Subject.String(),
		SubjectHash:       hash,
		NotBefore:         cert.NotBefore.Unix(),
		NotAfter:          cert.NotAfter.Unix(),
		CertPath:          caCertPath(dataDir),
		KeyPath:           caKeyPath(dataDir),
	}
}

func caStoreHasCert(cert *x509.Certificate) bool {
	name := subjectHashOld(cert.RawSubject) + ".0"
	for _, dir := range []string{apexCAStore, systemCAStore} {
		p := filepath.Join(dir, name)
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		c, err := parseCertPEM(data)
		if err == nil && c.Equal(cert) {
			return true
		}
	}
	return false
}

func ensureCA(dataDir string) (*CAInfo, error) {
	if fileExists(caCertPath(dataDir)) && fileExists(caKeyPath(dataDir)) {
		certData, err := os.ReadFile(caCertPath(dataDir))
		if err != nil {
			return nil, err
		}
		cert, err := parseCertPEM(certData)
		if err != nil {
			return nil, err
		}
		info := caInfoFromCert(dataDir, cert)
		_ = atomicWrite(filepath.Join(dataDir, "certs", "ca.hash"), []byte(info.SubjectHash+"\n"), 0600)
		return &info, nil
	}
	return createCA(dataDir)
}

func loadCAInfo(dataDir string) CAInfo {
	if !fileExists(caCertPath(dataDir)) {
		return CAInfo{Exists: false, Trusted: false, CertPath: caCertPath(dataDir), KeyPath: caKeyPath(dataDir)}
	}
	b, err := os.ReadFile(caCertPath(dataDir))
	if err != nil {
		return CAInfo{Exists: false}
	}
	cert, err := parseCertPEM(b)
	if err != nil {
		return CAInfo{Exists: false}
	}
	return caInfoFromCert(dataDir, cert)
}

func caTrusted(dataDir string) bool {
	info := loadCAInfo(dataDir)
	return info.Exists && info.Trusted
}

type leafEntry struct {
	cert      *x509.Certificate
	tlsCert   tls.Certificate
	expiresAt time.Time
}

type CertAuthority struct {
	cert   *x509.Certificate
	key    any
	mu     sync.Mutex
	leaves map[string]*leafEntry
}

func loadCertAuthority(dataDir string) (*CertAuthority, error) {
	certData, err := os.ReadFile(caCertPath(dataDir))
	if err != nil {
		return nil, err
	}
	keyData, err := os.ReadFile(caKeyPath(dataDir))
	if err != nil {
		return nil, err
	}
	cert, err := parseCertPEM(certData)
	if err != nil {
		return nil, err
	}
	key, err := parseKeyPEM(keyData)
	if err != nil {
		return nil, err
	}
	return &CertAuthority{cert: cert, key: key, leaves: make(map[string]*leafEntry)}, nil
}

func (ca *CertAuthority) Leaf(host string) (*tls.Certificate, error) {
	host = normalizeHost(host)
	if host == "" {
		return nil, fmt.Errorf("empty SNI")
	}
	ca.mu.Lock()
	if e, ok := ca.leaves[host]; ok && time.Now().Before(e.expiresAt.Add(-time.Hour)) {
		ca.mu.Unlock()
		return &e.tlsCert, nil
	}
	ca.mu.Unlock()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := newSerial()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: host},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.AddDate(0, 0, 14),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if ip := net.ParseIP(host); ip != nil {
		tmpl.IPAddresses = []net.IP{ip}
	} else {
		tmpl.DNSNames = []string{host}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		return nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	tlsCert := tls.Certificate{Certificate: [][]byte{der, ca.cert.Raw}, PrivateKey: key}
	_ = keyDER
	entry := &leafEntry{cert: cert, tlsCert: tlsCert, expiresAt: tmpl.NotAfter}
	ca.mu.Lock()
	if len(ca.leaves) > 512 {
		ca.leaves = make(map[string]*leafEntry)
	}
	ca.leaves[host] = entry
	ca.mu.Unlock()
	return &tlsCert, nil
}

func exportCA(dataDir, dest string) (map[string]any, error) {
	if dest == "" {
		return nil, fmt.Errorf("destination is empty")
	}
	b, err := os.ReadFile(caCertPath(dataDir))
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return nil, err
	}
	if err := atomicWrite(dest, b, 0644); err != nil {
		return nil, err
	}
	_ = os.Chown(dest, 1023, 1023)
	for _, c := range [][]string{
		{"restorecon", dest},
		{"/system/bin/toybox", "restorecon", dest},
		{"/data/adb/magisk/busybox", "restorecon", dest},
	} {
		if _, err := exec.LookPath(c[0]); err == nil {
			_ = exec.Command(c[0], c[1:]...).Run()
			break
		}
	}
	return map[string]any{"ok": true, "path": dest, "bytes": len(b)}, nil
}

func caFingerprint(dataDir string) string {
	info := loadCAInfo(dataDir)
	return info.FingerprintSHA256
}
