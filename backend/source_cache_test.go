package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func testSub(name string, urls ...string) Subscription {
	return Subscription{Name: name, URLs: urls, Enabled: true}
}

func hasDomain(domains []string, want string) bool {
	for _, d := range domains {
		if d == want {
			return true
		}
	}
	return false
}

func mustHasDomains(t *testing.T, dataDir string, want ...string) {
	t.Helper()
	domains := loadDomainsFile(filepath.Join(dataDir, hostsFileName))
	for _, d := range want {
		if !hasDomain(domains, d) {
			t.Errorf("active hosts missing %q (domains=%d)", d, len(domains))
		}
	}
}

func mustNotHaveDomains(t *testing.T, dataDir string, unwanted ...string) {
	t.Helper()
	domains := loadDomainsFile(filepath.Join(dataDir, hostsFileName))
	for _, d := range unwanted {
		if hasDomain(domains, d) {
			t.Errorf("active hosts still contains %q", d)
		}
	}
}

func setupCachedSources(t *testing.T, dir string) ([]Subscription, []string, []string) {
	t.Helper()
	subs := []Subscription{
		testSub("Alpha", "https://alpha.example/hosts.txt"),
		testSub("Beta", "https://beta.example/hosts.txt"),
	}
	if _, err := SaveSubscriptions(dir, subs); err != nil {
		t.Fatal(err)
	}
	alpha := []string{"alpha-only.example.com", "shared.example.com"}
	beta := []string{"beta-only.example.com", "shared.example.com"}
	if err := writeSourceCacheDomains(dir, subs[0].URLs, alpha); err != nil {
		t.Fatal(err)
	}
	if err := writeSourceCacheDomains(dir, subs[1].URLs, beta); err != nil {
		t.Fatal(err)
	}
	if err := markSourceCacheReady(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := BuildHosts(dir, false); err != nil {
		t.Fatal(err)
	}
	mustHasDomains(t, dir, "base.example.com", "alpha-only.example.com", "beta-only.example.com", "shared.example.com")
	return subs, alpha, beta
}

func TestSaveSubscriptionsRemovesDeletedRuleSetFromHosts(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, hostsBaseFileName), "0.0.0.0 base.example.com\n")
	subs, alpha, _ := setupCachedSources(t, dir)

	if _, err := SaveSubscriptions(dir, []Subscription{subs[1]}); err != nil {
		t.Fatal(err)
	}
	// SaveSubscriptions itself must rebuild the mounted hosts, without requiring
	// a subsequent hosts update.
	mustHasDomains(t, dir, "base.example.com", "beta-only.example.com", "shared.example.com")
	mustNotHaveDomains(t, dir, alpha[0])
	if _, err := os.Stat(sourceCachePath(dir, sourceCacheKey(subs[0].URLs))); !os.IsNotExist(err) {
		t.Fatalf("deleted rule-set cache still exists (err=%v)", err)
	}
	if _, err := os.Stat(sourceCachePath(dir, sourceCacheKey(subs[1].URLs))); err != nil {
		t.Fatalf("remaining rule-set cache missing: %v", err)
	}
}

func TestSaveSubscriptionsDisableRemovesAndReenableRestores(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, hostsBaseFileName), "0.0.0.0 base.example.com\n")
	subs, _, beta := setupCachedSources(t, dir)
	disabled := subs[1]
	disabled.Enabled = false

	if _, err := SaveSubscriptions(dir, []Subscription{subs[0], disabled}); err != nil {
		t.Fatal(err)
	}
	mustNotHaveDomains(t, dir, beta[0])
	mustHasDomains(t, dir, "alpha-only.example.com", "shared.example.com")
	// The disabled rule set keeps its cache for later re-enable.
	if _, err := os.Stat(sourceCachePath(dir, sourceCacheKey(subs[1].URLs))); err != nil {
		t.Fatalf("disabled rule-set cache was removed: %v", err)
	}

	if _, err := SaveSubscriptions(dir, subs); err != nil {
		t.Fatal(err)
	}
	mustHasDomains(t, dir, "beta-only.example.com")
}

func TestSaveSubscriptionsMigratesLegacyAggregateOnDelete(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, hostsBaseFileName), "0.0.0.0 base.example.com\n")
	var hits int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		_, _ = w.Write([]byte("0.0.0.0 beta-only.example.com\n0.0.0.0 shared.example.com\n"))
	}))
	defer server.Close()
	oldDisable := disableMarkForTests
	disableMarkForTests = true
	defer func() { disableMarkForTests = oldDisable }()

	subs := []Subscription{
		testSub("Alpha", "https://removed.example/hosts.txt"),
		testSub("Beta", server.URL+"/hosts.txt"),
	}
	if _, err := SaveSubscriptions(dir, subs); err != nil {
		t.Fatal(err)
	}
	// Simulate the v1.0.8-and-earlier aggregate cache, with no marker or
	// per-source cache files.
	legacy := renderHostsFile([]string{
		"alpha-only.example.com", "beta-only.example.com", "shared.example.com",
	})
	if err := atomicWrite(dataFile(dir, hostsRemoteFileName), legacy, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := BuildHosts(dir, false); err != nil {
		t.Fatal(err)
	}
	mustHasDomains(t, dir, "alpha-only.example.com", "beta-only.example.com", "base.example.com")
	if sourceCacheReady(dir) {
		t.Fatal("test setup unexpectedly has a source-cache marker")
	}

	if _, err := SaveSubscriptions(dir, []Subscription{subs[1]}); err != nil {
		t.Fatal(err)
	}
	// The remaining enabled rule set is fetched once to establish attribution;
	// the removed rule set has no cache and must disappear from the mount.
	mustHasDomains(t, dir, "base.example.com", "beta-only.example.com", "shared.example.com")
	mustNotHaveDomains(t, dir, "alpha-only.example.com")
	if atomic.LoadInt32(&hits) == 0 {
		t.Fatal("remaining rule set was not fetched during legacy migration")
	}
	if !sourceCacheReady(dir) {
		t.Fatal("source-cache marker was not written after migration")
	}
	if _, err := os.Stat(sourceCachePath(dir, sourceCacheKey(subs[1].URLs))); err != nil {
		t.Fatalf("remaining source cache missing: %v", err)
	}
}

func TestSaveSubscriptionsLegacyDeleteDisabledRuleSet(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, hostsBaseFileName), "0.0.0.0 base.example.com\n")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0.0.0.0 alpha-only.example.com\n"))
	}))
	defer server.Close()
	oldDisable := disableMarkForTests
	disableMarkForTests = true
	defer func() { disableMarkForTests = oldDisable }()

	alpha := testSub("Alpha", server.URL+"/hosts.txt")
	beta := Subscription{Name: "Beta", URLs: []string{"https://disabled.example/hosts.txt"}, Enabled: false}
	if _, err := SaveSubscriptions(dir, []Subscription{alpha, beta}); err != nil {
		t.Fatal(err)
	}
	// Legacy aggregate could still contain rules from a rule set that had been
	// disabled in an older version.
	if err := atomicWrite(dataFile(dir, hostsRemoteFileName), renderHostsFile([]string{
		"alpha-only.example.com", "beta-only.example.com",
	}), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := BuildHosts(dir, false); err != nil {
		t.Fatal(err)
	}
	mustHasDomains(t, dir, "alpha-only.example.com", "beta-only.example.com")

	if _, err := SaveSubscriptions(dir, []Subscription{alpha}); err != nil {
		t.Fatal(err)
	}
	mustHasDomains(t, dir, "alpha-only.example.com", "base.example.com")
	mustNotHaveDomains(t, dir, "beta-only.example.com")
}

func TestSaveSubscriptionsLegacyDeleteFallsBackWhenRemainingFails(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, hostsBaseFileName), "0.0.0.0 base.example.com\n")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "offline", http.StatusBadGateway)
	}))
	defer server.Close()
	oldDisable := disableMarkForTests
	disableMarkForTests = true
	defer func() { disableMarkForTests = oldDisable }()

	subs := []Subscription{
		testSub("Alpha", "https://removed.example/hosts.txt"),
		testSub("Beta", server.URL+"/hosts.txt"),
	}
	if _, err := SaveSubscriptions(dir, subs); err != nil {
		t.Fatal(err)
	}
	if err := atomicWrite(dataFile(dir, hostsRemoteFileName), renderHostsFile([]string{
		"alpha-only.example.com", "beta-only.example.com",
	}), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := BuildHosts(dir, false); err != nil {
		t.Fatal(err)
	}
	mustHasDomains(t, dir, "alpha-only.example.com", "beta-only.example.com")

	if _, err := SaveSubscriptions(dir, []Subscription{subs[1]}); err != nil {
		t.Fatal(err)
	}
	// No remaining source could be fetched. Removing the unattributed legacy
	// aggregate guarantees that the deleted rule set cannot stay mounted.
	mustHasDomains(t, dir, "base.example.com")
	mustNotHaveDomains(t, dir, "alpha-only.example.com", "beta-only.example.com")
	if !sourceCacheReady(dir) {
		t.Fatal("legacy fallback did not retire the aggregate cache")
	}
}

func TestBuildHostsFetchRetainsFailedSourceCache(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, hostsBaseFileName), "0.0.0.0 base.example.com\n")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "bad.txt") {
			http.Error(w, "nope", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte("0.0.0.0 fresh-good.example.com\n"))
	}))
	defer server.Close()
	oldDisable := disableMarkForTests
	disableMarkForTests = true
	defer func() { disableMarkForTests = oldDisable }()

	subs := []Subscription{
		testSub("Good", server.URL+"/good.txt"),
		testSub("Bad", server.URL+"/bad.txt"),
	}
	if _, err := SaveSubscriptions(dir, subs); err != nil {
		t.Fatal(err)
	}
	if err := writeSourceCacheDomains(dir, subs[1].URLs, []string{"cached-bad.example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := markSourceCacheReady(dir); err != nil {
		t.Fatal(err)
	}

	result, err := BuildHosts(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if result.SourcesOK != 1 || result.SourcesFailed != 1 {
		t.Fatalf("unexpected fetch result: %+v", result)
	}
	mustHasDomains(t, dir, "base.example.com", "fresh-good.example.com", "cached-bad.example.com")
	if result.RemoteDomains != 2 {
		t.Fatalf("remote domains=%d want 2", result.RemoteDomains)
	}
}

func TestSourceCacheKeyAndCleanupSafety(t *testing.T) {
	a := sourceCacheKey([]string{" https://b.example/hosts ", "https://a.example/hosts"})
	b := sourceCacheKey([]string{"https://a.example/hosts", "https://b.example/hosts"})
	if a == "" || a != b {
		t.Fatalf("cache keys should be order-independent: %q vs %q", a, b)
	}
	dir := t.TempDir()
	cacheDir := sourceCacheDir(dir)
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(cacheDir, a+".hosts")
	drop := filepath.Join(cacheDir, strings.Repeat("0", 64)+".hosts")
	other := filepath.Join(cacheDir, "README.txt")
	for _, path := range []string{keep, drop, other} {
		if err := os.WriteFile(path, []byte("x\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := cleanupSourceCaches(dir, map[string]struct{}{a: {}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("valid cache was removed: %v", err)
	}
	if _, err := os.Stat(drop); !os.IsNotExist(err) {
		t.Fatalf("orphan cache was not removed: %v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatalf("cleanup touched an unrelated file: %v", err)
	}
}
