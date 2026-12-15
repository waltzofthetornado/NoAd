package main

import (
	"crypto/x509"
	"os"
	"path/filepath"
	"sync"
)

var (
	rootPoolOnce sync.Once
	rootPool     *x509.CertPool
)

// systemRootPool returns a certificate pool for verifying upstream TLS
// connections. The backend is built with GOOS=linux, so Go's
// x509.SystemCertPool does not automatically read Android's CA stores. We add
// them explicitly (including the active Conscrypt APEX store on Android 14+).
func systemRootPool() *x509.CertPool {
	rootPoolOnce.Do(func() {
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		for _, dir := range []string{
			"/apex/com.android.conscrypt/cacerts",
			"/system/etc/security/cacerts",
		} {
			appendCertDir(pool, dir)
		}
		rootPool = pool
	})
	return rootPool
}

func appendCertDir(pool *x509.CertPool, dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, ent.Name()))
		if err != nil || len(data) == 0 || len(data) > 1<<20 {
			continue
		}
		if pool.AppendCertsFromPEM(data) {
			continue
		}
		if cert, err := x509.ParseCertificate(data); err == nil {
			pool.AddCert(cert)
		}
	}
}
