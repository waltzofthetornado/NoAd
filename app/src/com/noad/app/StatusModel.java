package com.noad.app;

import org.json.JSONArray;
import org.json.JSONObject;

/** Immutable-ish snapshot of the JSON returned by `noad status`. */
final class StatusModel {
    boolean ok;
    boolean moduleFound;
    String moduleVersion = "";
    boolean daemonRunning;
    String error = "";

    Config config = new Config();
    RuntimeInfo runtime = new RuntimeInfo();
    Stats stats = new Stats();
    Hosts hosts = new Hosts();
    int appExcludeCount;
    Cleanup cleanup = new Cleanup();
    CertInfo ca = new CertInfo();

    static final class Config {
        boolean enabled = true;
        boolean hostsEnabled = true;
        boolean dnsEnabled = true;
        String httpsMode = "sni";
        boolean vpnCompat = true;
        boolean cleanupEnabled = true;
        int cleanupIntervalHours = 24;
        boolean hostsAutoUpdate = true;
        int hostsUpdateIntervalHours = 168;
        String dnsUpstreams = "";
    }

    static final class RuntimeInfo {
        boolean dnsActive;
        boolean httpsActive;
        boolean firewallOk;
        boolean vpnActive;
        boolean vpnPaused;
        String vpnPackage = "";
        String vpnInterfaces = "";
        boolean appExcludePaused;
        String appExcludeError = "";
        String httpsModeEffective = "off";
        String httpsModeConfig = "sni";
        String firewallError = "";
        String dnsError = "";
        String httpsError = "";
        String hostsError = "";
        String caError = "";
        String urlRulesError = "";
    }

    static final class Stats {
        long dnsQueries;
        long dnsBlocked;
        long httpsBlocked;
        long httpsInspected;
        long httpBlocked;
    }

    static final class Hosts {
        int count;
        long lastUpdateUnix;
        int baseCount;
        int remoteCount;
        int customCount;
        int allowCount;
        int sourcesTotal;
        int sourcesOk;
        int sourcesFailed;
    }

    static final class Cleanup {
        long lastCleanupUnix;
        long lastFreedBytes;
        long lastDeletedFiles;
        long totalFreedBytes;
        long totalDeletedFiles;
        long totalRuns;
        String lastError = "";
    }

    static final class CertInfo {
        boolean exists;
        boolean trusted;
        boolean userTrusted;
        String fingerprint = "";
        String subject = "";
        String hash = "";
        long notAfter;
    }

    static StatusModel parse(JSONObject o) {
        StatusModel s = new StatusModel();
        s.ok = o.optBoolean("ok", false);
        s.moduleFound = o.optBoolean("module_found", false);
        s.moduleVersion = o.optString("module_version", "");
        s.daemonRunning = o.optBoolean("daemon_running", false);
        s.error = o.optString("error", "");

        JSONObject c = o.optJSONObject("config");
        if (c != null) {
            s.config.enabled = c.optBoolean("enabled", true);
            s.config.hostsEnabled = c.optBoolean("hosts_enabled", true);
            s.config.dnsEnabled = c.optBoolean("dns_enabled", true);
            s.config.httpsMode = c.optString("https_mode", "sni");
            s.config.vpnCompat = c.optBoolean("vpn_compat", true);
            s.config.cleanupEnabled = c.optBoolean("cleanup_enabled", true);
            s.config.cleanupIntervalHours = c.optInt("cleanup_interval_hours", 24);
            s.config.hostsAutoUpdate = c.optBoolean("hosts_auto_update", true);
            s.config.hostsUpdateIntervalHours = c.optInt("hosts_update_interval_hours", 168);
            JSONArray up = c.optJSONArray("dns_upstreams");
            if (up != null) {
                StringBuilder sb = new StringBuilder();
                for (int i = 0; i < up.length(); i++) {
                    if (i > 0) sb.append(' ');
                    sb.append(up.optString(i, ""));
                }
                s.config.dnsUpstreams = sb.toString();
            }
        }

        JSONObject r = o.optJSONObject("runtime");
        if (r != null) {
            s.runtime.dnsActive = r.optBoolean("dns_active", false);
            s.runtime.httpsActive = r.optBoolean("https_active", false);
            s.runtime.firewallOk = r.optBoolean("firewall_ok", false);
            s.runtime.vpnActive = r.optBoolean("vpn_active", false);
            s.runtime.vpnPaused = r.optBoolean("vpn_paused", false);
            s.runtime.vpnPackage = r.optString("vpn_package", "");
            JSONArray vpnIfaces = r.optJSONArray("vpn_interfaces");
            if (vpnIfaces != null) {
                StringBuilder sb = new StringBuilder();
                for (int i = 0; i < vpnIfaces.length(); i++) {
                    if (i > 0) sb.append(", ");
                    sb.append(vpnIfaces.optString(i, ""));
                }
                s.runtime.vpnInterfaces = sb.toString();
            }
            s.runtime.appExcludePaused = r.optBoolean("app_exclude_paused", false);
            s.runtime.appExcludeError = r.optString("app_exclude_error", "");
            s.runtime.httpsModeEffective = r.optString("https_mode_effective", "off");
            s.runtime.httpsModeConfig = r.optString("https_mode_config", s.config.httpsMode);
            s.runtime.firewallError = r.optString("firewall_error", "");
            s.runtime.dnsError = r.optString("dns_error", "");
            s.runtime.httpsError = r.optString("https_error", "");
            s.runtime.hostsError = r.optString("hosts_error", "");
            s.runtime.caError = r.optString("ca_error", "");
            s.runtime.urlRulesError = r.optString("url_rules_error", "");
        }

        JSONObject st = o.optJSONObject("stats");
        if (st != null) {
            JSONObject today = st.optJSONObject("today");
            if (today != null) {
                s.stats.dnsQueries = today.optLong("dns_queries", 0);
                s.stats.dnsBlocked = today.optLong("dns_blocked", 0);
                s.stats.httpsBlocked = today.optLong("https_blocked", 0);
                s.stats.httpsInspected = today.optLong("https_inspected", 0);
                s.stats.httpBlocked = today.optLong("http_blocked", 0);
            }
        }

        JSONObject h = o.optJSONObject("hosts");
        if (h != null) {
            s.hosts.count = h.optInt("count", 0);
            s.hosts.lastUpdateUnix = h.optLong("last_update_unix", 0);
            s.hosts.baseCount = h.optInt("base_count", 0);
            s.hosts.remoteCount = h.optInt("remote_count", 0);
            s.hosts.customCount = h.optInt("custom_count", 0);
            s.hosts.allowCount = h.optInt("allow_count", 0);
            s.hosts.sourcesTotal = h.optInt("sources_total", 0);
            s.hosts.sourcesOk = h.optInt("sources_ok", 0);
            s.hosts.sourcesFailed = h.optInt("sources_failed", 0);
        }

        JSONObject cl = o.optJSONObject("cleanup");
        if (cl != null) {
            s.cleanup.lastCleanupUnix = cl.optLong("last_cleanup_unix", 0);
            s.cleanup.lastFreedBytes = cl.optLong("last_freed_bytes", 0);
            s.cleanup.lastDeletedFiles = cl.optLong("last_deleted_files", 0);
            s.cleanup.totalFreedBytes = cl.optLong("total_freed_bytes", 0);
            s.cleanup.totalDeletedFiles = cl.optLong("total_deleted_files", 0);
            s.cleanup.totalRuns = cl.optLong("total_runs", 0);
            s.cleanup.lastError = cl.optString("last_error", "");
        }

        s.appExcludeCount = o.optInt("app_exclude_count", 0);

        JSONObject ca = o.optJSONObject("ca");
        if (ca != null) {
            s.ca.exists = ca.optBoolean("exists", false);
            s.ca.trusted = ca.optBoolean("trusted", false);
            s.ca.userTrusted = ca.optBoolean("user_trusted", false);
            s.ca.fingerprint = ca.optString("fingerprint_sha256", "");
            s.ca.subject = ca.optString("subject", "");
            s.ca.hash = ca.optString("subject_hash", "");
            s.ca.notAfter = ca.optLong("not_after", 0);
        }
        return s;
    }

    boolean httpsModeEnabled() {
        return config.httpsMode != null && !"off".equals(config.httpsMode);
    }

    int activeFeatureCount() {
        int n = 0;
        if (config.hostsEnabled) n++;
        if (config.dnsEnabled) n++;
        if (httpsModeEnabled()) n++;
        if (config.cleanupEnabled) n++;
        return n;
    }

    String runtimeErrors() {
        StringBuilder sb = new StringBuilder();
        appendError(sb, runtime.hostsError);
        appendError(sb, runtime.caError);
        appendError(sb, runtime.dnsError);
        appendError(sb, runtime.httpsError);
        appendError(sb, runtime.firewallError);
        appendError(sb, runtime.appExcludeError);
        appendError(sb, runtime.urlRulesError);
        appendError(sb, cleanup.lastError);
        return sb.toString();
    }

    private static void appendError(StringBuilder sb, String error) {
        if (error == null) return;
        error = error.trim();
        if (error.isEmpty()) return;
        if (sb.length() > 0) sb.append('\n');
        sb.append("• ").append(error);
    }
}
