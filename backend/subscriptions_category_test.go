package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSubscriptionCategoryNormalize(t *testing.T) {
	block, err := normalizeSubscription(Subscription{URLs: []string{"https://example.com/hosts"}})
	if err != nil {
		t.Fatal(err)
	}
	if block.Category != subscriptionCategoryBlock {
		t.Fatalf("default category = %q, want block", block.Category)
	}

	allow, err := normalizeSubscription(Subscription{
		URLs:     []string{"https://example.com/allow"},
		Category: " ALLOW ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if allow.Category != subscriptionCategoryAllow {
		t.Fatalf("allow category = %q", allow.Category)
	}

	if _, err := normalizeSubscription(Subscription{
		URLs:     []string{"https://example.com/hosts"},
		Category: "other",
	}); err == nil {
		t.Fatal("unknown category should be rejected")
	}
}

func TestParseAllowSourceData(t *testing.T) {
	domains := ParseAllowSourceData([]byte(strings.Join([]string{
		"! comment",
		"# comment",
		"@@||allowed.example.com^",
		"0.0.0.0 hosts.example.org",
		"plain.example.net",
		"||adblock.example.com^",
		"",
	}, "\n")))
	for _, want := range []string{
		"allowed.example.com",
		"hosts.example.org",
		"plain.example.net",
		"adblock.example.com",
	} {
		if !hasDomain(domains, want) {
			t.Errorf("allow source missing %q: %v", want, domains)
		}
	}
}

func TestSourceCacheKeySeparatesCategories(t *testing.T) {
	urls := []string{"https://example.com/list.txt"}
	blockKey := sourceCacheKeyForCategory(subscriptionCategoryBlock, urls)
	allowKey := sourceCacheKeyForCategory(subscriptionCategoryAllow, urls)
	if blockKey == "" || allowKey == "" {
		t.Fatal("source cache keys should not be empty")
	}
	if blockKey != sourceCacheKey(urls) {
		t.Fatal("block cache key must remain the legacy URL-only key")
	}
	if blockKey == allowKey {
		t.Fatal("block and allow cache keys must differ for identical URLs")
	}
	if allowKey != sourceCacheKeyForCategory(subscriptionCategoryAllow, urls) {
		t.Fatal("allow cache key should be deterministic")
	}
}

func TestSaveSubscriptionsWritesCategorySources(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "state"), 0755); err != nil {
		t.Fatal(err)
	}
	saved, err := SaveSubscriptions(dir, []Subscription{
		{
			Name:     "Block List",
			URLs:     []string{"https://example.com/block.txt"},
			Enabled:  true,
			Category: subscriptionCategoryBlock,
		},
		{
			Name:     "Allow List",
			URLs:     []string{"https://example.com/allow.txt"},
			Enabled:  true,
			Category: subscriptionCategoryAllow,
		},
		{
			Name:     "Disabled Allow",
			URLs:     []string{"https://example.com/disabled-allow.txt"},
			Enabled:  false,
			Category: subscriptionCategoryAllow,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 3 || saved[0].Category != subscriptionCategoryBlock ||
		saved[1].Category != subscriptionCategoryAllow {
		t.Fatalf("unexpected saved categories: %+v", saved)
	}

	blockSources, err := os.ReadFile(filepath.Join(dir, sourcesFileName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(blockSources), "Block List") ||
		strings.Contains(string(blockSources), "Allow List") {
		t.Fatalf("unexpected sources.txt content:\n%s", blockSources)
	}

	allowSources, err := os.ReadFile(filepath.Join(dir, sourcesAllowFileName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(allowSources), "Allow List") ||
		strings.Contains(string(allowSources), "Block List") ||
		strings.Contains(string(allowSources), "Disabled Allow") {
		t.Fatalf("unexpected sources-allow.txt content:\n%s", allowSources)
	}

	reloaded, err := LoadSubscriptions(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded) != 3 ||
		reloaded[0].Category != subscriptionCategoryBlock ||
		reloaded[1].Category != subscriptionCategoryAllow ||
		reloaded[2].Enabled {
		t.Fatalf("unexpected reloaded categories: %+v", reloaded)
	}
}

func TestAllowSubscriptionOverridesBlockRules(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "state"), 0755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(dir, hostsBaseFileName),
		"0.0.0.0 base.example.com\n0.0.0.0 allowed.example.com\n0.0.0.0 deep.allowed.example.com\n")
	block := Subscription{
		Name:     "Block",
		URLs:     []string{"https://example.com/block.txt"},
		Enabled:  true,
		Category: subscriptionCategoryBlock,
	}
	allow := Subscription{
		Name:     "Allow",
		URLs:     []string{"https://example.com/allow.txt"},
		Enabled:  true,
		Category: subscriptionCategoryAllow,
	}
	if _, err := SaveSubscriptions(dir, []Subscription{block, allow}); err != nil {
		t.Fatal(err)
	}
	if err := writeSourceCacheDomainsForCategory(
		dir, subscriptionCategoryBlock, block.URLs, []string{"blocked.example.com", "allowed.example.com", "sub.allowed.example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := writeSourceCacheDomainsForCategory(
		dir, subscriptionCategoryAllow, allow.URLs, []string{"allowed.example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := markSourceCacheReady(dir); err != nil {
		t.Fatal(err)
	}
	result, err := BuildHosts(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.AllowDomains != 1 {
		t.Fatalf("allow domains = %d, want 1", result.AllowDomains)
	}
	mustHasDomains(t, dir, "base.example.com", "blocked.example.com")
	mustNotHaveDomains(t, dir, "allowed.example.com", "deep.allowed.example.com", "sub.allowed.example.com")
	generated, err := os.ReadFile(filepath.Join(dir, allowGeneratedFileName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(generated), "allowed.example.com") {
		t.Fatalf("generated allow list missing allowed domain: %s", generated)
	}
	hs, err := loadHostSet(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !hs.Allowed("x.deep.allowed.example.com") || hs.Blocked("x.deep.allowed.example.com") {
		t.Fatal("external allow rule did not apply suffix allow semantics")
	}

	allow.Enabled = false
	if _, err := SaveSubscriptions(dir, []Subscription{block, allow}); err != nil {
		t.Fatal(err)
	}
	mustHasDomains(t, dir, "base.example.com", "blocked.example.com", "allowed.example.com",
		"deep.allowed.example.com", "sub.allowed.example.com")
	generated, err = os.ReadFile(filepath.Join(dir, allowGeneratedFileName))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(generated), "allowed.example.com") {
		t.Fatalf("generated allow list was not cleared after disabling allow subscription: %s", generated)
	}
}

func TestExternalAllowBypassesURLRule(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "state"), 0755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(dir, hostsBaseFileName),
		"0.0.0.0 base.example.com\n0.0.0.0 allowed.example.com\n")
	allow := Subscription{
		Name:     "Allow",
		URLs:     []string{"https://example.com/allow.txt"},
		Enabled:  true,
		Category: subscriptionCategoryAllow,
	}
	if _, err := SaveSubscriptions(dir, []Subscription{allow}); err != nil {
		t.Fatal(err)
	}
	if err := writeSourceCacheDomainsForCategory(
		dir, subscriptionCategoryAllow, allow.URLs, []string{"allowed.example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := markSourceCacheReady(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := BuildHosts(dir, false); err != nil {
		t.Fatal(err)
	}
	hs, err := loadHostSet(dir)
	if err != nil {
		t.Fatal(err)
	}
	rules, err := ParseURLRulesData([]byte("allowed.example.com/ad/*\n"))
	if err != nil {
		t.Fatal(err)
	}
	eng := &ProxyEngine{hosts: hs, urlRules: &URLRuleSet{Rules: rules}}
	req := httptest.NewRequest(http.MethodGet, "http://allowed.example.com/ad/1", nil)
	meta := &connMeta{kind: "https", sni: "allowed.example.com"}
	if eng.filterRequest(meta, "allowed.example.com", req, true) {
		t.Fatal("external allow subscription did not bypass matching URL rule")
	}
}

func TestBuildHostsFetchesBlockAndAllowSources(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "state"), 0755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(dir, hostsBaseFileName), "0.0.0.0 base.example.com\n")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "allow.txt") {
			_, _ = w.Write([]byte("@@||allowed.example.com^\n"))
			return
		}
		_, _ = w.Write([]byte("0.0.0.0 block.example.com\n0.0.0.0 allowed.example.com\n"))
	}))
	defer server.Close()
	oldDisable := disableMarkForTests
	disableMarkForTests = true
	defer func() { disableMarkForTests = oldDisable }()

	if _, err := SaveSubscriptions(dir, []Subscription{
		{
			Name:     "Block",
			URLs:     []string{server.URL + "/block.txt"},
			Enabled:  true,
			Category: subscriptionCategoryBlock,
		},
		{
			Name:     "Allow",
			URLs:     []string{server.URL + "/allow.txt"},
			Enabled:  true,
			Category: subscriptionCategoryAllow,
		},
	}); err != nil {
		t.Fatal(err)
	}

	result, err := BuildHosts(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if result.SourcesTotal != 2 || result.SourcesOK != 2 || result.SourcesFailed != 0 {
		t.Fatalf("unexpected fetch result: %+v", result)
	}
	mustHasDomains(t, dir, "base.example.com", "block.example.com")
	mustNotHaveDomains(t, dir, "allowed.example.com")
}
