package com.noad.app;

import android.content.Context;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.File;
import java.io.FileOutputStream;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.HashSet;
import java.util.List;
import java.util.Set;

/** Thin client for the NoAd backend (`noad-ctl.sh`). */
final class NoadModule {
    interface JsonCallback {
        void onJson(JSONObject json, String error);
    }

    private static final String MODULE_DIR = "/data/adb/modules/noad";
    private static final String CTL = "sh " + MODULE_DIR + "/scripts/noad-ctl.sh";

    private static final Set<String> CONFIG_KEYS = new HashSet<>(Arrays.asList(
            "enabled", "hosts_enabled", "dns_enabled", "vpn_compat", "cleanup_enabled"
    ));

    private NoadModule() {}
    static void trace(String domain, JsonCallback cb) { runCtl("trace", new String[]{domain}, 35, cb); }

    private static String shellQuote(String value) {
        return "'" + value.replace("'", "'\\''") + "'";
    }

    private static String findJson(String output) {
        if (output == null) return null;
        int start = output.indexOf('{');
        int end = output.lastIndexOf('}');
        if (start < 0 || end <= start) return null;
        return output.substring(start, end + 1);
    }

    private static boolean looksLikeDenial(String output) {
        if (output == null) return false;
        String s = output.toLowerCase();
        return s.contains("permission denied")
                || s.contains("not granted")
                || s.contains("not allowed")
                || s.contains("access denied")
                || s.contains("超级用户")
                || s.contains("拒绝");
    }

    private static void runCtl(String subcommand, String[] args, int timeoutSeconds, JsonCallback callback) {
        StringBuilder cmd = new StringBuilder(CTL).append(' ').append(subcommand);
        if (args != null) {
            for (String a : args) {
                cmd.append(' ').append(shellQuote(a == null ? "" : a));
            }
        }
        RootShell.runAsync(cmd.toString(), timeoutSeconds, (output, exitCode, error) -> {
            if (error != null) {
                AppLog.w("ctl", subcommand + " 执行失败: " + error);
                callback.onJson(null, error);
                return;
            }
            String jsonText = findJson(output);
            if (jsonText == null) {
                String msg;
                if (looksLikeDenial(output)) {
                    msg = "未获得 Root 权限。请在 Magisk 中允许 NoAd 的超级用户请求后重试。";
                } else if (output == null || output.trim().isEmpty()) {
                    msg = "NoAd 后端没有响应（退出码 " + exitCode + "）。";
                } else {
                    msg = output.trim();
                }
                AppLog.w("ctl", subcommand + " 无有效响应: " + msg);
                callback.onJson(null, msg);
                return;
            }
            try {
                JSONObject json = new JSONObject(jsonText);
                if (!json.optBoolean("ok", true)) {
                    String reason = json.optString("error", "操作失败");
                    AppLog.w("ctl", subcommand + " 返回失败: " + reason);
                }
                callback.onJson(json, null);
            } catch (Exception e) {
                AppLog.w("ctl", subcommand + " 返回无法解析的数据: " + e.getMessage());
                callback.onJson(null, "NoAd 返回了无法解析的数据：" + e.getMessage());
            }
        });
    }

    static void fetchStatus(JsonCallback callback) {
        runCtl("status", null, 90, callback);
    }

    static void setConfig(String key, String value, JsonCallback callback) {
        if (!CONFIG_KEYS.contains(key)) {
            callback.onJson(null, "不支持的设置项：" + key);
            return;
        }
        if (value == null || !value.matches("[0-9A-Za-z._-]+")) {
            callback.onJson(null, "无效的设置值");
            return;
        }
        runCtl("set", new String[]{key, value}, 90, callback);
    }

    static void apply(JsonCallback callback) {
        runCtl("apply", null, 60, callback);
    }

    /**
     * Plain DNS servers only (IPv4 or IPv6, optional port). The backend remains
     * authoritative; this narrow character check is defense in depth and the
     * values are always single-quoted by runCtl.
     */
    private static List<String> checkedUpstreams(List<String> servers, JsonCallback callback) {
        if (servers == null || servers.isEmpty()) {
            callback.onJson(null, "至少填写一个 DNS 上游服务器");
            return null;
        }
        List<String> out = new ArrayList<>();
        for (String raw : servers) {
            if (raw == null) continue;
            String value = raw.trim();
            if (value.isEmpty()) continue;
            if (!value.matches("[0-9A-Fa-f:.\\[\\] ]+")) {
                callback.onJson(null, "DNS 上游仅支持纯 IP 地址（IPv4 或 IPv6，可带端口）");
                return null;
            }
            out.add(value);
            if (out.size() > 8) {
                callback.onJson(null, "DNS 上游最多填写 8 个");
                return null;
            }
        }
        if (out.isEmpty()) {
            callback.onJson(null, "至少填写一个 DNS 上游服务器");
            return null;
        }
        return out;
    }

    static void setUpstreams(List<String> servers, JsonCallback callback) {
        List<String> checked = checkedUpstreams(servers, callback);
        if (checked == null) return;
        runCtl("set", new String[]{"dns_upstreams", String.join(" ", checked)}, 90, callback);
    }

    static void testUpstreams(List<String> servers, JsonCallback callback) {
        List<String> checked = checkedUpstreams(servers, callback);
        if (checked == null) return;
        runCtl("dns-test", checked.toArray(new String[0]), 60, callback);
    }

    static void updateHosts(JsonCallback callback) {
        runCtl("update-hosts", null, 360, callback);
    }

    static void cleanNow(JsonCallback callback) {
        runCtl("clean-now", null, 240, callback);
    }

    static void fetchLog(String file, JsonCallback callback) {
        if (file == null || !file.matches("[0-9A-Za-z._-]+")) {
            callback.onJson(null, "无效的日志文件");
            return;
        }
        runCtl("logs-get", new String[]{file}, 40, callback);
    }

    static void fetchRules(JsonCallback callback) {
        runCtl("rules-get", null, 120, callback);
    }

    static void saveRules(Context context, String customHosts, String allowlist,
                          JsonCallback callback) {
        try {
            File dir = context.getCacheDir();
            if (!dir.exists() && !dir.mkdirs()) {
                callback.onJson(null, "无法创建缓存目录");
                return;
            }
            File customFile = new File(dir, "noad-custom-hosts.txt");
            File allowFile = new File(dir, "noad-allowlist.txt");
            writeText(customFile, customHosts);
            writeText(allowFile, allowlist);
            runCtl("rules-install", new String[]{
                    customFile.getAbsolutePath(), allowFile.getAbsolutePath()
            }, 240, callback);
        } catch (Exception e) {
            callback.onJson(null, "写入临时规则文件失败：" + e.getMessage());
        }
    }

    static void fetchSubscriptions(JsonCallback callback) {
        runCtl("subscriptions-get", null, 60, callback);
    }

    static void fetchLogsList(JsonCallback callback) {
        runCtl("logs-list", null, 40, callback);
    }

    static void backupExport(String cacheFilePath, JsonCallback callback) {
        if (cacheFilePath == null || cacheFilePath.isEmpty()) {
            callback.onJson(null, "无效的备份临时文件");
            return;
        }
        runCtl("backup-export", new String[]{cacheFilePath}, 120, callback);
    }

    static void backupPreview(String cacheFilePath, JsonCallback callback) {
        if (cacheFilePath == null || cacheFilePath.isEmpty()) {
            callback.onJson(null, "无效的备份临时文件");
            return;
        }
        runCtl("backup-preview", new String[]{cacheFilePath}, 90, callback);
    }

    static void backupImport(String cacheFilePath, JsonCallback callback) {
        if (cacheFilePath == null || cacheFilePath.isEmpty()) {
            callback.onJson(null, "无效的备份临时文件");
            return;
        }
        runCtl("backup-import", new String[]{cacheFilePath}, 240, callback);
    }

    static void fetchLogBundle(JsonCallback callback) {
        runCtl("logs-bundle", null, 90, callback);
    }

    static void saveSubscriptions(Context context, JSONArray subscriptions, JsonCallback callback) {
        try {
            File dir = context.getCacheDir();
            if (!dir.exists() && !dir.mkdirs()) {
                callback.onJson(null, "无法创建缓存目录");
                return;
            }
            File file = new File(dir, "noad-subscriptions.json");
            JSONObject payload = new JSONObject();
            payload.put("subscriptions", subscriptions == null ? new JSONArray() : subscriptions);
            writeText(file, payload.toString());
            runCtl("subscriptions-set", new String[]{file.getAbsolutePath()}, 300, callback);
        } catch (Exception e) {
            callback.onJson(null, "写入临时订阅文件失败：" + e.getMessage());
        }
    }

    static void fetchExcludedApps(JsonCallback callback) {
        runCtl("app-exclude-get", null, 60, callback);
    }

    static void saveExcludedApps(Context context, JSONArray packages, JsonCallback callback) {
        try {
            File dir = context.getCacheDir();
            if (!dir.exists() && !dir.mkdirs()) {
                callback.onJson(null, "无法创建缓存目录");
                return;
            }
            File file = new File(dir, "noad-app-exclude.json");
            JSONObject payload = new JSONObject();
            payload.put("packages", packages == null ? new JSONArray() : packages);
            writeText(file, payload.toString());
            runCtl("app-exclude-set", new String[]{file.getAbsolutePath()}, 120, callback);
        } catch (Exception e) {
            callback.onJson(null, "写入临时排除列表失败：" + e.getMessage());
        }
    }

    private static void writeText(File file, String text) throws Exception {
        try (FileOutputStream out = new FileOutputStream(file)) {
            out.write((text == null ? "" : text).getBytes(StandardCharsets.UTF_8));
        }
    }
}
