package com.noad.app;

/** One interpretation of the backend snapshot for both home and notification. */
final class ProtectionSummary {
    final String title, detail;
    final boolean filtering, attention;

    private ProtectionSummary(String title, String detail, boolean filtering, boolean attention) {
        this.title = title;
        this.detail = detail;
        this.filtering = filtering;
        this.attention = attention;
    }

    static ProtectionSummary from(StatusModel s) {
        if (!s.ok || !s.moduleFound) return new ProtectionSummary("模块不可用", "请检查模块管理器", false, true);
        if (!s.daemonRunning) return new ProtectionSummary("后台未运行", "过滤服务尚未启动", false, true);
        if (!s.config.enabled) return new ProtectionSummary("保护已暂停", "设置已保留，可随时恢复", false, false);
        boolean dns = s.config.dnsEnabled && s.runtime.dnsActive && s.runtime.firewallOk
                && s.runtime.dnsError.isEmpty() && s.runtime.firewallError.isEmpty()
                && !s.runtime.vpnPaused && !s.runtime.appExcludePaused;
        boolean hosts = s.config.hostsEnabled && s.hosts.count > 0 && s.appExcludeCount == 0
                && s.runtime.hostsError.isEmpty() && s.runtime.appExcludeError.isEmpty()
                && !s.runtime.appExcludePaused && !s.runtime.vpnPaused;
        String detail = dns ? (hosts ? "Hosts 与 DNS 过滤" : "仅 DNS 过滤")
                : hosts ? "仅 Hosts 过滤" : "暂无可用过滤项";
        if (!s.runtimeErrors().isEmpty()) return new ProtectionSummary(
                dns || hosts ? "需要留意" : "防护异常", detail, dns || hosts, true);
        if (s.runtime.vpnPaused) return new ProtectionSummary("VPN 避让中", "断开 VPN 后自动恢复", false, false);
        if (s.runtime.appExcludePaused) return new ProtectionSummary("过滤已暂停", "请检查应用排除设置", false, true);
        if (!s.config.dnsEnabled && !s.config.hostsEnabled)
            return new ProtectionSummary("过滤未开启", "请开启 Hosts 或 DNS", false, false);
        if (s.config.dnsEnabled && !dns) return new ProtectionSummary("等待 DNS", detail, hosts, false);
        if (!dns && !hosts) return new ProtectionSummary("等待过滤", s.appExcludeCount > 0 ? "排除应用时需开启 DNS" : "等待加载规则", false, false);
        return new ProtectionSummary("防护中", detail, true, false);
    }

    static String advice(StatusModel s) {
        if (!s.runtime.hostsError.isEmpty())
            return "Hosts 未能正常切换。请检查其他修改 Hosts 的模块，重启后重新检查。";
        if (!s.runtime.appExcludeError.isEmpty()) return "请检查排除列表中是否有已卸载的应用。";
        if (!s.runtime.firewallError.isEmpty()) return "DNS 重定向异常，请检查其他防火墙或网络模块。";
        if (!s.runtime.dnsError.isEmpty()) return "请检查网络连接，然后在「规则 → DNS 上游」测试服务器。";
        return "上次缓存清理未完成。请在日志中查看原因。";
    }
}
