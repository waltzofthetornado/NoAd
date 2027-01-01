package com.noad.app;

/** Plain JVM smoke test, no emulator or root required. */
public final class ProtectionSummaryTest {
    static void check(StatusModel s, String title, boolean filtering) {
        ProtectionSummary state = ProtectionSummary.from(s);
        if (!title.equals(state.title) || state.filtering != filtering) throw new AssertionError(state.title);
    }
    public static void main(String[] args) {
        StatusModel s = new StatusModel();
        check(s, "模块不可用", false);
        s.ok = s.moduleFound = true;
        check(s, "后台未运行", false);
        s.daemonRunning = true;
        check(s, "等待 DNS", false);
        s.hosts.count = 100;
        s.runtime.dnsActive = s.runtime.firewallOk = true;
        check(s, "防护中", true);
        s.runtime.hostsError = "foreign or stacked hosts mount";
        check(s, "需要留意", true);
        if (!ProtectionSummary.from(s).detail.equals("仅 DNS 过滤")) throw new AssertionError();
        s.runtime.firewallOk = false;
        check(s, "防护异常", false);
        s.runtime.hostsError = "";
        s.runtime.vpnPaused = true;
        check(s, "VPN 避让中", false);
        s.config.enabled = false;
        check(s, "保护已暂停", false);
        s.runtime.vpnPaused = false;
        s.config.enabled = true;
        s.config.dnsEnabled = false;
        s.appExcludeCount = 1;
        check(s, "等待过滤", false);
        s.config.hostsEnabled = false;
        check(s, "过滤未开启", false);
        System.out.println("PASS: protection states");
    }
}
