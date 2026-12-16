package main

import (
	"testing"
	"time"
)

func TestEnvTimeZone(t *testing.T) {
	t.Setenv("TZ", " :Asia/Shanghai ")
	if got := envTimeZone(); got != "Asia/Shanghai" {
		t.Fatalf("envTimeZone() = %q, want %q", got, "Asia/Shanghai")
	}
}

func TestConfigureLogTimezoneFallback(t *testing.T) {
	if zone := androidSystemTimeZone(); zone != "" {
		t.Skipf("test device exposes system timezone %q", zone)
	}
	oldLocal := time.Local
	defer func() { time.Local = oldLocal }()

	t.Setenv("TZ", "UTC")
	configureLogTimezone()
	if time.Local.String() != "UTC" {
		t.Fatalf("time.Local = %q, want UTC from TZ", time.Local.String())
	}

	t.Setenv("TZ", "Invalid/Zone")
	configureLogTimezone()
	if time.Local.String() != "Asia/Shanghai" {
		t.Fatalf("time.Local = %q, want Asia/Shanghai fallback", time.Local.String())
	}
}
