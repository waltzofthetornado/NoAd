package main

import (
	"os"
	"os/exec"
	"strings"
	"time"
	_ "time/tzdata"
)

// configureLogTimezone makes Go's local time follow the Android system timezone.
// The backend is cross-compiled with GOOS=linux, so Go's Android timezone
// initializer is not compiled in and time.Local otherwise falls back to UTC.
// Keep the system property authoritative, then honor an explicit TZ, then use
// Asia/Shanghai as a predictable fallback for the target audience.
func configureLogTimezone() {
	if zone := androidSystemTimeZone(); zone != "" {
		if loc, err := time.LoadLocation(zone); err == nil {
			time.Local = loc
			return
		}
	}
	if zone := envTimeZone(); zone != "" {
		if loc, err := time.LoadLocation(zone); err == nil {
			time.Local = loc
			return
		}
	}
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		time.Local = loc
	}
}

func envTimeZone() string {
	zone := strings.TrimSpace(os.Getenv("TZ"))
	zone = strings.TrimPrefix(zone, ":")
	return strings.TrimSpace(zone)
}

func androidSystemTimeZone() string {
	for _, bin := range []string{"/system/bin/getprop", "getprop"} {
		out, err := exec.Command(bin, "persist.sys.timezone").Output()
		if err != nil {
			continue
		}
		if zone := strings.TrimSpace(string(out)); zone != "" {
			return zone
		}
	}
	return ""
}
