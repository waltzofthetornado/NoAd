package com.noad.app;

import android.app.Activity;
import android.app.Dialog;
import android.content.Intent;
import android.net.Uri;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.text.SimpleDateFormat;
import java.util.Date;
import java.util.Locale;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * User-data export/import through SAF. Root writes/reads only app-private cache
 * files; the snapshot itself is never passed through RootShell's stdout.
 */
public class BackupActivity extends Activity {
    private static final int REQ_EXPORT = 4301;
    private static final int REQ_IMPORT = 4302;
    private static final long MAX_BACKUP_BYTES = 16L * 1024L * 1024L;

    private TextView exportButton;
    private TextView importButton;
    private TextView refreshButton;
    private TextView statusText;
    private Dialog activeProgress;
    private boolean busy;
    private boolean destroyed;
    private File pendingImportFile;
    private final ExecutorService io = Executors.newSingleThreadExecutor();
    private final Handler main = new Handler(Looper.getMainLooper());

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        Ui.applySystemBars(this);
        buildUi();
        refreshStatus();
    }

    @Override
    protected void onDestroy() {
        destroyed = true;
        dismissProgress();
        io.shutdownNow();
        deleteTemp(pendingImportFile);
        pendingImportFile = null;
        super.onDestroy();
    }

    private void buildUi() {
        LinearLayout outer = new LinearLayout(this);
        outer.setOrientation(LinearLayout.VERTICAL);
        outer.setBackgroundColor(Ui.color(this, R.color.bg));

        LinearLayout topBar = Ui.topBar(this, "备份与恢复", true);
        outer.addView(topBar);

        ScrollView scroll = new ScrollView(this);
        scroll.setFillViewport(true);
        scroll.setClipToPadding(false);
        scroll.setOverScrollMode(View.OVER_SCROLL_NEVER);
        scroll.setLayoutParams(new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f));
        LinearLayout content = new LinearLayout(this);
        content.setOrientation(LinearLayout.VERTICAL);
        content.setPadding(Ui.dp(this, 16), 0, Ui.dp(this, 16), Ui.dp(this, 34));
        scroll.addView(content, new ScrollView.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));

        TextView warning = Ui.text(this,
                "备份是未加密的 JSON 文本，只包含本机 NoAd 的设置、自定义规则、规则集订阅和排除应用。"
                        + "其中可能包含带访问令牌的订阅地址，请妥善保管，不要随意分享。\n\n"
                        + "不会备份 AI 接口配置或 API Key，也不会包含日志、统计、规则缓存、程序或脚本。",
                13f, R.color.secondary, Ui.regular(this));
        warning.setLineSpacing(Ui.dp(this, 2f), 1f);
        LinearLayout.LayoutParams wlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        wlp.topMargin = Ui.dp(this, 8);
        content.addView(warning, wlp);

        TextView exportTitle = Ui.text(this, "导出备份", 15f, R.color.label, Ui.medium(this));
        LinearLayout.LayoutParams etlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        etlp.topMargin = Ui.dp(this, 24);
        content.addView(exportTitle, etlp);
        TextView exportDesc = Ui.text(this,
                "选择保存位置并生成 noad-backup 时间戳 JSON 文件。系统文件选择器决定文件去向，NoAd 不需要存储权限。",
                13f, R.color.secondary, Ui.regular(this));
        exportDesc.setLineSpacing(Ui.dp(this, 1.8f), 1f);
        LinearLayout.LayoutParams edlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        edlp.topMargin = Ui.dp(this, 4);
        content.addView(exportDesc, edlp);
        exportButton = Ui.filledButton(this, "导出配置备份", v -> chooseExportDestination());
        LinearLayout.LayoutParams eblp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        eblp.topMargin = Ui.dp(this, 10);
        content.addView(exportButton, eblp);

        TextView importTitle = Ui.text(this, "从备份恢复", 15f, R.color.label, Ui.medium(this));
        LinearLayout.LayoutParams itlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        itlp.topMargin = Ui.dp(this, 28);
        content.addView(importTitle, itlp);
        TextView importDesc = Ui.text(this,
                "先选择备份文件并查看摘要与差异，只有明确确认后才会覆盖当前设置和规则。"
                        + "恢复过程不联网下载规则集；已启用的外部规则集请在恢复后手动更新。",
                13f, R.color.secondary, Ui.regular(this));
        importDesc.setLineSpacing(Ui.dp(this, 1.8f), 1f);
        LinearLayout.LayoutParams idlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        idlp.topMargin = Ui.dp(this, 4);
        content.addView(importDesc, idlp);
        importButton = Ui.filledButton(this, "选择备份并预览", v -> chooseImportFile());
        LinearLayout.LayoutParams iblp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        iblp.topMargin = Ui.dp(this, 10);
        content.addView(importButton, iblp);

        TextView overwriteWarning = Ui.text(this,
                "注意：确认恢复会完整覆盖备份中包含的全部项目，恢复备份中的总开关状态也可能立即启用过滤。"
                        + "如果写入或重建 Hosts 失败，后端会尝试回滚到恢复前的文件。",
                13f, R.color.secondary, Ui.medium(this));
        overwriteWarning.setLineSpacing(Ui.dp(this, 2f), 1f);
        LinearLayout.LayoutParams owlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        owlp.topMargin = Ui.dp(this, 18);
        content.addView(overwriteWarning, owlp);

        refreshButton = Ui.textButton(this, "刷新当前配置摘要", v -> refreshStatus());
        LinearLayout.LayoutParams rlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        rlp.topMargin = Ui.dp(this, 14);
        rlp.gravity = Gravity.START;
        content.addView(refreshButton, rlp);

        statusText = Ui.text(this, "", 13f, R.color.secondary, Ui.regular(this));
        statusText.setLineSpacing(Ui.dp(this, 2f), 1f);
        LinearLayout.LayoutParams slp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        slp.topMargin = Ui.dp(this, 4);
        content.addView(statusText, slp);

        setButtonsEnabled(false);
        outer.addView(scroll);
        setContentView(outer);
    }

    private void dismissProgress() {
        if (activeProgress != null) {
            try {
                activeProgress.dismiss();
            } catch (Exception ignored) {
            }
            activeProgress = null;
        }
    }

    private void showProgress(String message) {
        dismissProgress();
        activeProgress = MaterialDialog.showProgress(this, message);
    }

    private void setButtonsEnabled(boolean enabled) {
        boolean on = enabled && !busy;
        for (TextView button : new TextView[]{exportButton, importButton, refreshButton}) {
            if (button == null) continue;
            button.setEnabled(on);
            button.setAlpha(on ? 1f : 0.38f);
        }
    }

    private void setBusy(boolean value) {
        busy = value;
        setButtonsEnabled(true);
    }

    private static void deleteTemp(File file) {
        if (file != null && file.exists()) {
            //noinspection ResultOfMethodCallIgnored
            file.delete();
        }
    }

    private static String errorFrom(JSONObject json, String error, String fallback) {
        if (error != null) return error;
        if (json != null) return json.optString("error", fallback);
        return fallback;
    }

    private static String boolLabel(boolean value) {
        return value ? "开启" : "关闭";
    }

    private static String arrayText(JSONArray array) {
        if (array == null) return "";
        StringBuilder out = new StringBuilder();
        for (int i = 0; i < array.length(); i++) {
            String value = array.optString(i, "").trim();
            if (value.isEmpty()) continue;
            if (out.length() > 0) out.append(" ");
            out.append(value);
        }
        return out.toString();
    }

    private static void addBoolDiff(StringBuilder out, JSONObject incoming, JSONObject current,
                                    String key, String label, int[] changes) {
        if (incoming == null) return;
        boolean next = incoming.optBoolean(key, false);
        if (current == null) {
            out.append("• ").append(label).append("：").append(boolLabel(next)).append('\n');
            return;
        }
        boolean now = current.optBoolean(key, false);
        if (now != next) {
            changes[0]++;
            out.append("• ").append(label).append("：").append(boolLabel(now))
                    .append(" → ").append(boolLabel(next)).append("（将更改）\n");
        }
    }

    private static void addIntDiff(StringBuilder out, JSONObject incoming, JSONObject current,
                                   String key, String label, String suffix, int[] changes) {
        if (incoming == null) return;
        int next = incoming.optInt(key, 0);
        if (current == null) {
            out.append("• ").append(label).append("：").append(next).append(suffix).append('\n');
            return;
        }
        int now = current.optInt(key, 0);
        if (now != next) {
            changes[0]++;
            out.append("• ").append(label).append("：").append(now).append(suffix)
                    .append(" → ").append(next).append(suffix).append("（将更改）\n");
        }
    }

    private static String previewMessage(JSONObject response) {
        JSONObject incoming = response.optJSONObject("incoming");
        JSONObject currentSummary = response.optJSONObject("current");
        if (incoming == null) return "后端没有返回可预览的备份摘要。";
        JSONObject nextCfg = incoming.optJSONObject("config");
        JSONObject nowCfg = currentSummary == null ? null : currentSummary.optJSONObject("config");
        StringBuilder out = new StringBuilder();
        out.append("此操作会用备份完整覆盖本机设置和规则。请核对摘要：\n\n");
        out.append("导出时间：").append(incoming.optString("exported_at", "未知")).append('\n');
        out.append("来源版本：").append(incoming.optString("source_version", "未知")).append('\n');
        out.append("备份格式版本：").append(incoming.optInt("version", 1)).append("\n\n");
        out.append("配置变化：\n");
        int[] changes = new int[]{0};
        addBoolDiff(out, nextCfg, nowCfg, "enabled", "总开关", changes);
        addBoolDiff(out, nextCfg, nowCfg, "hosts_enabled", "Hosts 过滤", changes);
        addBoolDiff(out, nextCfg, nowCfg, "dns_enabled", "DNS 过滤", changes);
        addBoolDiff(out, nextCfg, nowCfg, "vpn_compat", "VPN 兼容", changes);
        addBoolDiff(out, nextCfg, nowCfg, "cleanup_enabled", "自动清理", changes);
        addBoolDiff(out, nextCfg, nowCfg, "hosts_auto_update", "自动更新 Hosts", changes);
        addIntDiff(out, nextCfg, nowCfg, "cleanup_interval_hours", "清理间隔", " 小时", changes);
        addIntDiff(out, nextCfg, nowCfg, "hosts_update_interval_hours", "更新间隔", " 小时", changes);
        String nextUpstreams = nextCfg == null ? "" : arrayText(nextCfg.optJSONArray("dns_upstreams"));
        if (nextCfg != null) {
            String nowUpstreams = nowCfg == null ? null : arrayText(nowCfg.optJSONArray("dns_upstreams"));
            if (nowUpstreams == null) {
                out.append("• DNS 上游：").append(nextUpstreams.isEmpty() ? "无" : nextUpstreams).append('\n');
            } else if (!nowUpstreams.equals(nextUpstreams)) {
                changes[0]++;
                out.append("• DNS 上游：").append(nowUpstreams).append(" → ")
                        .append(nextUpstreams).append("（将更改）\n");
            }
        }
        if (changes[0] == 0 && nowCfg != null) out.append("• 所有设置项与当前相同。\n");
        out.append("\n将恢复的内容：\n");
        out.append("• 自定义 Hosts：").append(incoming.optInt("custom_hosts_rules", 0))
                .append(" 条（").append(incoming.optInt("custom_hosts_bytes", 0)).append(" 字节）\n");
        out.append("• 域名白名单：").append(incoming.optInt("allowlist_rules", 0))
                .append(" 条（").append(incoming.optInt("allowlist_bytes", 0)).append(" 字节）\n");
        out.append("• 规则集订阅：").append(incoming.optInt("subscriptions", 0))
                .append(" 个，其中启用 ").append(incoming.optInt("enabled_subscriptions", 0)).append(" 个\n");
        out.append("• 排除应用：").append(incoming.optInt("excluded_packages", 0)).append(" 个\n");
        JSONArray warnings = response.optJSONArray("warnings");
        if (warnings != null && warnings.length() > 0) {
            out.append("\n注意：\n");
            for (int i = 0; i < warnings.length(); i++) {
                String warning = warnings.optString(i, "").trim();
                if (!warning.isEmpty()) out.append("• ").append(warning).append('\n');
            }
        }
        if (!response.optString("current_error", "").isEmpty()) {
            out.append("\n无法读取当前配置进行比较：").append(response.optString("current_error", "")).append('\n');
        }
        out.append("\n是否确认覆盖当前配置并恢复？");
        return out.toString();
    }

    private void chooseExportDestination() {
        if (busy) return;
        Intent intent = new Intent(Intent.ACTION_CREATE_DOCUMENT);
        intent.addCategory(Intent.CATEGORY_OPENABLE);
        intent.setType("application/json");
        String stamp = new SimpleDateFormat("yyyyMMdd-HHmmss", Locale.US).format(new Date());
        intent.putExtra(Intent.EXTRA_TITLE, "noad-backup-" + stamp + ".json");
        try {
            startActivityForResult(intent, REQ_EXPORT);
        } catch (Exception e) {
            MaterialDialog.showAlert(this, "无法打开文件选择器", String.valueOf(e.getMessage()), "好", null);
        }
    }

    private void chooseImportFile() {
        if (busy) return;
        Intent intent = new Intent(Intent.ACTION_OPEN_DOCUMENT);
        intent.addCategory(Intent.CATEGORY_OPENABLE);
        // Some document providers report JSON as text/plain or octet-stream.
        // The backend validates the actual contents, so allow selecting any
        // stream here rather than hiding a valid backup behind a MIME filter.
        intent.setType("*/*");
        intent.putExtra(Intent.EXTRA_MIME_TYPES, new String[]{
                "application/json", "text/json", "text/plain", "application/octet-stream"
        });
        try {
            startActivityForResult(intent, REQ_IMPORT);
        } catch (Exception e) {
            MaterialDialog.showAlert(this, "无法打开文件选择器", String.valueOf(e.getMessage()), "好", null);
        }
    }

    @Override
    protected void onActivityResult(int requestCode, int resultCode, Intent data) {
        super.onActivityResult(requestCode, resultCode, data);
        if (resultCode != RESULT_OK || data == null || data.getData() == null) return;
        Uri uri = data.getData();
        if (requestCode == REQ_EXPORT) exportTo(uri);
        else if (requestCode == REQ_IMPORT) importFrom(uri);
    }

    private void exportTo(final Uri uri) {
        if (busy) return;
        setBusy(true);
        showProgress("正在生成配置备份…");
        final File temp;
        try {
            temp = File.createTempFile("noad-export-", ".json", getCacheDir());
        } catch (IOException e) {
            dismissProgress();
            setBusy(false);
            MaterialDialog.showAlert(this, "无法创建临时文件", String.valueOf(e.getMessage()), "好", null);
            return;
        }
        NoadModule.backupExport(temp.getAbsolutePath(), (json, error) -> {
            if (destroyed || isFinishing()) {
                deleteTemp(temp);
                return;
            }
            if (error != null || json == null || !json.optBoolean("ok", false)) {
                deleteTemp(temp);
                dismissProgress();
                setBusy(false);
                MaterialDialog.showAlert(this, "导出失败",
                        errorFrom(json, error, "生成备份失败"), "好", null);
                return;
            }
            showProgress("正在写入所选文件…");
            io.execute(() -> {
                String failure = null;
                try {
                    copyTempToUri(temp, uri);
                } catch (Exception e) {
                    failure = e.getMessage() == null ? e.toString() : e.getMessage();
                } finally {
                    deleteTemp(temp);
                }
                final String message = failure;
                main.post(() -> {
                    if (destroyed || isFinishing()) return;
                    dismissProgress();
                    setBusy(false);
                    if (message != null) {
                        MaterialDialog.showAlert(this, "写入备份文件失败", message, "好", null);
                    } else {
                        MaterialDialog.showAlert(this, "备份已导出",
                                "已写入所选的 JSON 文件。备份为未加密文本，请妥善保管。", "好", null);
                    }
                });
            });
        });
    }

    private void importFrom(final Uri uri) {
        if (busy) return;
        deleteTemp(pendingImportFile);
        pendingImportFile = null;
        setBusy(true);
        showProgress("正在读取并校验备份…");
        io.execute(() -> {
            File temp = null;
            String failure = null;
            try {
                if (!getCacheDir().exists() && !getCacheDir().mkdirs()) {
                    throw new IOException("无法创建缓存目录");
                }
                temp = File.createTempFile("noad-import-", ".json", getCacheDir());
                copyUriToTemp(uri, temp);
            } catch (Exception e) {
                failure = e.getMessage() == null ? e.toString() : e.getMessage();
                deleteTemp(temp);
                temp = null;
            }
            final File prepared = temp;
            final String copyError = failure;
            main.post(() -> {
                if (destroyed || isFinishing()) {
                    deleteTemp(prepared);
                    return;
                }
                if (copyError != null || prepared == null) {
                    dismissProgress();
                    setBusy(false);
                    MaterialDialog.showAlert(this, "读取备份失败",
                            copyError == null ? "没有可读取的数据" : copyError, "好", null);
                    return;
                }
                pendingImportFile = prepared;
                showProgress("正在校验备份并生成预览…");
                NoadModule.backupPreview(prepared.getAbsolutePath(), (json, error) -> {
                    if (destroyed || isFinishing()) {
                        deleteTemp(prepared);
                        return;
                    }
                    dismissProgress();
                    setBusy(false);
                    if (error != null || json == null || !json.optBoolean("ok", false)) {
                        deleteTemp(pendingImportFile);
                        pendingImportFile = null;
                        MaterialDialog.showAlert(this, "备份无法导入",
                                errorFrom(json, error, "备份校验失败"), "好", null);
                        return;
                    }
                    final String message = previewMessage(json);
                    MaterialDialog.showConfirm(this, "确认覆盖并恢复？", message,
                            "覆盖并恢复", "取消", true, this::applyPendingImport);
                });
            });
        });
    }

    private void applyPendingImport() {
        if (busy) return;
        final File temp = pendingImportFile;
        if (temp == null || !temp.isFile()) {
            MaterialDialog.showAlert(this, "恢复失败", "临时备份文件已不存在，请重新选择。", "好", null);
            return;
        }
        setBusy(true);
        showProgress("正在恢复配置并重建 Hosts…");
        NoadModule.backupImport(temp.getAbsolutePath(), (json, error) -> {
            if (destroyed || isFinishing()) {
                deleteTemp(temp);
                return;
            }
            deleteTemp(temp);
            if (pendingImportFile == temp) pendingImportFile = null;
            dismissProgress();
            setBusy(false);
            if (error != null || json == null || !json.optBoolean("ok", false)) {
                MaterialDialog.showAlert(this, "恢复失败",
                        errorFrom(json, error, "恢复配置失败") + "\n\n后端在写入或重建失败时会尝试回滚；"
                                + "请查看首页保护状态与日志确认当前规则。", "好", null);
                return;
            }
            JSONObject summary = json.optJSONObject("summary");
            int subs = summary == null ? 0 : summary.optInt("enabled_subscriptions", 0);
            String message = "配置、规则、规则集订阅和排除应用已恢复，Hosts 已从本地数据重建。";
            if (subs > 0) {
                message += "\n\n有 " + subs + " 个已启用外部规则集尚未重新下载。"
                        + "此操作不会联网，请返回规则集订阅页面点击「立即更新全部规则」。";
            }
            message += "\n\n过滤服务会自动热重载，请在首页确认保护状态。";
            MaterialDialog.showAlert(this, "恢复成功", message, "好", this::refreshStatus);
        });
    }

    private void refreshStatus() {
        if (busy || destroyed || isFinishing()) return;
        setBusy(true);
        showProgress("正在读取当前配置…");
        NoadModule.fetchStatus((json, error) -> {
            if (destroyed || isFinishing()) return;
            dismissProgress();
            setBusy(false);
            if (error != null || json == null || !json.optBoolean("ok", false)) {
                statusText.setText("读取当前配置失败：" + errorFrom(json, error, "未知错误"));
                return;
            }
            JSONObject cfg = json.optJSONObject("config");
            boolean enabled = cfg != null && cfg.optBoolean("enabled", false);
            boolean daemon = json.optBoolean("daemon_running", false);
            String upstreams = cfg == null ? "" : arrayText(cfg.optJSONArray("dns_upstreams"));
            statusText.setText("当前配置：总开关" + boolLabel(enabled)
                    + " · 后台服务" + (daemon ? "运行中" : "未运行")
                    + "\nDNS 上游：" + (upstreams.isEmpty() ? "未读取到" : upstreams)
                    + "\n这里只显示简要状态；备份和恢复以预览确认的完整内容为准。");
        });
    }

    private void copyUriToTemp(Uri uri, File target) throws IOException {
        final InputStream in = getContentResolver().openInputStream(uri);
        if (in == null) throw new IOException("无法打开所选文件");
        try (InputStream source = in; FileOutputStream out = new FileOutputStream(target)) {
            byte[] buffer = new byte[64 * 1024];
            long total = 0;
            int n;
            while ((n = source.read(buffer)) > 0) {
                total += n;
                if (total > MAX_BACKUP_BYTES) {
                    throw new IOException("备份文件超过 16 MiB 限制");
                }
                out.write(buffer, 0, n);
            }
            out.flush();
        }
    }

    private void copyTempToUri(File temp, Uri uri) throws IOException {
        if (temp.length() > MAX_BACKUP_BYTES) throw new IOException("备份文件超过 16 MiB 限制");
        OutputStream out = getContentResolver().openOutputStream(uri, "wt");
        if (out == null) throw new IOException("无法打开导出目标");
        try (FileInputStream in = new FileInputStream(temp); OutputStream target = out) {
            byte[] buffer = new byte[64 * 1024];
            int n;
            while ((n = in.read(buffer)) > 0) target.write(buffer, 0, n);
            target.flush();
        }
    }
}
