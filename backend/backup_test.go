package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func writeBackupFixture(t *testing.T, dir string) backupDocument {
	t.Helper()
	cfg := defaultConfig()
	cfg.Enabled = true
	cfg.VPNCompat = true
	cfg.CleanupIntervalHours = 48
	cfg.DNSUpstreams = []string{"8.8.8.8", " 1.1.1.1:53 ", "2001:4860:4860::8888"}
	if err := SaveConfig(dir, cfg); err != nil {
		t.Fatal(err)
	}
	custom := "# keep this comment\n0.0.0.0 ads.example.com\n0.0.0.0 allowed.example.com\n"
	allow := "# user allowlist\nallowed.example.com\n"
	if err := atomicWrite(dataFile(dir, customHostsFileName), []byte(custom), 0600); err != nil {
		t.Fatal(err)
	}
	if err := atomicWrite(dataFile(dir, allowlistFileName), []byte(allow), 0600); err != nil {
		t.Fatal(err)
	}
	subs := []Subscription{
		{Name: "Block List", URLs: []string{"https://rules.invalid/block.txt", "https://rules.invalid/mirror.txt"}, Enabled: true, Category: "block"},
		{Name: "Allow List", URLs: []string{"https://rules.invalid/allow.txt"}, Enabled: false, Category: "allow"},
	}
	subRaw, _ := json.Marshal(subscriptionStore{Subscriptions: subs})
	if err := atomicWrite(subscriptionsPath(dir), subRaw, 0600); err != nil {
		t.Fatal(err)
	}
	apps := []string{"com.example.video", "com.example.reader"}
	appRaw, _ := json.Marshal(appExcludeStore{Packages: apps})
	if err := atomicWrite(appExcludePath(dir), appRaw, 0600); err != nil {
		t.Fatal(err)
	}
	doc, _, err := BuildBackup(dir)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestBackupBuildValidateRoundtrip(t *testing.T) {
	source := t.TempDir()
	doc := writeBackupFixture(t, source)
	if doc.Format != backupFormat || doc.Version != backupVersion || doc.SourceVersion != Version {
		t.Fatalf("unexpected envelope: %#v", doc)
	}
	if _, err := time.Parse(time.RFC3339, doc.ExportedAt); err != nil {
		t.Fatalf("exported_at = %q: %v", doc.ExportedAt, err)
	}
	wantUpstreams := []string{"8.8.8.8", "1.1.1.1", "[2001:4860:4860::8888]:53"}
	if !reflect.DeepEqual(doc.Config.DNSUpstreams, wantUpstreams) {
		t.Fatalf("upstreams = %#v, want %#v", doc.Config.DNSUpstreams, wantUpstreams)
	}
	if !strings.HasPrefix(doc.Rules.CustomHosts, "# keep this comment\n") {
		t.Fatalf("raw custom rules not preserved: %q", doc.Rules.CustomHosts)
	}
	if len(doc.Subscriptions) != 2 || doc.Subscriptions[1].Category != "allow" ||
		!doc.Subscriptions[0].Enabled || doc.Subscriptions[1].Enabled {
		t.Fatalf("subscriptions not canonical: %#v", doc.Subscriptions)
	}
	if !reflect.DeepEqual(doc.ExcludedPackages, []string{"com.example.reader", "com.example.video"}) {
		t.Fatalf("excluded packages = %#v", doc.ExcludedPackages)
	}
	raw, err := marshalBackup(doc)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"api_key", "Authorization", "Bearer", "hosts.remote", "stats.json"} {
		if bytes.Contains(raw, []byte(forbidden)) {
			t.Fatalf("backup unexpectedly contains %q", forbidden)
		}
	}
	validated, err := ValidateBackup(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(validated.Document, doc) {
		t.Fatalf("roundtrip document differs:\n got %#v\nwant %#v", validated.Document, doc)
	}

	dest := t.TempDir()
	if err := atomicWrite(dataFile(dest, hostsBaseFileName),
		[]byte("0.0.0.0 base.example.com\n0.0.0.0 allowed.example.com\n"), 0644); err != nil {
		t.Fatal(err)
	}
	// A deliberately unresolvable subscription address proves import itself
	// does not fetch it: the only work is local validation and rebuilding.
	start := time.Now()
	restored, _, err := RestoreBackup(dest, raw)
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("local restore unexpectedly took %v", elapsed)
	}
	if !reflect.DeepEqual(restored.Document, doc) {
		t.Fatal("restored normalized snapshot differs")
	}
	loadedCfg := LoadConfig(dest)
	if !reflect.DeepEqual(loadedCfg, doc.Config) {
		t.Fatalf("loaded config = %#v, want %#v", loadedCfg, doc.Config)
	}
	custom, _ := os.ReadFile(dataFile(dest, customHostsFileName))
	if string(custom) != doc.Rules.CustomHosts {
		t.Fatalf("restored custom rules changed: %q", custom)
	}
	allow, _ := os.ReadFile(dataFile(dest, allowlistFileName))
	if string(allow) != doc.Rules.Allowlist {
		t.Fatalf("restored allowlist changed: %q", allow)
	}
	loadedSubs, err := LoadSubscriptions(dest)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(loadedSubs, doc.Subscriptions) {
		t.Fatalf("restored subscriptions = %#v", loadedSubs)
	}
	loadedApps, err := LoadAppExcludePackages(dest)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(loadedApps, doc.ExcludedPackages) {
		t.Fatalf("restored packages = %#v", loadedApps)
	}
	blockSources, err := os.ReadFile(dataFile(dest, sourcesFileName))
	if err != nil || !strings.Contains(string(blockSources), "https://rules.invalid/block.txt") ||
		strings.Contains(string(blockSources), "allow.txt") {
		t.Fatalf("generated block sources = %q, %v", blockSources, err)
	}
	allowSources, err := os.ReadFile(dataFile(dest, sourcesAllowFileName))
	if err != nil || strings.Contains(string(allowSources), "https://rules.invalid/allow.txt") {
		t.Fatalf("generated allow sources = %q, %v", allowSources, err)
	}
	active, err := os.ReadFile(dataFile(dest, hostsFileName))
	if err != nil {
		t.Fatal(err)
	}
	activeText := string(active)
	if !strings.Contains(activeText, "ads.example.com") || !strings.Contains(activeText, "base.example.com") {
		t.Fatalf("active hosts missing custom/base rules:\n%s", activeText)
	}
	if strings.Contains(activeText, "allowed.example.com") {
		t.Fatalf("allowlisted domain leaked into active hosts:\n%s", activeText)
	}
	for _, name := range []string{allowGeneratedFileName, hostsRemoteFileName, filepath.Join("state", hostsMetaFileName), filepath.Join("state", sourceCacheReadyFileName)} {
		if st, err := os.Stat(dataFile(dest, name)); err != nil || !st.Mode().IsRegular() {
			t.Errorf("generated runtime file %s missing: %v", name, err)
		}
	}
}

func validBackupRaw(t *testing.T) ([]byte, map[string]any) {
	t.Helper()
	doc := backupDocument{
		Format: backupFormat, Version: backupVersion, ExportedAt: "2026-12-25T04:00:00Z",
		SourceVersion: Version, Config: defaultConfig(),
		Rules:            backupRules{CustomHosts: "0.0.0.0 ads.example.com\n", Allowlist: "ok.example.com\n"},
		Subscriptions:    []Subscription{{Name: "Test", URLs: []string{"https://rules.invalid/list.txt"}, Enabled: true, Category: "block"}},
		ExcludedPackages: []string{"com.example.app"},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var generic map[string]any
	if err := json.Unmarshal(raw, &generic); err != nil {
		t.Fatal(err)
	}
	return raw, generic
}

func encodedObject(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestBackupValidationRejectsMalformedAndUnsafeFields(t *testing.T) {
	validRaw, base := validBackupRaw(t)
	if _, err := ValidateBackup(validRaw); err != nil {
		t.Fatalf("baseline invalid: %v", err)
	}
	mutations := []struct {
		name string
		raw  []byte
	}{
		{"empty", []byte{}},
		{"not json", []byte("{")},
		{"invalid utf8", []byte{0xff, 0xfe}},
		{"oversize", bytes.Repeat([]byte(" "), maxBackupBytes+1)},
		{"duplicate key", bytes.Replace(validRaw, []byte(`"version":1`), []byte(`"version":1,"version":1`), 1)},
		{"trailing json", append(append([]byte{}, validRaw...), []byte(` {"extra":true}`)...)},
	}
	if string(mutations[4].raw) == string(validRaw) {
		t.Fatal("duplicate-key mutation did not apply")
	}
	if _, err := ValidateBackup(mutations[4].raw); err == nil || !strings.Contains(err.Error(), "重复") {
		t.Fatalf("duplicate key error = %v", err)
	}

	type change func(map[string]any)
	top := func(name string, fn func(m map[string]any)) struct {
		name string
		fn   change
	} {
		return struct {
			name string
			fn   change
		}{name, fn}
	}
	_ = top
	cases := map[string]func(map[string]any){
		"unknown top field": func(m map[string]any) { m["api_key"] = "secret" },
		"missing format":    func(m map[string]any) { delete(m, "format") },
		"wrong format":      func(m map[string]any) { m["format"] = "other" },
		"wrong version":     func(m map[string]any) { m["version"] = 2 },
		"float version":     func(m map[string]any) { m["version"] = 1.5 },
		"missing exported_at": func(m map[string]any) {
			delete(m, "exported_at")
		},
		"invalid exported_at": func(m map[string]any) { m["exported_at"] = "yesterday" },
		"missing source_version": func(m map[string]any) {
			delete(m, "source_version")
		},
		"missing config": func(m map[string]any) { delete(m, "config") },
		"null config":    func(m map[string]any) { m["config"] = nil },
		"missing bool": func(m map[string]any) {
			delete(m["config"].(map[string]any), "enabled")
		},
		"null bool": func(m map[string]any) { m["config"].(map[string]any)["dns_enabled"] = nil },
		"bool as string": func(m map[string]any) {
			m["config"].(map[string]any)["enabled"] = "true"
		},
		"unknown config field": func(m map[string]any) { m["config"].(map[string]any)["future"] = 1 },
		"interval zero": func(m map[string]any) {
			m["config"].(map[string]any)["cleanup_interval_hours"] = 0
		},
		"interval too large": func(m map[string]any) {
			m["config"].(map[string]any)["hosts_update_interval_hours"] = 8761
		},
		"empty upstreams": func(m map[string]any) {
			m["config"].(map[string]any)["dns_upstreams"] = []any{}
		},
		"hostname upstream": func(m map[string]any) {
			m["config"].(map[string]any)["dns_upstreams"] = []any{"dns.google"}
		},
		"DoH upstream": func(m map[string]any) {
			m["config"].(map[string]any)["dns_upstreams"] = []any{"https://1.1.1.1/dns-query"}
		},
		"too many upstreams": func(m map[string]any) {
			m["config"].(map[string]any)["dns_upstreams"] = []any{"1.1.1.1", "1.0.0.1", "8.8.8.8", "8.8.4.4", "9.9.9.9", "149.112.112.112", "101.101.101.101", "208.67.222.222", "208.67.220.220"}
		},
		"missing rules": func(m map[string]any) { delete(m, "rules") },
		"missing custom rule field": func(m map[string]any) {
			delete(m["rules"].(map[string]any), "custom_hosts")
		},
		"unknown rules field": func(m map[string]any) { m["rules"].(map[string]any)["hosts.remote"] = "x" },
		"invalid host rule": func(m map[string]any) {
			m["rules"].(map[string]any)["custom_hosts"] = "not a valid hosts rule\n"
		},
		"oversized rules": func(m map[string]any) {
			m["rules"].(map[string]any)["custom_hosts"] = strings.Repeat("a", maxBackupRuleBytes+1)
		},
		"missing subscriptions": func(m map[string]any) { delete(m, "subscriptions") },
		"null subscriptions":    func(m map[string]any) { m["subscriptions"] = nil },
		"unknown subscription key": func(m map[string]any) {
			sub := m["subscriptions"].([]any)[0].(map[string]any)
			sub["cache"] = "derived.txt"
		},
		"missing subscription enabled": func(m map[string]any) {
			delete(m["subscriptions"].([]any)[0].(map[string]any), "enabled")
		},
		"missing subscription category": func(m map[string]any) {
			delete(m["subscriptions"].([]any)[0].(map[string]any), "category")
		},
		"invalid subscription url": func(m map[string]any) {
			m["subscriptions"].([]any)[0].(map[string]any)["urls"] = []any{"file:///etc/passwd"}
		},
		"invalid subscription category": func(m map[string]any) {
			m["subscriptions"].([]any)[0].(map[string]any)["category"] = "telemetry"
		},
		"missing excluded packages": func(m map[string]any) { delete(m, "excluded_packages") },
		"invalid package":           func(m map[string]any) { m["excluded_packages"] = []any{"bad package"} },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			var m map[string]any
			if err := json.Unmarshal(validRaw, &m); err != nil {
				t.Fatal(err)
			}
			mutate(m)
			if _, err := ValidateBackup(encodedObject(t, m)); err == nil {
				t.Fatalf("ValidateBackup accepted %s", name)
			}
		})
	}
	_ = base
}

func TestRestoreRollbackAfterRebuildFailure(t *testing.T) {
	dir := t.TempDir()
	oldConfig := defaultConfig()
	oldConfig.Enabled = false
	oldConfig.DNSUpstreams = []string{"9.9.9.9"}
	oldFiles := map[string][]byte{
		configPath(dir):                                          []byte(oldConfig.Render()),
		dataFile(dir, customHostsFileName):                       []byte("0.0.0.0 old.example.com\n"),
		dataFile(dir, allowlistFileName):                         []byte("old-ok.example.com\n"),
		subscriptionsPath(dir):                                   []byte("{\"subscriptions\":[{\"name\":\"Old\",\"urls\":[\"https://old.invalid/x\"],\"enabled\":true,\"category\":\"block\"}]}"),
		dataFile(dir, sourcesFileName):                           []byte("https://old.invalid/x\n"),
		dataFile(dir, sourcesAllowFileName):                      []byte("# old allow sources\n"),
		appExcludePath(dir):                                      []byte("{\"packages\":[\"com.example.old\"]}"),
		dataFile(dir, allowGeneratedFileName):                    []byte("old-ok.example.com\n"),
		dataFile(dir, hostsFileName):                             []byte("0.0.0.0 old.example.com\n"),
		dataFile(dir, hostsRemoteFileName):                       []byte("0.0.0.0 old-remote.example.com\n"),
		dataFile(dir, filepath.Join("state", hostsMetaFileName)): []byte("{\"old\":true}\n"),
	}
	for path, raw := range oldFiles {
		perm := os.FileMode(0600)
		if strings.HasSuffix(path, hostsFileName) || strings.HasSuffix(path, ".generated.txt") {
			perm = 0644
		}
		if err := atomicWrite(path, raw, perm); err != nil {
			t.Fatal(err)
		}
	}
	oldReady := dataFile(dir, filepath.Join("state", sourceCacheReadyFileName))
	if err := os.Remove(oldReady); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	raw, _ := validBackupRaw(t)
	_, _, err := restoreBackupWith(dir, raw, func(string, bool) (HostsBuildResult, error) {
		return HostsBuildResult{}, errors.New("injected rebuild failure")
	})
	if err == nil || !strings.Contains(err.Error(), "已回滚") {
		t.Fatalf("restore error = %v, want wrapped rollback success", err)
	}
	for path, want := range oldFiles {
		got, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Errorf("old file %s missing after rollback: %v", filepath.Base(path), readErr)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("old file %s changed after rollback:\n got %q\nwant %q", filepath.Base(path), got, want)
		}
	}
	if _, statErr := os.Stat(oldReady); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("source-cache marker created by failed restore was not removed: %v", statErr)
	}

	// Invalid input is rejected before the lock or any managed file is touched.
	if _, _, err := RestoreBackup(dir, []byte(`{"format":"wrong"}`)); err == nil {
		t.Fatal("invalid snapshot accepted")
	}
	for path, want := range oldFiles {
		got, _ := os.ReadFile(path)
		if !bytes.Equal(got, want) {
			t.Errorf("validation failure changed %s", filepath.Base(path))
		}
	}
}

func TestBuildBackupRefusesInvalidLiveConfig(t *testing.T) {
	dir := t.TempDir()
	if err := atomicWrite(configPath(dir), []byte("enabled=not-a-bool\ndns_upstreams=223.5.5.5\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := BuildBackup(dir); err == nil {
		t.Fatal("BuildBackup accepted malformed live config")
	}
}
