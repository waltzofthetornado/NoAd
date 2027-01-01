package main

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	Enabled                  bool     `json:"enabled"`
	HostsEnabled             bool     `json:"hosts_enabled"`
	DNSEnabled               bool     `json:"dns_enabled"`
	VPNCompat                bool     `json:"vpn_compat"`
	CleanupEnabled           bool     `json:"cleanup_enabled"`
	CleanupIntervalHours     int      `json:"cleanup_interval_hours"`
	HostsAutoUpdate          bool     `json:"hosts_auto_update"`
	HostsUpdateIntervalHours int      `json:"hosts_update_interval_hours"`
	DNSUpstreams             []string `json:"dns_upstreams"`
}

func defaultConfig() Config {
	return Config{
		Enabled:                  true,
		HostsEnabled:             true,
		DNSEnabled:               true,
		VPNCompat:                true,
		CleanupEnabled:           true,
		CleanupIntervalHours:     24,
		HostsAutoUpdate:          true,
		HostsUpdateIntervalHours: 168,
		DNSUpstreams:             []string{"223.5.5.5", "119.29.29.29", "1.1.1.1", "8.8.8.8"},
	}
}

func configPath(dataDir string) string { return filepath.Join(dataDir, "config.conf") }

func boolInt(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

func (c Config) Render() []byte {
	var b strings.Builder
	b.WriteString("# NoAd configuration. Managed by the NoAd app and noad-ctl.\n")
	b.WriteString("enabled=" + boolInt(c.Enabled) + "\n")
	b.WriteString("hosts_enabled=" + boolInt(c.HostsEnabled) + "\n")
	b.WriteString("dns_enabled=" + boolInt(c.DNSEnabled) + "\n")
	b.WriteString("vpn_compat=" + boolInt(c.VPNCompat) + "\n")
	b.WriteString("cleanup_enabled=" + boolInt(c.CleanupEnabled) + "\n")
	b.WriteString("cleanup_interval_hours=" + strconv.Itoa(c.CleanupIntervalHours) + "\n")
	b.WriteString("hosts_auto_update=" + boolInt(c.HostsAutoUpdate) + "\n")
	b.WriteString("hosts_update_interval_hours=" + strconv.Itoa(c.HostsUpdateIntervalHours) + "\n")
	b.WriteString("dns_upstreams=" + strings.Join(c.DNSUpstreams, " ") + "\n")
	return []byte(b.String())
}

func SaveConfig(dataDir string, c Config) error {
	return withFileLock(filepath.Join(dataDir, "state", "config.lock"), func() error {
		return saveConfigLocked(dataDir, c)
	})
}

func saveConfigLocked(dataDir string, c Config) error {
	normalized, err := normalizeConfig(c)
	if err != nil {
		return err
	}
	return atomicWrite(configPath(dataDir), normalized.Render(), 0600)
}

func parseBoolValue(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on":
		return true, nil
	case "0", "false", "no", "off":
		return false, nil
	default:
		return false, fmt.Errorf("invalid boolean value %q", s)
	}
}

func parseUpstreams(s string) ([]string, error) {
	fields := strings.Fields(s)
	return normalizeUpstreams(fields)
}

func normalizeUpstream(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", fmt.Errorf("empty address")
	}
	host := ""
	port := 53
	portText := ""
	portSpecified := false
	if strings.HasPrefix(s, "[") {
		if strings.HasSuffix(s, "]") {
			host = s[1 : len(s)-1]
		} else {
			h, p, err := net.SplitHostPort(s)
			if err != nil {
				return "", fmt.Errorf("invalid bracketed address")
			}
			host, portText = h, p
			portSpecified = true
		}
		if !strings.Contains(host, ":") {
			return "", fmt.Errorf("only IPv6 addresses may be bracketed")
		}
	} else if ip := net.ParseIP(s); ip != nil {
		host = s
	} else if strings.Count(s, ":") == 1 {
		h, p, err := net.SplitHostPort(s)
		if err != nil {
			return "", err
		}
		host, portText = h, p
		portSpecified = true
	} else {
		return "", fmt.Errorf("only IP addresses are supported")
	}
	if portSpecified {
		if portText == "" {
			return "", fmt.Errorf("invalid port")
		}
		if strings.Trim(portText, "0123456789") != "" {
			return "", fmt.Errorf("invalid port")
		}
		p, err := strconv.Atoi(portText)
		if err != nil {
			return "", fmt.Errorf("invalid port")
		}
		port = p
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return "", fmt.Errorf("only IP addresses are supported")
	}
	if port < 1 || port > 65535 {
		return "", fmt.Errorf("invalid port")
	}
	// Use one canonical spelling for each parsed address. In particular this
	// compresses IPv6 and folds IPv4-mapped IPv6 addresses to dotted IPv4.
	canonical := ip.String()
	if strings.Contains(canonical, ":") {
		return net.JoinHostPort(canonical, strconv.Itoa(port)), nil
	}
	if port == 53 {
		return canonical, nil
	}
	return net.JoinHostPort(canonical, strconv.Itoa(port)), nil
}

// normalizeUpstreams trims, validates, canonicalizes and deduplicates the
// list while preserving the user's order. Plain IP literals are deliberate:
// encrypted DNS transports are not understood by NoAd's probe/download paths.
func normalizeUpstreams(input []string) ([]string, error) {
	if len(input) == 0 {
		return nil, fmt.Errorf("dns_upstreams cannot be empty")
	}
	if len(input) > 8 {
		return nil, fmt.Errorf("too many dns_upstreams (max 8)")
	}
	seen := make(map[string]struct{}, len(input))
	out := make([]string, 0, len(input))
	for _, raw := range input {
		addr, err := normalizeUpstream(raw)
		if err != nil {
			return nil, fmt.Errorf("invalid DNS upstream %q: %w", strings.TrimSpace(raw), err)
		}
		if _, ok := seen[addr]; ok {
			continue
		}
		seen[addr] = struct{}{}
		out = append(out, addr)
	}
	return out, nil
}

func (c *Config) Apply(key, value string) error {
	key = strings.TrimSpace(key)
	value = strings.TrimSpace(value)
	switch key {
	case "enabled":
		b, err := parseBoolValue(value)
		if err != nil {
			return err
		}
		c.Enabled = b
	case "hosts_enabled":
		b, err := parseBoolValue(value)
		if err != nil {
			return err
		}
		c.HostsEnabled = b
	case "dns_enabled":
		b, err := parseBoolValue(value)
		if err != nil {
			return err
		}
		c.DNSEnabled = b
	case "vpn_compat":
		b, err := parseBoolValue(value)
		if err != nil {
			return err
		}
		c.VPNCompat = b
	case "cleanup_enabled":
		b, err := parseBoolValue(value)
		if err != nil {
			return err
		}
		c.CleanupEnabled = b
	case "cleanup_interval_hours":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 720 {
			return fmt.Errorf("cleanup_interval_hours must be 1..720")
		}
		c.CleanupIntervalHours = n
	case "hosts_auto_update":
		b, err := parseBoolValue(value)
		if err != nil {
			return err
		}
		c.HostsAutoUpdate = b
	case "hosts_update_interval_hours":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 8760 {
			return fmt.Errorf("hosts_update_interval_hours must be 1..8760")
		}
		c.HostsUpdateIntervalHours = n
	case "dns_upstreams":
		u, err := parseUpstreams(value)
		if err != nil {
			return err
		}
		c.DNSUpstreams = u
	default:
		return fmt.Errorf("unknown configuration key %q", key)
	}
	return nil
}

func (c Config) Validate() error {
	_, err := normalizeConfig(c)
	return err
}

// normalizeConfig returns a validated copy with canonical upstreams. Callers
// must persist the returned copy where possible, not merely call Validate.
func normalizeConfig(c Config) (Config, error) {
	if c.CleanupIntervalHours < 1 || c.CleanupIntervalHours > 720 {
		return Config{}, fmt.Errorf("invalid cleanup_interval_hours")
	}
	if c.HostsUpdateIntervalHours < 1 || c.HostsUpdateIntervalHours > 8760 {
		return Config{}, fmt.Errorf("invalid hosts_update_interval_hours")
	}
	upstreams, err := normalizeUpstreams(c.DNSUpstreams)
	if err != nil {
		return Config{}, err
	}
	c.DNSUpstreams = upstreams
	return c, nil
}

// LoadConfig reads config.conf. Missing keys fall back to defaults, so new
// versions can add settings without breaking existing installations.
func LoadConfig(dataDir string) Config {
	c := defaultConfig()
	f, err := os.Open(configPath(dataDir))
	if err != nil {
		return c
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		_ = c.Apply(strings.TrimSpace(k), strings.TrimSpace(v))
	}
	return c
}

func (c Config) UpstreamDisplay() string {
	return strings.Join(c.DNSUpstreams, " ")
}
