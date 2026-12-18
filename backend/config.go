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
	HTTPSMode                string   `json:"https_mode"` // off | sni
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
		HTTPSMode:                "sni",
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
	b.WriteString("https_mode=" + c.HTTPSMode + "\n")
	b.WriteString("vpn_compat=" + boolInt(c.VPNCompat) + "\n")
	b.WriteString("cleanup_enabled=" + boolInt(c.CleanupEnabled) + "\n")
	b.WriteString("cleanup_interval_hours=" + strconv.Itoa(c.CleanupIntervalHours) + "\n")
	b.WriteString("hosts_auto_update=" + boolInt(c.HostsAutoUpdate) + "\n")
	b.WriteString("hosts_update_interval_hours=" + strconv.Itoa(c.HostsUpdateIntervalHours) + "\n")
	b.WriteString("dns_upstreams=" + strings.Join(c.DNSUpstreams, " ") + "\n")
	return []byte(b.String())
}

func SaveConfig(dataDir string, c Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	return atomicWrite(configPath(dataDir), c.Render(), 0600)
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
	if len(fields) == 0 {
		return nil, fmt.Errorf("dns_upstreams cannot be empty")
	}
	if len(fields) > 8 {
		return nil, fmt.Errorf("too many dns_upstreams (max 8)")
	}
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		addr, err := normalizeUpstream(f)
		if err != nil {
			return nil, fmt.Errorf("invalid DNS upstream %q: %w", f, err)
		}
		out = append(out, addr)
	}
	return out, nil
}

func normalizeUpstream(s string) (string, error) {
	host := s
	port := 53
	if strings.HasPrefix(s, "[") {
		if h, p, err := net.SplitHostPort(s); err == nil {
			host, port = h, atoiDefault(p, 0)
		} else {
			host = strings.Trim(s, "[]")
		}
	} else if strings.Count(s, ":") == 1 {
		h, p, err := net.SplitHostPort(s)
		if err != nil {
			return "", err
		}
		host, port = h, atoiDefault(p, 0)
	}
	if net.ParseIP(host) == nil {
		return "", fmt.Errorf("only IP addresses are supported")
	}
	if port < 1 || port > 65535 {
		return "", fmt.Errorf("invalid port")
	}
	if strings.Contains(host, ":") {
		return net.JoinHostPort(host, strconv.Itoa(port)), nil
	}
	if port == 53 {
		return host, nil
	}
	return net.JoinHostPort(host, strconv.Itoa(port)), nil
}

func atoiDefault(s string, d int) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return d
	}
	return n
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
	case "https_mode":
		// The certificate-based MITM mode was removed in v1.0.19.
		if value != "off" && value != "sni" {
			return fmt.Errorf("https_mode 仅支持 off 或 sni（HTTPS 解密已移除）")
		}
		c.HTTPSMode = value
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
	if c.HTTPSMode != "off" && c.HTTPSMode != "sni" {
		return fmt.Errorf("invalid https_mode %q (HTTPS 解密已移除)", c.HTTPSMode)
	}
	if c.CleanupIntervalHours < 1 || c.CleanupIntervalHours > 720 {
		return fmt.Errorf("invalid cleanup_interval_hours")
	}
	if c.HostsUpdateIntervalHours < 1 || c.HostsUpdateIntervalHours > 8760 {
		return fmt.Errorf("invalid hosts_update_interval_hours")
	}
	if len(c.DNSUpstreams) == 0 {
		return fmt.Errorf("dns_upstreams cannot be empty")
	}
	for _, u := range c.DNSUpstreams {
		if _, err := normalizeUpstream(u); err != nil {
			return fmt.Errorf("invalid dns upstream %q", u)
		}
	}
	return nil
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
	// v1.0.18 and earlier allowed HTTPS MITM. Upgrades must fall back to
	// SNI-only filtering; no certificate or private key is used anymore.
	if c.HTTPSMode == "mitm" {
		c.HTTPSMode = "sni"
	}
	return c
}

func (c Config) UpstreamDisplay() string {
	return strings.Join(c.DNSUpstreams, " ")
}
