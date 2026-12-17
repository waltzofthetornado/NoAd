package com.noad.app;

import java.util.ArrayList;
import java.util.List;

/** Curated, public third-party hosts lists offered for one-tap subscription. */
final class RulesetPresets {
    static final class Preset {
        final String name;
        final String description;
        final String category;
        final String[] urls;

        Preset(String name, String description, String category, String... urls) {
            this.name = name;
            this.description = description;
            this.category = category;
            this.urls = urls;
        }
    }

    private RulesetPresets() {}

    static final Preset[] ALL = new Preset[] {
            new Preset("AdAway", "AdAway 官方 Hosts 规则",
                    SubscriptionCategories.BLOCK,
                    "https://adaway.org/hosts.txt",
                    "https://fastly.jsdelivr.net/gh/AdAway/adaway.github.io@master/hosts.txt",
                    "https://raw.githubusercontent.com/AdAway/adaway.github.io/master/hosts.txt"),
            new Preset("1Hosts Lite", "1Hosts Lite · 轻量通用去广告",
                    SubscriptionCategories.BLOCK,
                    "https://fastly.jsdelivr.net/gh/badmojr/1Hosts@master/Lite/hosts.txt",
                    "https://raw.githubusercontent.com/badmojr/1Hosts/master/Lite/hosts.txt"),
            new Preset("StevenBlack Unified", "StevenBlack Unified · 综合广告与追踪拦截",
                    SubscriptionCategories.BLOCK,
                    "https://fastly.jsdelivr.net/gh/StevenBlack/hosts@master/hosts",
                    "https://raw.githubusercontent.com/StevenBlack/hosts/master/hosts"),
            new Preset("HaGeZi Light", "HaGeZi Light · 基础广告与追踪拦截",
                    SubscriptionCategories.BLOCK,
                    "https://fastly.jsdelivr.net/gh/hagezi/dns-blocklists-legacy@main/hosts/light.txt",
                    "https://raw.githubusercontent.com/hagezi/dns-blocklists-legacy/main/hosts/light.txt"),
            new Preset("HaGeZi Normal", "HaGeZi Normal · 更完整的广告与追踪拦截",
                    SubscriptionCategories.BLOCK,
                    "https://fastly.jsdelivr.net/gh/hagezi/dns-blocklists-legacy@main/hosts/multi.txt",
                    "https://raw.githubusercontent.com/hagezi/dns-blocklists-legacy/main/hosts/multi.txt"),
            new Preset("HaGeZi Pro", "HaGeZi Pro · 严格的广告、追踪与恶意域名拦截",
                    SubscriptionCategories.BLOCK,
                    "https://fastly.jsdelivr.net/gh/hagezi/dns-blocklists-legacy@main/hosts/pro.txt",
                    "https://raw.githubusercontent.com/hagezi/dns-blocklists-legacy/main/hosts/pro.txt"),
            new Preset("HaGeZi Allowlist Referral", "HaGeZi Allowlist Referral · 放行返利与追踪跳转链接",
                    SubscriptionCategories.ALLOW,
                    "https://fastly.jsdelivr.net/gh/hagezi/dns-blocklists@main/adblock/whitelist-referral.txt",
                    "https://raw.githubusercontent.com/hagezi/dns-blocklists/main/adblock/whitelist-referral.txt"),
            new Preset("HaGeZi Allowlist URL Shortener", "HaGeZi Allowlist URL Shortener · 放行常见短链接服务",
                    SubscriptionCategories.ALLOW,
                    "https://fastly.jsdelivr.net/gh/hagezi/dns-blocklists@main/adblock/whitelist-urlshortener.txt",
                    "https://raw.githubusercontent.com/hagezi/dns-blocklists/main/adblock/whitelist-urlshortener.txt")
    };

    static Preset[] forCategory(String category) {
        String normalized = SubscriptionCategories.normalize(category);
        List<Preset> out = new ArrayList<>();
        for (Preset preset : ALL) {
            if (normalized.equals(preset.category)) out.add(preset);
        }
        return out.toArray(new Preset[0]);
    }
}
