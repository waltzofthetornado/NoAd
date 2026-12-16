package main

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestNormalizeAppExcludePackages(t *testing.T) {
	got, err := normalizeAppExcludePackages([]string{
		" com.b.app ", "", "com.a.app", "com.b.app", "com.c.app",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"com.a.app", "com.b.app", "com.c.app"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("normalized=%v want=%v", got, want)
	}
	if _, err := normalizeAppExcludePackages([]string{"bad name"}); err == nil {
		t.Fatal("invalid package name should be rejected")
	}
	if _, err := normalizeAppExcludePackages([]string{"nodot"}); err == nil {
		t.Fatal("package name without a dot should be rejected")
	}
}

func TestAppExcludeStoreRoundTrip(t *testing.T) {
	dd := t.TempDir()
	empty, err := LoadAppExcludePackages(dd)
	if err != nil || len(empty) != 0 {
		t.Fatalf("missing file load=%v err=%v", empty, err)
	}
	saved, err := SaveAppExcludePackages(dd, []string{"com.b.app", "com.a.app", "com.a.app"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"com.a.app", "com.b.app"}; !reflect.DeepEqual(saved, want) {
		t.Fatalf("saved=%v want=%v", saved, want)
	}
	loaded, err := LoadAppExcludePackages(dd)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(loaded, saved) {
		t.Fatalf("loaded=%v saved=%v", loaded, saved)
	}
	data, err := os.ReadFile(filepath.Join(dd, appExcludeFileName))
	if err != nil {
		t.Fatal(err)
	}
	if !containsAll(string(data), `"packages"`, "com.a.app", "com.b.app") {
		t.Fatalf("unexpected stored JSON: %s", data)
	}
	if _, err := SaveAppExcludePackages(dd, []string{"bad name"}); err == nil {
		t.Fatal("invalid package name should be rejected on save")
	}
}

func TestDecodeAppExcludePayload(t *testing.T) {
	got, err := decodeAppExcludePayload([]byte(`{"packages":["com.a.app","com.b.app"]}`))
	if err != nil || !reflect.DeepEqual(got, []string{"com.a.app", "com.b.app"}) {
		t.Fatalf("object payload=%v err=%v", got, err)
	}
	got, err = decodeAppExcludePayload([]byte(`["com.a.app"]`))
	if err != nil || !reflect.DeepEqual(got, []string{"com.a.app"}) {
		t.Fatalf("array payload=%v err=%v", got, err)
	}
	if _, err := decodeAppExcludePayload(nil); err == nil {
		t.Fatal("empty payload should fail")
	}
}

func TestPackagesListExcludedUIDs(t *testing.T) {
	list := "com.a.app 10234 0 /data/user/0/com.a.app default:\n" +
		"com.a.app 10234 0 /data/user/10/com.a.app default:\n" +
		"com.b.app 10235 0 /data/user_de/0/com.b.app default:\n" +
		"com.c.app 10236 0 /data/data/com.c.app default:\n"
	packages := map[string]struct{}{"com.a.app": {}, "com.b.app": {}}
	got := parsePackagesListExcludedUIDs(list, packages)
	sort.Ints(got)
	want := []int{10234, 10235, 1010234}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("uids=%v want=%v", got, want)
	}
	if got := parsePackagesListUserID("/data/user/0/com.a.app"); got != 0 {
		t.Fatalf("user 0=%d", got)
	}
	if got := parsePackagesListUserID("/data/user/10/com.b.app"); got != 10 {
		t.Fatalf("user 10=%d", got)
	}
	if got := parsePackagesListUserID("/data/user_de/0/com.b.app"); got != 0 {
		t.Fatalf("user_de 0=%d", got)
	}
	if got := parsePackagesListUserID("/data/app/com.b.app-abcd"); got != -1 {
		t.Fatalf("unknown path=%d", got)
	}
}

func TestAppExcludeSignature(t *testing.T) {
	state := appExcludeState{Packages: []string{"com.a.app"}, UIDs: []int{10234, 10235}}
	if got, want := appExcludeSignature(state), "com.a.app|10234,10235"; got != want {
		t.Fatalf("signature=%q want=%q", got, want)
	}
	broken := appExcludeState{Error: "格式错误"}
	if got, want := appExcludeSignature(broken), "error|格式错误"; got != want {
		t.Fatalf("error signature=%q want=%q", got, want)
	}
}

func TestComputeNetSignatureIncludesExclusions(t *testing.T) {
	dd := t.TempDir()
	cfg := defaultConfig()
	first := computeNetSignature(dd, cfg, VPNInfo{}, "com.a.app|10234")
	second := computeNetSignature(dd, cfg, VPNInfo{}, "com.b.app|10234")
	if first == second {
		t.Fatal("excluded-app signature must affect net signature")
	}
}

func containsAll(s string, parts ...string) bool {
	for _, part := range parts {
		if !contains(s, part) {
			return false
		}
	}
	return true
}

func contains(s, part string) bool {
	for i := 0; i+len(part) <= len(s); i++ {
		if s[i:i+len(part)] == part {
			return true
		}
	}
	return false
}

func TestExcludedUIDsFromAppDataDirectories(t *testing.T) {
	root := t.TempDir()
	for _, user := range []string{"0", "10"} {
		if err := os.MkdirAll(filepath.Join(root, user, "com.example.piliplus"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "0", "com.other.app"), 0755); err != nil {
		t.Fatal(err)
	}
	owner := func(path string, info os.FileInfo) (int, error) {
		if strings.Contains(filepath.ToSlash(path), "/10/") {
			return 1010446, nil
		}
		return 10446, nil
	}
	got := uidsFromDataDirsWithOwner([]string{root}, []string{"com.example.piliplus"}, owner)
	sort.Ints(got)
	want := []int{10446, 1010446}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("uids=%v want %v", got, want)
	}
	if got := uidsFromDataDirsWithOwner([]string{root}, []string{"com.missing.app"}, owner); len(got) != 0 {
		t.Fatalf("missing package produced UIDs: %v", got)
	}
}
