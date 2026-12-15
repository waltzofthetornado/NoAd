package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestReplaceFilePreservingInodeFallsBackOnEBUSY(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hosts")
	if err := os.WriteFile(path, []byte("old\n"), 0644); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	atomic := func(string, []byte, os.FileMode) error {
		return &os.LinkError{Op: "rename", Old: path + ".tmp", New: path, Err: syscall.EBUSY}
	}
	want := []byte("0.0.0.0 ads.example.com\n")
	inPlace, err := replaceFilePreservingInode(path, want, 0644, atomic)
	if err != nil {
		t.Fatalf("fallback should succeed: %v", err)
	}
	if !inPlace {
		t.Fatal("expected an in-place fallback for EBUSY")
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Fatal("in-place fallback changed the inode; a bind mount would keep stale content")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("content=%q want %q", got, want)
	}
}

func TestReplaceFilePreservingInodeDoesNotWriteOnOtherError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hosts")
	if err := os.WriteFile(path, []byte("old\n"), 0644); err != nil {
		t.Fatal(err)
	}
	atomic := func(string, []byte, os.FileMode) error {
		return &os.PathError{Op: "rename", Path: path, Err: syscall.EACCES}
	}
	if _, err := replaceFilePreservingInode(path, []byte("new\n"), 0644, atomic); err == nil {
		t.Fatal("expected non-EBUSY error to be returned")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "old\n" {
		t.Fatalf("file was modified after a non-EBUSY error: %q", got)
	}
}

func TestBuildHostsFailureIsLogged(t *testing.T) {
	dir := t.TempDir()
	if _, err := BuildHosts(dir, false); err == nil {
		t.Fatal("expected empty hosts build to fail")
	}
	b, err := os.ReadFile(filepath.Join(dir, "log", "hosts.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "hosts build failed:") {
		t.Fatalf("failure was not written to hosts.log: %q", b)
	}
}
