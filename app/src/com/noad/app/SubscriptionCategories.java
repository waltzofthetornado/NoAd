package com.noad.app;

/** Shared category names for external ruleset subscriptions. */
final class SubscriptionCategories {
    static final String BLOCK = "block";
    static final String ALLOW = "allow";

    private SubscriptionCategories() {}

    static String normalize(String value) {
        return ALLOW.equalsIgnoreCase(value == null ? "" : value.trim()) ? ALLOW : BLOCK;
    }

    static String label(String value) {
        return ALLOW.equals(normalize(value)) ? "放行规则" : "拦截规则";
    }
}
