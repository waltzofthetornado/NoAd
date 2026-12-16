package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeLegacyRootCA(t *testing.T, dir string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(12345),
		Subject:               pkix.Name{CommonName: "NoAd Root CA", Organization: []string{"NoAd"}},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	certs := filepath.Join(dir, "certs")
	if err := os.MkdirAll(certs, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(caCertPath(dir), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0644); err != nil {
		t.Fatal(err)
	}
	keyBytes := x509.MarshalPKCS1PrivateKey(key)
	if err := os.WriteFile(caKeyPath(dir), pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: keyBytes}), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(certs, "ca.hash"), []byte(subjectHashOld(cert.RawSubject)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureCARotatesLegacyRoot(t *testing.T) {
	oldRoot := userCAStoreRoot
	userCAStoreRoot = t.TempDir()
	t.Cleanup(func() { userCAStoreRoot = oldRoot })

	dir := t.TempDir()
	writeLegacyRootCA(t, dir)
	before := loadCAInfo(dir)
	if !before.Exists {
		t.Fatal("legacy CA should be loadable")
	}
	if _, err := loadCertAuthority(dir); err == nil {
		t.Fatal("legacy pathLen=0 root should not produce a usable authority")
	}

	info, err := ensureCA(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.FingerprintSHA256 == before.FingerprintSHA256 {
		t.Fatal("legacy root was not rotated")
	}
	rootData, err := os.ReadFile(caCertPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	root, err := parseCertPEM(rootData)
	if err != nil {
		t.Fatal(err)
	}
	if !canSignIntermediate(root) {
		t.Fatal("new root cannot sign an intermediate")
	}
	ca, err := loadCertAuthority(dir)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := ca.Leaf("rotated.example.test")
	if err != nil {
		t.Fatal(err)
	}
	if len(leaf.Certificate) != 2 {
		t.Fatalf("leaf chain length=%d", len(leaf.Certificate))
	}
}

func TestCAUserStoreAndIntermediateChain(t *testing.T) {
	oldRoot := userCAStoreRoot
	userCAStoreRoot = t.TempDir()
	t.Cleanup(func() { userCAStoreRoot = oldRoot })

	dir := t.TempDir()
	info, err := ensureCA(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.UserTrusted {
		t.Fatal("user store should not be trusted before install")
	}

	interData, err := os.ReadFile(caIntermediateCertPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	inter, err := parseCertPEM(interData)
	if err != nil {
		t.Fatal(err)
	}
	name := subjectHashOld(inter.RawSubject) + ".0"
	for _, uid := range []string{"0", "10"} {
		store := filepath.Join(userCAStoreRoot, uid, "cacerts-added")
		if err := os.MkdirAll(store, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(store, name), interData, 0644); err != nil {
			t.Fatal(err)
		}
	}
	fresh := loadCAInfo(dir)
	if !fresh.UserTrusted {
		t.Fatal("user store intermediate was not detected")
	}

	ca, err := loadCertAuthority(dir)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := ca.Leaf("store.example.test")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := x509.ParseCertificate(leaf.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Issuer.CommonName != "NoAd Intermediate CA" {
		t.Fatalf("leaf issuer=%q", parsed.Issuer.CommonName)
	}
	rootData, err := os.ReadFile(caCertPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(rootData) {
		t.Fatal("cannot parse root")
	}
	intermediates := x509.NewCertPool()
	intermediates.AddCert(inter)
	if _, err := parsed.Verify(x509.VerifyOptions{
		DNSName:       "store.example.test",
		Roots:         roots,
		Intermediates: intermediates,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}); err != nil {
		t.Fatalf("leaf chain does not verify: %v", err)
	}
}

func TestAutoBypassPersistence(t *testing.T) {
	dir := t.TempDir()
	e := &ProxyEngine{dataDir: dir, mitmAutoBypass: make(map[string]time.Time)}
	e.temporarilyBypassMITM("pinned.test.example")
	if !e.mitmAutoBypassed("pinned.test.example") {
		t.Fatal("new auto-bypass missing from memory")
	}
	data, err := os.ReadFile(e.autoBypassFilePath())
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]time.Time
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if until, ok := saved["pinned.test.example"]; !ok || !until.After(time.Now()) {
		t.Fatalf("saved auto-bypass=%v", saved)
	}

	e2 := &ProxyEngine{dataDir: dir, mitmAutoBypass: make(map[string]time.Time)}
	e2.loadAutoBypass()
	if !e2.mitmAutoBypassed("pinned.test.example") {
		t.Fatal("auto-bypass was not restored after restart")
	}
}

func TestClientHelloMirroringPlan(t *testing.T) {
	info := clientHelloInfo{
		LegacyVersion:     tls.VersionTLS12,
		SupportedVersions: []uint16{tls.VersionTLS12},
		CipherSuites: []uint16{
			tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256,
			tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256,
		},
		ALPN: []string{"http/1.1", "h2"},
	}
	if !info.mirrorTLSCompatible() {
		t.Fatal("TLS 1.2 ECDHE_ECDSA client should be mirror-compatible")
	}
	cfg := info.mirrorTLSConfig(&tls.Certificate{})
	if cfg.MinVersion != tls.VersionTLS12 || cfg.MaxVersion != tls.VersionTLS12 {
		t.Fatalf("version range=%x-%x", cfg.MinVersion, cfg.MaxVersion)
	}
	if len(cfg.CipherSuites) != 1 || cfg.CipherSuites[0] != tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256 {
		t.Fatalf("cipher suites=%x", cfg.CipherSuites)
	}
	if len(cfg.NextProtos) != 2 || cfg.NextProtos[0] != "http/1.1" || cfg.NextProtos[1] != "h2" {
		t.Fatalf("next protocols=%v", cfg.NextProtos)
	}

	info13 := clientHelloInfo{
		LegacyVersion:     tls.VersionTLS12,
		SupportedVersions: []uint16{tls.VersionTLS13, tls.VersionTLS12},
		CipherSuites:      []uint16{tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256},
	}
	cfg13 := info13.mirrorTLSConfig(&tls.Certificate{})
	if cfg13.MinVersion != tls.VersionTLS12 || cfg13.MaxVersion != tls.VersionTLS13 {
		t.Fatalf("TLS 1.3-capable range=%x-%x", cfg13.MinVersion, cfg13.MaxVersion)
	}

	if (clientHelloInfo{LegacyVersion: tls.VersionTLS11}).mirrorTLSCompatible() {
		t.Fatal("TLS 1.1-only client must not be mirror-compatible")
	}
	rsaOnly := clientHelloInfo{
		LegacyVersion:     tls.VersionTLS12,
		SupportedVersions: []uint16{tls.VersionTLS12},
		CipherSuites:      []uint16{tls.TLS_RSA_WITH_AES_128_GCM_SHA256},
	}
	if rsaOnly.mirrorTLSCompatible() {
		t.Fatal("TLS 1.2 RSA-only client cannot use an ECDSA leaf")
	}
	if !(clientHelloInfo{}).mirrorTLSCompatible() {
		t.Fatal("zero-value synthetic hello should remain compatible")
	}
	versions, err := parseSupportedVersionsExtension([]byte{4, 0x03, 0x04, 0x03, 0x03})
	if err != nil || len(versions) != 2 || versions[0] != tls.VersionTLS13 || versions[1] != tls.VersionTLS12 {
		t.Fatalf("parsed versions=%x err=%v", versions, err)
	}
}

func TestMITMClientTLS12Negotiation(t *testing.T) {
	dir := t.TempDir()
	if _, err := ensureCA(dir); err != nil {
		t.Fatal(err)
	}
	ca, err := loadCertAuthority(dir)
	if err != nil {
		t.Fatal(err)
	}
	eng, _, upstream, plainUpstream := newEngineTest(t, "mitm", NewHostSet(nil, nil), &URLRuleSet{}, ca)
	defer eng.Close()
	defer upstream.Close()
	defer plainUpstream.Close()

	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, "tcp", "127.0.0.1:19443", &tls.Config{
		ServerName:   "normal.test.example",
		RootCAs:      loadTestCA(t, dir),
		MinVersion:   tls.VersionTLS12,
		MaxVersion:   tls.VersionTLS12,
		CipherSuites: []uint16{tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256},
		NextProtos:   []string{"http/1.1"},
	})
	if err != nil {
		t.Fatalf("TLS 1.2 mirror handshake: %v", err)
	}
	st := conn.ConnectionState()
	_ = conn.Close()
	if st.Version != tls.VersionTLS12 {
		t.Fatalf("negotiated TLS version=%x want TLS 1.2", st.Version)
	}
	if st.CipherSuite != tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256 {
		t.Fatalf("negotiated cipher=%x", st.CipherSuite)
	}
}
