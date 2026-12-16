package main

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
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
	UserTrusted       bool   `json:"user_trusted"`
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

func caIntermediateCertPath(dataDir string) string {
	return filepath.Join(dataDir, "certs", "ca-intermediate.crt")
}
func caIntermediateKeyPath(dataDir string) string {
	return filepath.Join(dataDir, "certs", "ca-intermediate.key")
}
func caIntermediateHashPath(dataDir string) string {
	return filepath.Join(dataDir, "certs", "ca-intermediate.hash")
}

// userCAStoreRoot is a variable for tests; on device this is the per-user
// CERTIFICATE_TRUSTED_USER store scanned by Android's TrustedCertificateStore.
var userCAStoreRoot = "/data/misc/user"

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

func subjectKeyID(pub any) ([]byte, error) {
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return nil, err
	}
	var spki struct {
		Algorithm pkix.AlgorithmIdentifier
		PublicKey asn1.BitString
	}
	if _, err := asn1.Unmarshal(der, &spki); err != nil {
		return nil, err
	}
	sum := sha1.Sum(spki.PublicKey.Bytes)
	return sum[:], nil
}

func publicKeyMatches(cert *x509.Certificate, key any) bool {
	signer, ok := key.(crypto.Signer)
	if !ok {
		return false
	}
	want, err := x509.MarshalPKIXPublicKey(cert.PublicKey)
	if err != nil {
		return false
	}
	got, err := x509.MarshalPKIXPublicKey(signer.Public())
	if err != nil {
		return false
	}
	return bytes.Equal(want, got)
}

func canSignIntermediate(cert *x509.Certificate) bool {
	if cert == nil || !cert.IsCA || !cert.BasicConstraintsValid || cert.KeyUsage&x509.KeyUsageCertSign == 0 {
		return false
	}
	// A pathLen constraint of zero permits signing only end-entity
	// certificates. Older NoAd releases generated such a root.
	return !(cert.MaxPathLen == 0 && cert.MaxPathLenZero)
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
	skid, err := subjectKeyID(&key.PublicKey)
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
		MaxPathLen:            1,
		SubjectKeyId:          skid,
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
	if _, _, err := createIntermediateCA(dataDir, cert, key); err != nil {
		return nil, err
	}
	hash := subjectHashOld(cert.RawSubject)
	_ = atomicWrite(filepath.Join(dir, "ca.hash"), []byte(hash+"\n"), 0600)
	info := caInfoFromCert(dataDir, cert)
	return &info, nil
}

func createIntermediateCA(dataDir string, rootCert *x509.Certificate, rootKey any) (*x509.Certificate, any, error) {
	dir := filepath.Join(dataDir, "certs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := newSerial()
	if err != nil {
		return nil, nil, err
	}
	skid, err := subjectKeyID(&key.PublicKey)
	if err != nil {
		return nil, nil, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "NoAd Intermediate CA", Organization: []string{"NoAd"}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.AddDate(5, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
		SubjectKeyId:          skid,
		AuthorityKeyId:        rootCert.SubjectKeyId,
	}
	if len(tmpl.AuthorityKeyId) == 0 {
		if id, err := subjectKeyID(rootCert.PublicKey); err == nil {
			tmpl.AuthorityKeyId = id
		}
	}
	if tmpl.NotAfter.After(rootCert.NotAfter) {
		tmpl.NotAfter = rootCert.NotAfter
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, rootCert, &key.PublicKey, rootKey)
	if err != nil {
		return nil, nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	if err := atomicWrite(caIntermediateCertPath(dataDir), certPEM, 0644); err != nil {
		return nil, nil, err
	}
	if err := atomicWrite(caIntermediateKeyPath(dataDir), keyPEM, 0600); err != nil {
		return nil, nil, err
	}
	hash := subjectHashOld(cert.RawSubject)
	_ = atomicWrite(caIntermediateHashPath(dataDir), []byte(hash+"\n"), 0600)
	return cert, key, nil
}

func caInfoFromCert(dataDir string, cert *x509.Certificate) CAInfo {
	sum := sha256.Sum256(cert.Raw)
	hash := subjectHashOld(cert.RawSubject)
	return CAInfo{
		Exists:            true,
		Trusted:           caStoreHasCert(cert),
		UserTrusted:       caUserStoreHasIntermediate(dataDir),
		FingerprintSHA256: hex.EncodeToString(sum[:]),
		Subject:           cert.Subject.String(),
		SubjectHash:       hash,
		NotBefore:         cert.NotBefore.Unix(),
		NotAfter:          cert.NotAfter.Unix(),
		CertPath:          caCertPath(dataDir),
		KeyPath:           caKeyPath(dataDir),
	}
}

func caUserStoreHasIntermediate(dataDir string) bool {
	b, err := os.ReadFile(caIntermediateCertPath(dataDir))
	if err != nil {
		return false
	}
	cert, err := parseCertPEM(b)
	if err != nil {
		return false
	}
	return caUserStoreHasCert(cert)
}

func caUserStoreHasCert(cert *x509.Certificate) bool {
	name := subjectHashOld(cert.RawSubject) + ".0"
	users, err := os.ReadDir(userCAStoreRoot)
	if err != nil {
		return false
	}
	for _, user := range users {
		if !user.IsDir() {
			continue
		}
		p := filepath.Join(userCAStoreRoot, user.Name(), "cacerts-added", name)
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
		keyData, err := os.ReadFile(caKeyPath(dataDir))
		if err != nil {
			return nil, err
		}
		key, err := parseKeyPEM(keyData)
		if err != nil {
			return nil, err
		}
		if !publicKeyMatches(cert, key) {
			return nil, fmt.Errorf("CA private key does not match certificate")
		}
		if !canSignIntermediate(cert) {
			return createCA(dataDir)
		}
		interCert, interKey, err := loadIntermediateCA(dataDir)
		if err != nil || !publicKeyMatches(interCert, interKey) || interCert.CheckSignatureFrom(cert) != nil {
			if interCert, interKey, err = createIntermediateCA(dataDir, cert, key); err != nil {
				return nil, err
			}
		}
		_ = interKey
		info := caInfoFromCert(dataDir, cert)
		_ = atomicWrite(filepath.Join(dataDir, "certs", "ca.hash"), []byte(info.SubjectHash+"\n"), 0600)
		_ = atomicWrite(caIntermediateHashPath(dataDir), []byte(subjectHashOld(interCert.RawSubject)+"\n"), 0600)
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
	cert             *x509.Certificate
	key              any
	intermediateCert *x509.Certificate
	intermediateKey  any
	mu               sync.Mutex
	leaves           map[string]*leafEntry
}

func loadIntermediateCA(dataDir string) (*x509.Certificate, any, error) {
	certData, err := os.ReadFile(caIntermediateCertPath(dataDir))
	if err != nil {
		return nil, nil, err
	}
	keyData, err := os.ReadFile(caIntermediateKeyPath(dataDir))
	if err != nil {
		return nil, nil, err
	}
	cert, err := parseCertPEM(certData)
	if err != nil {
		return nil, nil, err
	}
	key, err := parseKeyPEM(keyData)
	if err != nil {
		return nil, nil, err
	}
	return cert, key, nil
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
	if !publicKeyMatches(cert, key) {
		return nil, fmt.Errorf("root CA private key does not match certificate")
	}
	interCert, interKey, err := loadIntermediateCA(dataDir)
	if err != nil {
		return nil, err
	}
	if !publicKeyMatches(interCert, interKey) {
		return nil, fmt.Errorf("intermediate CA private key does not match certificate")
	}
	if err := interCert.CheckSignatureFrom(cert); err != nil {
		return nil, fmt.Errorf("intermediate CA is not signed by NoAd root CA: %w", err)
	}
	return &CertAuthority{
		cert:             cert,
		key:              key,
		intermediateCert: interCert,
		intermediateKey:  interKey,
		leaves:           make(map[string]*leafEntry),
	}, nil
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
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.intermediateCert, &key.PublicKey, ca.intermediateKey)
	if err != nil {
		return nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	tlsCert := tls.Certificate{Certificate: [][]byte{der, ca.intermediateCert.Raw}, PrivateKey: key}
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
