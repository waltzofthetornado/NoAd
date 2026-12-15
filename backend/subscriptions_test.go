package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSubscriptionNormalize(t *testing.T) {
	sub, err := normalizeSubscription(Subscription{
		URLs: []string{
			" https://example.com/hosts ",
			"https://example.com/hosts",
			"http://mirror.example.org/hosts",
		},
		Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if sub.Name != "example.com" {
		t.Fatalf("default name = %q, want example.com", sub.Name)
	}
	if len(sub.URLs) != 2 {
		t.Fatalf("deduped URLs = %v, want 2", sub.URLs)
	}

	if _, err := normalizeSubscription(Subscription{URLs: []string{"ftp://example.com/hosts"}}); err == nil {
		t.Fatal("ftp URL should be rejected")
	}
	if _, err := normalizeSubscription(Subscription{URLs: []string{"https://example.com/a b"}}); err == nil {
		t.Fatal("whitespace in URL should be rejected")
	}
	if _, err := normalizeSubscription(Subscription{URLs: []string{"https://example.com/a|b"}}); err == nil {
		t.Fatal("pipe in URL should be rejected")
	}
	if _, err := normalizeSubscription(Subscription{}); err == nil {
		t.Fatal("empty subscription should be rejected")
	}
}

func TestLoadSubscriptionsMigratesSources(t *testing.T) {
	dir := t.TempDir()
	content := "# existing rules\n" +
		"https://adaway.org/hosts.txt\n" +
		"https://fastly.jsdelivr.net/gh/badmojr/1Hosts@master/Lite/hosts.txt|" +
		"https://raw.githubusercontent.com/badmojr/1Hosts/master/Lite/hosts.txt\n"
	if err := os.WriteFile(filepath.Join(dir, sourcesFileName), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	subs, err := LoadSubscriptions(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(subs) != 2 {
		t.Fatalf("got %d subscriptions, want 2: %+v", len(subs), subs)
	}
	if subs[0].Name != "AdAway" || len(subs[0].URLs) != 1 || !subs[0].Enabled {
		t.Fatalf("unexpected first subscription: %+v", subs[0])
	}
	if subs[1].Name != "1Hosts Lite" || len(subs[1].URLs) != 2 || !subs[1].Enabled {
		t.Fatalf("unexpected second subscription: %+v", subs[1])
	}
}

func TestSaveSubscriptionsWritesSources(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "state"), 0755); err != nil {
		t.Fatal(err)
	}
	saved, err := SaveSubscriptions(dir, []Subscription{
		{
			Name:    "My Ads",
			URLs:    []string{"https://example.com/a", "https://mirror.example.com/a"},
			Enabled: true,
		},
		{
			Name:    "Disabled",
			URLs:    []string{"https://example.org/b"},
			Enabled: false,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 2 || saved[1].Enabled {
		t.Fatalf("unexpected saved subscriptions: %+v", saved)
	}

	sources, err := os.ReadFile(filepath.Join(dir, sourcesFileName))
	if err != nil {
		t.Fatal(err)
	}
	text := string(sources)
	if !strings.Contains(text, "# My Ads\nhttps://example.com/a | https://mirror.example.com/a\n") {
		t.Fatalf("enabled subscription missing from sources.txt:\n%s", text)
	}
	if strings.Contains(text, "Disabled") || strings.Contains(text, "example.org") {
		t.Fatalf("disabled subscription leaked into sources.txt:\n%s", text)
	}

	reloaded, err := LoadSubscriptions(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded) != 2 || !reloaded[0].Enabled || reloaded[1].Enabled {
		t.Fatalf("unexpected reloaded subscriptions: %+v", reloaded)
	}
}

func TestSubscriptionPayloadDecode(t *testing.T) {
	array := []byte(`[{"name":"One","urls":["https://example.com/hosts"],"enabled":true}]`)
	subs, err := decodeSubscriptionPayload(array)
	if err != nil || len(subs) != 1 || subs[0].Name != "One" {
		t.Fatalf("decode array: subs=%+v err=%v", subs, err)
	}
	object := []byte(`{"subscriptions":[{"name":"Two","urls":["https://example.org/hosts"],"enabled":false}]}`)
	subs, err = decodeSubscriptionPayload(object)
	if err != nil || len(subs) != 1 || subs[0].Name != "Two" || subs[0].Enabled {
		t.Fatalf("decode object: subs=%+v err=%v", subs, err)
	}
}
