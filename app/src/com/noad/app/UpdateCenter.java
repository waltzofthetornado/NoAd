package com.noad.app;

import android.app.Activity;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.net.Uri;
import android.os.Bundle;
import android.provider.Settings;
import android.text.format.Formatter;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

/** One manual fetch, two independently versioned artifacts. */
public final class UpdateCenter extends Activity {
    private LinearLayout page;
    private TextView message;
    private String module;
    private AppUpdater.Release latest;
    private boolean busy, ready;

    static String appVersion(Context c) {
        try { return c.getPackageManager().getPackageInfo(c.getPackageName(), 0).versionName; }
        catch (Exception e) { return ""; }
    }
    static int code(Context c) {
        try { return c.getPackageManager().getPackageInfo(c.getPackageName(), 0).versionCode; }
        catch (Exception e) { return -1; }
    }
    static boolean newer(Context c, String version, int remote) {
        int local = code(c);
        return local > 0 && (remote > 0 ? remote > local : AppUpdater.isNewer(version, appVersion(c)));
    }
    static boolean hasUpdate(Context c, String module) {
        SharedPreferences s = c.getSharedPreferences("update_check", MODE_PRIVATE);
        return (!module.isEmpty() && AppUpdater.isNewer(s.getString("module", ""), module))
                || newer(c, s.getString("app", ""), s.getInt("code", 0));
    }
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        Ui.applySystemBars(this);
        module = getIntent().getStringExtra("module");
        if (module == null) module = "";
        ScrollView scroll = new ScrollView(this);
        scroll.setBackgroundColor(Ui.color(this, R.color.bg));
        page = new LinearLayout(this);
        page.setOrientation(LinearLayout.VERTICAL);
        int pad = Ui.dp(this, 16);
        page.setPadding(pad, pad, pad, pad * 2);
        scroll.addView(page);
        setContentView(scroll);
        check();
    }
    private boolean gone() { return isFinishing() || isDestroyed(); }
    private void check() {
        if (busy) return;
        busy = true; latest = null; ready = false;
        render("正在检查 GitHub Releases…");
        AppUpdater.checkLatest((r, error) -> {
            if (gone()) return;
            busy = false;
            if (r == null || error != null) { render(error == null ? "未找到发布信息" : error); return; }
            latest = r;
            getSharedPreferences("update_check", MODE_PRIVATE).edit()
                    .putString("module", r.downloadUrl.isEmpty() ? "" : r.tagName)
                    .putString("app", r.apk == null ? "" : r.apk.tagName)
                    .putInt("code", r.apk == null ? 0 : r.apk.versionCode).apply();
            render("已检查 · 两项可分别更新");
        });
    }
    private void render(String info) {
        page.removeAllViews();
        page.addView(Ui.textButton(this, "‹  返回", v -> finish()));
        page.addView(Ui.text(this, "更新中心", 26, R.color.label, Ui.semibold(this)));
        message = Ui.text(this, info, 14, R.color.secondary, Ui.regular(this));
        message.setAccessibilityLiveRegion(android.view.View.ACCESSIBILITY_LIVE_REGION_POLITE);
        page.addView(message);
        card(false, latest);
        card(true, latest == null ? null : latest.apk);
        if (!busy) page.addView(Ui.textButton(this, "重新检查", v -> check()));
        if (latest != null && !latest.body.isEmpty()) {
            page.addView(Ui.sectionLabel(this, "更新说明"));
            page.addView(Ui.text(this, latest.body, 14, R.color.secondary, Ui.regular(this)));
        }
    }
    private void card(boolean apk, AppUpdater.Release remote) {
        String local = apk ? appVersion(this) : module;
        boolean available = remote != null && !remote.downloadUrl.isEmpty();
        boolean upgrade = available && (apk ? newer(this, remote.tagName, remote.versionCode)
                : !local.isEmpty() && AppUpdater.isNewer(remote.tagName, local));
        page.addView(Ui.sectionLabel(this, apk ? "设置应用 · APK" : "系统模块 · ZIP"));
        LinearLayout box = Ui.card(this);
        int p = Ui.dp(this, 16);
        box.setPadding(p, p, p, p);
        String title = local.isEmpty() ? "未读取到当前版本" : "当前  " + local;
        box.addView(Ui.text(this, title, 18, R.color.label, Ui.semibold(this)));
        String text = available ? "发布版本  " + remote.tagName + (remote.size > 0 ? "  ·  " + Formatter.formatFileSize(this, remote.size) : "") : latest == null ? "等待检查结果" : "本次未提供此组件";
        if (available && !upgrade && !local.isEmpty()) text += "  ·  无需更新";
        box.addView(Ui.text(this, text, 14, R.color.secondary, Ui.regular(this)));
        box.addView(Ui.text(this, apk ? "由系统确认覆盖安装，无需重启" : "下载后需手动刷入并重启", 13, R.color.secondary, Ui.regular(this)));
        if (upgrade && !busy) box.addView(Ui.filledButton(this, apk ? (ready ? "继续安装" : "下载并安装应用") : "下载模块包", v -> {
            if (apk && ready) install(); else download(remote);
        }));
        page.addView(box);
    }
    private void download(AppUpdater.Release r) {
        if (busy) return;
        busy = true; render("正在下载 " + r.assetName);
        AppUpdater.download(this, r, n -> { if (!gone()) message.setText("下载进度  " + n + "%"); }, (file, err) -> {
            if (gone()) return;
            if (file == null || err != null) { busy = false; render(err == null ? "下载失败" : err); return; }
            if (r.isApp) {
                ready = true; busy = false; render("应用已通过校验，等待系统确认"); install();
            } else {
                message.setText("校验通过，正在保存…");
                AppUpdater.saveToDownload(r, file, (path, error) -> {
                    file.delete();
                    if (gone()) return;
                    busy = false;
                    render(error != null ? error : "已保存到 " + path + "，请在模块管理器中刷入并重启。");
                });
            }
        });
    }
    private void install() {
        try {
            if (!getPackageManager().canRequestPackageInstalls()) {
                MaterialDialog.showConfirm(this, "允许安装应用", "请在系统设置中允许 NoAd 安装应用，返回后点击「继续安装」。", "去设置", "取消", false, () -> {
                    try { startActivity(new Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:" + getPackageName()))); }
                    catch (Exception e) { message.setText("请在系统设置中手动允许安装未知应用。"); }
                });
                return;
            }
            startActivity(new Intent(Intent.ACTION_VIEW).setDataAndType(UpdateProvider.URI, UpdateProvider.TYPE)
                    .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION));
        } catch (Exception e) { message.setText("无法打开系统安装器，请从 GitHub Release 手动安装。"); }
    }
}
