package com.noad.app;

import android.app.Activity;
import android.app.Dialog;
import android.content.Intent;
import android.content.res.ColorStateList;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.text.TextUtils;
import android.text.format.Formatter;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import org.json.JSONArray;
import org.json.JSONObject;

import java.text.NumberFormat;
import java.text.SimpleDateFormat;
import java.util.Date;
import java.util.Locale;
import java.util.concurrent.TimeUnit;

/** Main NoAd settings screen. UI is built in code and follows Material 3 settings conventions. */
public class MainActivity extends Activity {
    private static final int REQ_RULES = 41;
    private static final String RULES_MODE_HOSTS = "hosts";
    private static final String RULES_MODE_HTTPS = "https";


    private LinearLayout root;
    private ScrollView scrollView;
    private LinearLayout content;
    private ImageView refreshButton;

    private StatusModel status;
    private String loadError;
    private boolean loadingStatus;
    private boolean actionBusy;
    private boolean hasResumed;
    private Dialog activeProgress;

    private final Handler handler = new Handler(Looper.getMainLooper());

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        Ui.applySystemBars(this);
        AppLog.i("ui", "MainActivity 已创建");
        buildRoot();
        reloadStatus(false);
    }

    @Override
    protected void onResume() {
        super.onResume();
        Ui.applySystemBars(this);
        if (hasResumed && !actionBusy) {
            reloadStatus(false);
        }
        hasResumed = true;
    }

    @Override
    protected void onDestroy() {
        handler.removeCallbacksAndMessages(null);
        dismissProgress();
        super.onDestroy();
    }

    private void buildRoot() {
        root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        root.setBackgroundColor(Ui.color(this, R.color.bg));

        LinearLayout bar = Ui.topBar(this, "NoAd", false);
        refreshButton = Ui.iconButton(this, R.drawable.ic_refresh, R.color.blue, "刷新状态", v -> {
            if (!loadingStatus && !actionBusy) reloadStatus(false);
        });
        refreshButton.setAlpha(0.3f);
        bar.addView(refreshButton);
        root.addView(bar);

        scrollView = new ScrollView(this);
        scrollView.setFillViewport(true);
        scrollView.setClipToPadding(false);
        scrollView.setOverScrollMode(View.OVER_SCROLL_NEVER);
        scrollView.setBackgroundColor(Ui.color(this, R.color.bg));
        content = new LinearLayout(this);
        content.setOrientation(LinearLayout.VERTICAL);
        content.setPadding(Ui.dp(this, 16), Ui.dp(this, 2), Ui.dp(this, 16), Ui.dp(this, 30));
        scrollView.addView(content, new ScrollView.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));
        root.addView(scrollView, new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f));
        setContentView(root);
    }

    private boolean canModify() {
        return status != null && status.moduleFound && status.daemonRunning && !actionBusy && !loadingStatus;
    }

    private boolean canMaintain() {
        return status != null && status.moduleFound && !actionBusy && !loadingStatus;
    }

    private void reloadStatus(final boolean unlockAfter) {
        if (isFinishing() || isDestroyed()) return;
        if (loadingStatus) {
            handler.postDelayed(() -> reloadStatus(unlockAfter), 400);
            return;
        }
        loadingStatus = true;
        render();
        NoadModule.fetchStatus((json, error) -> {
            if (isFinishing() || isDestroyed()) return;
            loadingStatus = false;
            if (unlockAfter) actionBusy = false;
            if (json != null) {
                status = StatusModel.parse(json);
                loadError = null;
                AppLog.i("status", "状态刷新成功：module=" + status.moduleVersion
                        + " daemon=" + status.daemonRunning + " enabled=" + status.config.enabled);
                render();
                return;
            }
            if (status == null) {
                loadError = error == null ? "未知错误" : error;
                AppLog.w("status", "读取状态失败：" + loadError);
                render();
                return;
            }
            AppLog.w("status", "刷新状态失败：" + (error == null ? "未知错误" : error));
            render();
            MaterialDialog.showAlert(this, "刷新状态失败", error == null ? "未知错误" : error, "好", null);
        });
    }

    private void render() {
        int scrollY = scrollView.getScrollY();
        content.removeAllViews();
        boolean available = !loadingStatus && !actionBusy;
        refreshButton.setAlpha(available ? 1f : 0.3f);
        if (status == null) {
            if (loadingStatus) addLoadingCard();
            else addErrorCard();
        } else {
            addHero();
            addWarnings();
            addProtectionSection();
            addMaintenanceSection();
            addStatsSection();
            addAbout();
            addFooter();
        }
        scrollView.post(() -> {
            if (scrollView != null) scrollView.scrollTo(0, scrollY);
        });
    }

    private void addLoadingCard() {
        LinearLayout card = Ui.card(this);
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        lp.topMargin = Ui.dp(this, 18);
        card.setLayoutParams(lp);
        card.setGravity(Gravity.CENTER);
        card.setPadding(Ui.dp(this, 20), Ui.dp(this, 28), Ui.dp(this, 20), Ui.dp(this, 24));

        android.widget.ProgressBar bar = new android.widget.ProgressBar(this);
        bar.setIndeterminate(true);
        bar.setIndeterminateTintList(ColorStateList.valueOf(Ui.color(this, R.color.blue)));
        LinearLayout.LayoutParams blp = new LinearLayout.LayoutParams(Ui.dp(this, 32), Ui.dp(this, 32));
        blp.gravity = Gravity.CENTER_HORIZONTAL;
        card.addView(bar, blp);

        TextView tv = Ui.text(this, "正在连接 NoAd…", 14f, R.color.secondary, Ui.regular(this));
        tv.setGravity(Gravity.CENTER);
        LinearLayout.LayoutParams tlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        tlp.topMargin = Ui.dp(this, 12);
        tlp.gravity = Gravity.CENTER_HORIZONTAL;
        card.addView(tv, tlp);
        content.addView(card);
    }

    private void addErrorCard() {
        LinearLayout card = Ui.card(this);
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        lp.topMargin = Ui.dp(this, 18);
        card.setLayoutParams(lp);
        card.setPadding(Ui.dp(this, 20), Ui.dp(this, 20), Ui.dp(this, 20), Ui.dp(this, 20));

        LinearLayout top = new LinearLayout(this);
        top.setOrientation(LinearLayout.HORIZONTAL);
        top.setGravity(Gravity.CENTER_VERTICAL);
        View tile = Ui.iconTile(this, R.drawable.ic_warning, R.color.orange);
        top.addView(tile);
        TextView title = Ui.text(this, "无法连接到 NoAd", 18f, R.color.label, Ui.semibold(this));
        LinearLayout.LayoutParams tlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        tlp.leftMargin = Ui.dp(this, 12);
        title.setLayoutParams(tlp);
        top.addView(title);
        card.addView(top);

        TextView body = Ui.text(this, loadError == null ? "请确认已安装 NoAd Magisk 模块并授予 Root 权限。" : loadError,
                13.5f, R.color.secondary, Ui.regular(this));
        body.setLineSpacing(Ui.dp(this, 2.5f), 1f);
        LinearLayout.LayoutParams blp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        blp.topMargin = Ui.dp(this, 12);
        body.setLayoutParams(blp);
        card.addView(body);

        TextView retry = Ui.filledButton(this, "重试", v -> {
            if (!actionBusy) reloadStatus(false);
        });
        LinearLayout.LayoutParams rlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        rlp.topMargin = Ui.dp(this, 18);
        retry.setLayoutParams(rlp);
        card.addView(retry);
        content.addView(card);
    }

    private void addHero() {
        boolean enabled = status.config.enabled;
        boolean active = enabled && status.moduleFound && status.daemonRunning;
        LinearLayout hero = new LinearLayout(this);
        hero.setOrientation(LinearLayout.VERTICAL);
        hero.setBackground(Ui.rounded(this,
                Ui.color(this, active ? R.color.hero_bg : R.color.hero_off_bg), 28));
        hero.setClipToOutline(true);
        hero.setPadding(Ui.dp(this, 20), Ui.dp(this, 18), Ui.dp(this, 18), Ui.dp(this, 18));
        LinearLayout.LayoutParams hlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        hlp.topMargin = Ui.dp(this, 4);
        hero.setLayoutParams(hlp);

        LinearLayout top = new LinearLayout(this);
        top.setOrientation(LinearLayout.HORIZONTAL);
        top.setGravity(Gravity.CENTER_VERTICAL);

        FrameLayout badge = new FrameLayout(this);
        badge.setBackground(Ui.rounded(this,
                Ui.color(this, active ? R.color.hero_badge : R.color.hero_off_badge), 22));
        badge.setLayoutParams(new LinearLayout.LayoutParams(Ui.dp(this, 44), Ui.dp(this, 44)));
        ImageView shield = Ui.iconView(this, R.drawable.ic_shield,
                Ui.color(this, active ? R.color.hero_icon : R.color.hero_off_icon), 24);
        badge.addView(shield, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        top.addView(badge);

        LinearLayout titles = new LinearLayout(this);
        titles.setOrientation(LinearLayout.VERTICAL);
        LinearLayout.LayoutParams tlp = new LinearLayout.LayoutParams(
                0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f);
        tlp.leftMargin = Ui.dp(this, 12);
        titles.setLayoutParams(tlp);

        TextView title = Ui.text(this, active ? "保护已开启" : "保护已暂停", 21f,
                active ? R.color.hero_on : R.color.hero_off_on, Ui.medium(this));
        titles.addView(title);
        String heroSub;
        if (!status.moduleFound) heroSub = "NoAd 模块不可用";
        else if (!status.daemonRunning) heroSub = "后台服务未运行";
        else if (!enabled) heroSub = "所有广告过滤已暂停";
        else if (status.runtime.vpnPaused) heroSub = "VPN / 加速器运行中，透明过滤已暂停";
        else if (!status.runtimeErrors().isEmpty()) heroSub = "部分防护异常，请查看下方提示";
        else heroSub = "正在过滤广告与追踪器";
        TextView sub = Ui.text(this, heroSub, 13f,
                active ? R.color.hero_sub : R.color.hero_off_sub, Ui.regular(this));
        LinearLayout.LayoutParams slp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        slp.topMargin = Ui.dp(this, 2);
        sub.setLayoutParams(slp);
        titles.addView(sub);
        top.addView(titles);

        final MaterialSwitch master = new MaterialSwitch(this);
        master.setChecked(enabled, false);
        master.setContentDescription("保护总开关");
        master.setEnabled(canModify());
        if (!canModify()) master.setAlpha(0.5f);
        master.setOnCheckedChangeListener((view, checked) -> requestConfig("enabled", checked ? "1" : "0"));
        top.addView(master);
        hero.addView(top);

        TextView summary = Ui.text(this, heroSummary(), 13f,
                active ? R.color.hero_sub : R.color.hero_off_sub, Ui.regular(this));
        summary.setMaxLines(2);
        summary.setEllipsize(TextUtils.TruncateAt.END);
        LinearLayout.LayoutParams smlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        smlp.topMargin = Ui.dp(this, 14);
        summary.setLayoutParams(smlp);
        hero.addView(summary);

        content.addView(hero);
    }

    private String heroSummary() {
        if (!status.moduleFound) return "请通过 Magisk 安装并重启设备";
        if (!status.daemonRunning) return "请重启设备以启动后台服务";
        if (!status.config.enabled) return "配置已保留，开启后自动恢复";
        return "已加载 " + number(status.hosts.count) + " 个域名 · " + status.activeFeatureCount() + " 项防护";
    }

    private void addWarnings() {
        if (!status.moduleFound) {
            addWarningCard("未检测到 NoAd 模块",
                    "请确认已在 Magisk 中安装 NoAd 模块并重启。若刚安装，请先重启设备后再打开本应用。");
            return;
        }
        if (!status.daemonRunning) {
            addWarningCard("后台服务未运行",
                    "NoAd 需要开机服务来应用 hosts/DNS/HTTPS 与定时清理。请重启设备；如果问题持续，请在 Magisk 中确认模块已启用。");
        }
        String errors = status.runtimeErrors();
        if (!errors.isEmpty()) {
            addWarningCard("部分防护异常", errors);
        }
    }

    private void addWarningCard(String titleText, String bodyText) {
        LinearLayout card = new LinearLayout(this);
        card.setOrientation(LinearLayout.VERTICAL);
        card.setBackground(Ui.rounded(this, Ui.color(this, R.color.error_card), 16));
        card.setPadding(Ui.dp(this, 16), Ui.dp(this, 14), Ui.dp(this, 16), Ui.dp(this, 14));
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        lp.topMargin = Ui.dp(this, 14);
        card.setLayoutParams(lp);

        LinearLayout top = new LinearLayout(this);
        top.setOrientation(LinearLayout.HORIZONTAL);
        top.setGravity(Gravity.CENTER_VERTICAL);
        View tile = Ui.iconTile(this, R.drawable.ic_warning, R.color.orange);
        top.addView(tile);
        TextView title = Ui.text(this, titleText, 15.5f, R.color.label, Ui.semibold(this));
        LinearLayout.LayoutParams tlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        tlp.leftMargin = Ui.dp(this, 10);
        title.setLayoutParams(tlp);
        top.addView(title);
        card.addView(top);

        TextView body = Ui.text(this, bodyText, 12.5f, R.color.secondary, Ui.regular(this));
        body.setLineSpacing(Ui.dp(this, 2f), 1f);
        LinearLayout.LayoutParams blp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        blp.topMargin = Ui.dp(this, 8);
        body.setLayoutParams(blp);
        card.addView(body);
        content.addView(card);
    }

    private MaterialSwitch makeSwitch(boolean checked, boolean enabled, MaterialSwitch.OnCheckedChangeListener listener) {
        MaterialSwitch sw = new MaterialSwitch(this);
        sw.setChecked(checked, false);
        sw.setEnabled(enabled);
        sw.setOnCheckedChangeListener(listener);
        return sw;
    }

    private void addProtectionSection() {
        content.addView(Ui.sectionLabel(this, "防护"));
        boolean modify = canModify();
        boolean maintain = canMaintain();

        // Hosts
        LinearLayout hostsCard = newProtectionCard(true);
        MaterialSwitch hostsSwitch = makeSwitch(status.config.hostsEnabled, modify,
                (v, checked) -> requestConfig("hosts_enabled", checked ? "1" : "0"));
        hostsSwitch.setContentDescription("Hosts 规则开关");
        String hostsSub;
        if (!status.config.hostsEnabled) hostsSub = "已关闭";
        else if (!status.config.enabled) hostsSub = "已配置 · 全局保护已暂停";
        else if (status.hosts.count == 0) hostsSub = "规则尚未加载";
        else hostsSub = "已加载 " + number(status.hosts.count) + " 条 · 更新于 " + relativeTime(status.hosts.lastUpdateUnix);
        addRow(hostsCard, Ui.row(this, R.drawable.ic_shield, R.color.orange, "Hosts 规则", hostsSub,
                hostsSwitch, false, modify, null), true);
        LinearLayout hostsActions = Ui.actionGroup(this);
        addProtectionAction(hostsActions, R.drawable.ic_rules, "Hosts 规则管理",
                "自定义域名与白名单", maintain, true, v -> openRules(RULES_MODE_HOSTS));
        addProtectionAction(hostsActions, R.drawable.ic_globe, "规则集订阅",
                "管理外部规则集与镜像地址", maintain, true, v -> {
                    if (!canMaintain()) return;
                    startActivity(new Intent(MainActivity.this, SubscriptionsActivity.class));
                });
        String updateSub = status.hosts.lastUpdateUnix > 0
                ? "上次更新 " + relativeTime(status.hosts.lastUpdateUnix)
                : "从 sources.txt 下载并合并规则";
        addProtectionAction(hostsActions, R.drawable.ic_refresh, "立即更新 Hosts 规则",
                updateSub, maintain, true, v -> updateHosts());
        attachActionGroup(hostsCard, hostsActions);

        // DNS
        LinearLayout dnsCard = newProtectionCard(false);
        MaterialSwitch dnsSwitch = makeSwitch(status.config.dnsEnabled, modify,
                (v, checked) -> requestConfig("dns_enabled", checked ? "1" : "0"));
        dnsSwitch.setContentDescription("DNS 过滤开关");
        addRow(dnsCard, Ui.row(this, R.drawable.ic_globe, R.color.blue, "DNS 过滤", dnsSubtitle(),
                dnsSwitch, false, modify, null), true);

        // HTTPS
        LinearLayout httpsCard = newProtectionCard(false);
        MaterialSwitch httpsSwitch = makeSwitch(status.httpsModeEnabled(), modify, (v, checked) -> {
            if (checked) requestConfig("https_mode", "sni");
            else requestConfig("https_mode", "off");
        });
        httpsSwitch.setContentDescription("HTTPS 过滤开关");
        addRow(httpsCard, Ui.row(this, R.drawable.ic_lock, R.color.green, "HTTPS 过滤", httpsSubtitle(),
                httpsSwitch, false, modify, null), true);
        LinearLayout httpsActions = Ui.actionGroup(this);
        addProtectionAction(httpsActions, R.drawable.ic_shield, "HTTPS 模式",
                "当前：" + httpsModeLabel(), modify, true, v -> showHttpsChooser());
        addProtectionAction(httpsActions, R.drawable.ic_rules, "HTTPS 规则与解密绕过",
                "编辑 URL 规则与绕过域名", maintain, true, v -> openRules(RULES_MODE_HTTPS));
        addProtectionAction(httpsActions, R.drawable.ic_download, "导出 CA 证书",
                "保存到 Download/NoAd-CA.crt", maintain, true, v -> exportCA());
        String caSub;
        if (!status.ca.exists) caSub = "证书尚未生成";
        else caSub = "系统：" + (status.ca.trusted ? "已信任" : "否（重启后生效）")
                + " · 用户证书：" + (status.ca.userTrusted ? "已安装" : "未安装")
                + " · 至 " + date(status.ca.notAfter);
        addProtectionAction(httpsActions, R.drawable.ic_lock, "NoAd CA 信任状态",
                caSub, true, false, null);
        attachActionGroup(httpsCard, httpsActions);

        // VPN / accelerator compatibility
        LinearLayout vpnCard = newProtectionCard(false);
        MaterialSwitch vpnSwitch = makeSwitch(status.config.vpnCompat, modify,
                (v, checked) -> requestConfig("vpn_compat", checked ? "1" : "0"));
        vpnSwitch.setContentDescription("VPN 与加速器兼容开关");
        addRow(vpnCard, Ui.row(this, R.drawable.ic_globe, R.color.green, "VPN / 加速器兼容",
                vpnSubtitle(), vpnSwitch, false, modify, null), true);

        // Ad cache cleanup
        LinearLayout cleanupCard = newProtectionCard(false);
        MaterialSwitch cleanupSwitch = makeSwitch(status.config.cleanupEnabled, modify,
                (v, checked) -> requestConfig("cleanup_enabled", checked ? "1" : "0"));
        cleanupSwitch.setContentDescription("广告缓存定时清理开关");
        addRow(cleanupCard, Ui.row(this, R.drawable.ic_clean, R.color.teal, "广告缓存清理", cleanupSubtitle(),
                cleanupSwitch, false, modify, null), true);
        LinearLayout cleanupActions = Ui.actionGroup(this);
        addProtectionAction(cleanupActions, R.drawable.ic_clean, "立即清理广告缓存",
                "扫描应用缓存中的广告 SDK 目录", maintain, true, v -> cleanNow());
        attachActionGroup(cleanupCard, cleanupActions);
    }

    private LinearLayout newProtectionCard(boolean first) {
        LinearLayout card = Ui.card(this);
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        lp.topMargin = Ui.dp(this, first ? 0 : 10);
        card.setLayoutParams(lp);
        content.addView(card);
        return card;
    }

    private void addProtectionAction(LinearLayout group, int iconRes, String title, String subtitle,
                                     boolean enabled, boolean chevron, View.OnClickListener onClick) {
        Ui.addRow(group, Ui.actionRow(this, iconRes, title, subtitle, chevron, enabled, onClick),
                group.getChildCount() == 0);
    }

    private void attachActionGroup(LinearLayout card, LinearLayout group) {
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        lp.leftMargin = Ui.dp(this, 12);
        lp.rightMargin = Ui.dp(this, 12);
        lp.topMargin = Ui.dp(this, 4);
        lp.bottomMargin = Ui.dp(this, 12);
        card.addView(group, lp);
    }

    private void openRules(String mode) {
        if (!canMaintain()) return;
        Intent intent = new Intent(this, RulesActivity.class);
        intent.putExtra("mode", mode);
        startActivityForResult(intent, REQ_RULES);
    }

    private String httpsModeLabel() {
        String mode = status.config.httpsMode;
        if ("mitm".equals(mode)) return "解密过滤（实验性）";
        if ("sni".equals(mode)) return "域名拦截（推荐）";
        return "关闭";
    }

    private void addRow(LinearLayout card, View row, boolean first) {
        Ui.addRow(card, row, first);
    }

    private String dnsSubtitle() {
        if (!status.config.dnsEnabled) return "已关闭";
        if (!status.moduleFound || !status.daemonRunning) return "已配置 · 等待后台服务";
        if (!status.config.enabled) return "已配置 · 全局保护已暂停";
        if (status.runtime.vpnPaused) return "VPN / 加速器运行中 · DNS 过滤暂时暂停";
        if (status.runtime.dnsActive) {
            if (!status.runtime.firewallOk) return "本地 DNS 已启动 · 防火墙重定向异常";
            return "运行中 · 今日拦截 " + number(status.stats.dnsBlocked) + " 次";
        }
        if (!status.runtime.dnsError.isEmpty()) return shorten(status.runtime.dnsError, 56);
        return "已启用 · 等待生效";
    }

    private String httpsSubtitle() {
        String mode = status.config.httpsMode;
        if (mode == null) mode = "off";
        if ("off".equals(mode)) return "已关闭 · 不解密、不检查 HTTPS";
        String modeName = modeName(mode);
        if (!status.moduleFound || !status.daemonRunning) return "已配置：" + modeName + " · 等待后台服务";
        if (!status.config.enabled) return "已配置：" + modeName + " · 全局保护已暂停";
        if (status.runtime.vpnPaused) return "VPN / 加速器运行中 · HTTPS 过滤暂时暂停";
        if ("mitm".equals(mode)) {
            if ("mitm".equals(status.runtime.httpsModeEffective) && status.runtime.httpsActive) {
                if (!status.runtime.firewallOk) return "解密过滤已启动 · 防火墙重定向异常";
                return "解密过滤 · 已检查 " + number(status.stats.httpsInspected) + " 个 TLS 连接";
            }
            if (!status.runtime.httpsError.isEmpty()) return shorten(status.runtime.httpsError, 58);
            return "解密过滤 · 等待生效";
        }
        if ("sni".equals(status.runtime.httpsModeEffective) && status.runtime.httpsActive) {
            if (!status.runtime.firewallOk) return "域名拦截已启动 · 防火墙重定向异常";
            return "域名拦截（不解密）· 今日拦截 " + number(status.stats.httpsBlocked) + " 次";
        }
        if (!status.runtime.httpsError.isEmpty()) return shorten(status.runtime.httpsError, 58);
        return "域名拦截 · 等待生效";
    }

    private String vpnSubtitle() {
        if (!status.config.vpnCompat) return "已关闭 · 不对 VPN 与加速器做特殊避让";
        if (!status.moduleFound || !status.daemonRunning) return "已配置 · 等待后台服务";
        if (!status.config.enabled) return "已配置 · 全局保护已暂停";
        if (status.runtime.vpnPaused) {
            return "检测到 VPN / 加速器 · 已暂停透明过滤";
        }
        if (status.runtime.vpnActive) {
            String who = status.runtime.vpnPackage;
            if (who == null || who.isEmpty()) {
                who = status.runtime.vpnInterfaces;
            }
            if (who != null && !who.isEmpty()) {
                return "已避让 " + shorten(who, 44) + " · 继续过滤其他应用";
            }
            return "已避让 VPN / 加速器 · 继续过滤其他应用";
        }
        return "自动避让 VPN / 加速器，避免连接冲突";
    }

    private String appExcludeSubtitle() {
        if (status.appExcludeCount <= 0) {
            return "选择不经过 DNS / HTTPS 过滤的应用（Hosts 仍生效）";
        }
        String count = status.appExcludeCount + " 个应用";
        if (!status.moduleFound || !status.daemonRunning) return count + " · 等待后台服务";
        if (!status.config.enabled) return count + " · 全局保护已暂停";
        if (status.runtime.appExcludeError != null && !status.runtime.appExcludeError.isEmpty()) {
            return shorten(status.runtime.appExcludeError, 56);
        }
        if (status.runtime.appExcludePaused) {
            return count + " · 系统不支持 UID 匹配，已暂停透明过滤";
        }
        return count + " · Hosts 仍生效";
    }

    private static String modeName(String mode) {
        if ("mitm".equals(mode)) return "解密过滤";
        if ("sni".equals(mode)) return "域名拦截";
        return "已关闭";
    }

    private String cleanupSubtitle() {
        if (!status.config.cleanupEnabled) return "已关闭";
        String base = "每 " + status.config.cleanupIntervalHours + " 小时";
        if (!status.config.enabled) return base + " · 全局保护已暂停";
        if (status.cleanup.lastCleanupUnix <= 0) return base + " · 尚未清理";
        return base + " · 上次 " + relativeTime(status.cleanup.lastCleanupUnix)
                + " · 释放 " + bytes(status.cleanup.lastFreedBytes);
    }

    private void addMaintenanceSection() {
        content.addView(Ui.sectionLabel(this, "维护"));
        LinearLayout card = Ui.card(this);
        boolean maintain = canMaintain();

        addRow(card, Ui.row(this, R.drawable.ic_apps, R.color.pink, "排除应用",
                appExcludeSubtitle(), null, true, maintain,
                v -> {
                    if (!canMaintain()) return;
                    startActivity(new Intent(this, AppExcludeActivity.class));
                }), true);

        addRow(card, Ui.row(this, R.drawable.ic_log, R.color.purple, "运行日志",
                "查看后台、规则更新、挂载、安装与应用日志", null, true, maintain,
                v -> {
                    if (!canMaintain()) return;
                    startActivity(new Intent(MainActivity.this, LogsActivity.class));
                }), false);

        content.addView(card);
    }

    private void addStatsSection() {
        content.addView(Ui.sectionLabel(this, "今日统计"));
        LinearLayout card = Ui.card(this);
        addStat(card, "DNS 拦截", number(status.stats.dnsBlocked), true);
        addStat(card, "HTTPS 拦截", number(status.stats.httpsBlocked), false);
        if (status.stats.httpBlocked > 0) {
            addStat(card, "HTTP 拦截", number(status.stats.httpBlocked), false);
        }
        addStat(card, "解密检查", number(status.stats.httpsInspected), false);
        addStat(card, "累计释放缓存", bytes(status.cleanup.totalFreedBytes), false);
        content.addView(card);
    }

    private void addStat(LinearLayout card, String title, String value, boolean first) {
        if (!first) {
            View line = new View(this);
            line.setBackgroundColor(Ui.color(this, R.color.separator));
            LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.MATCH_PARENT, Math.max(1, Ui.dp(this, 0.5f)));
            lp.leftMargin = Ui.dp(this, 16);
            line.setLayoutParams(lp);
            card.addView(line);
        }
        card.addView(Ui.statRow(this, title, value));
    }

    private void addAbout() {
        content.addView(Ui.sectionLabel(this, "关于"));
        LinearLayout card = Ui.card(this);
        String version = status.moduleVersion == null || status.moduleVersion.isEmpty() ? "" : " " + status.moduleVersion;
        addRow(card, Ui.row(this, R.drawable.ic_info, R.color.blue, "NoAd" + version,
                "Magisk 模块 · Hosts / DNS / TLS 过滤 · 广告缓存清理", null, false, true, null), true);
        addRow(card, Ui.row(this, R.drawable.ic_download, R.color.blue, "检查更新",
                "从 GitHub Releases 下载更新包，随后手动刷入", null, true, canMaintain(),
                v -> checkForUpdates()), false);
        content.addView(card);
    }

    private void addFooter() {
        TextView footer = Ui.text(this,
                "NoAd 不上传任何应用数据。规则更新与规则集订阅只会访问你配置的地址；版本更新只会访问 GitHub Releases。\n"
                        + "启用 HTTPS 解密时会对所有可识别的 HTTPS 连接进行解密检查，原生支持 HTTP/2 与 HTTP/1.1；证书固定或握手失败时自动回退为直连。",
                12f, R.color.tertiary, Ui.regular(this));
        footer.setGravity(Gravity.CENTER);
        footer.setLineSpacing(Ui.dp(this, 2f), 1f);
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        lp.topMargin = Ui.dp(this, 24);
        lp.leftMargin = Ui.dp(this, 8);
        lp.rightMargin = Ui.dp(this, 8);
        footer.setLayoutParams(lp);
        content.addView(footer);
    }

    // ---------------------------------------------------------------------
    // Actions

    private void applyConfigToModel(String key, String value) {
        switch (key) {
            case "enabled": status.config.enabled = "1".equals(value); break;
            case "hosts_enabled": status.config.hostsEnabled = "1".equals(value); break;
            case "dns_enabled": status.config.dnsEnabled = "1".equals(value); break;
            case "https_mode": status.config.httpsMode = value; break;
            case "vpn_compat": status.config.vpnCompat = "1".equals(value); break;
            case "cleanup_enabled": status.config.cleanupEnabled = "1".equals(value); break;
            default: break;
        }
    }

    private void requestConfig(String key, String value) {
        if (!canModify()) return;
        actionBusy = true;
        applyConfigToModel(key, value);
        AppLog.i("config", "请求设置 " + key + "=" + value);
        render();
        NoadModule.setConfig(key, value, (json, error) -> {
            if (isFinishing() || isDestroyed()) return;
            boolean ok = error == null && json != null && json.optBoolean("ok", false);
            if (ok) {
                AppLog.i("config", "设置成功 " + key + "=" + value);
                handler.postDelayed(() -> reloadStatus(true), 850);
                return;
            }
            actionBusy = false;
            String msg = error != null ? error
                    : (json != null ? json.optString("error", "设置失败") : "设置失败");
            AppLog.w("config", "设置失败 " + key + "=" + value + ": " + msg);
            render();
            MaterialDialog.showAlert(this, "设置失败", msg, "好", () -> {
                if (!isFinishing()) reloadStatus(false);
            });
        });
    }

    private void showHttpsChooser() {
        if (!canModify()) return;
        final String[] options = new String[]{"关闭", "域名拦截（推荐）", "解密过滤（实验性）"};
        int selected = "off".equals(status.config.httpsMode) ? 0
                : ("mitm".equals(status.config.httpsMode) ? 2 : 1);
        MaterialDialog.showActionSheet(this, "HTTPS 过滤",
                "域名拦截只读取 TLS SNI，不解密流量。解密过滤会终止 HTTPS 连接并按 Host / URL 规则检查请求，原生支持 HTTP/2 与 HTTP/1.1；证书固定等导致握手失败时自动回退为直连。",
                options, selected, index -> {
                    if (index == -1 || index == selected) return;
                    if (index == 0) {
                        requestConfig("https_mode", "off");
                    } else if (index == 1) {
                        requestConfig("https_mode", "sni");
                    } else {
                        String extra = (status.ca.exists && status.ca.trusted) ? ""
                                : "\n\n当前 CA 尚未被系统信任：启用后需要重启设备，在生效前会自动保持域名拦截。";
                        MaterialDialog.showConfirm(this, "启用解密过滤？",
                                "NoAd 会使用本机 Root CA + 中间 CA，对所有可识别的 HTTPS 连接终止 TLS，并按 Host / URL 规则检查请求；原生支持 HTTP/2 与 HTTP/1.1，TLS 版本与密码套件跟随客户端。"
                                        + "白名单、解密绕过、ECH、非 HTTP ALPN 和握手失败的域名保持直连；若某个域名拒绝证书，会自动回退为直连 24 小时并持久化，避免反复失败影响应用联网。"
                                        + "仍可在“HTTPS 规则与解密绕过”中排除域名，或关闭解密过滤。" + extra,
                                "启用", "取消", false, () -> requestConfig("https_mode", "mitm"));
                    }
                });
    }

    private void beginLongAction(String message) {
        actionBusy = true;
        dismissProgress();
        activeProgress = MaterialDialog.showProgress(this, message);
    }

    private void endLongAction() {
        dismissProgress();
        actionBusy = false;
    }

    private void dismissProgress() {
        if (activeProgress != null) {
            try {
                activeProgress.dismiss();
            } catch (RuntimeException ignored) {
            }
            activeProgress = null;
        }
    }

    private String jsonError(JSONObject json, String fallback) {
        if (json != null) {
            String e = json.optString("error", "");
            if (!e.isEmpty()) return e;
        }
        return fallback;
    }

    private void updateHosts() {
        if (!canMaintain()) return;
        AppLog.i("hosts", "开始更新 Hosts 规则");
        beginLongAction("正在下载并合并规则…");
        NoadModule.updateHosts((json, error) -> {
            if (isFinishing() || isDestroyed()) return;
            endLongAction();
            String title;
            String msg;
            if (error != null || json == null || !json.optBoolean("ok", false)) {
                title = "规则更新失败";
                msg = error != null ? error : jsonError(json, "未知错误");
                AppLog.w("hosts", "更新失败：" + msg);
            } else {
                title = "规则更新完成";
                int domains = json.optInt("domains", 0);
                int failed = json.optInt("sources_failed", 0);
                msg = "共 " + number(domains) + " 个域名。";
                AppLog.i("hosts", "更新完成：" + domains + " 个域名，失败源 " + failed);
                if (failed > 0) {
                    JSONArray failures = json.optJSONArray("failed_sources");
                    msg += "\n有 " + failed + " 个规则源暂时不可用，已保留缓存中的旧规则。";
                    if (failures != null && failures.length() > 0) {
                        msg += "\n" + shorten(failures.optString(0, ""), 120);
                    }
                }
            }
            MaterialDialog.showAlert(this, title, msg, "好", () -> {
                if (!isFinishing()) reloadStatus(false);
            });
        });
    }

    private void cleanNow() {
        if (!canMaintain()) return;
        AppLog.i("clean", "开始清理广告缓存");
        beginLongAction("正在扫描广告 SDK 缓存…");
        NoadModule.cleanNow((json, error) -> {
            if (isFinishing() || isDestroyed()) return;
            endLongAction();
            String title;
            String msg;
            if (error != null || json == null || !json.optBoolean("ok", false)) {
                title = "清理失败";
                msg = error != null ? error : jsonError(json, "未知错误");
                AppLog.w("clean", "清理失败：" + msg);
            } else {
                title = "广告缓存清理完成";
                msg = json.optString("human", "清理完成。");
                int packages = json.optInt("packages_touched", 0);
                AppLog.i("clean", "清理完成：" + msg + "，涉及应用 " + packages);
                if (packages > 0) msg += "\n涉及 " + packages + " 个应用。";
            }
            MaterialDialog.showAlert(this, title, msg, "好", () -> {
                if (!isFinishing()) reloadStatus(false);
            });
        });
    }

    private void exportCA() {
        if (!canMaintain()) return;
        AppLog.i("ca", "开始导出 CA 证书");
        beginLongAction("正在导出 CA 证书…");
        NoadModule.exportCA((json, error) -> {
            if (isFinishing() || isDestroyed()) return;
            endLongAction();
            String title;
            String msg;
            if (error != null || json == null || !json.optBoolean("ok", false)) {
                title = "导出失败";
                msg = error != null ? error : jsonError(json, "未知错误");
                AppLog.w("ca", "导出失败：" + msg);
            } else {
                title = "CA 证书已导出";
                AppLog.i("ca", "CA 证书已导出");
                msg = "已保存到：\n" + json.optString("path", "/sdcard/Download/NoAd-CA.crt")
                        + "\n\n请妥善保管此文件。任何安装并信任它的设备都应视为可被解密 HTTPS。";
            }
            MaterialDialog.showAlert(this, title, msg, "好", null);
        });
    }

    private void checkForUpdates() {
        if (!canMaintain()) return;
        AppLog.i("update", "用户请求检查更新");
        beginLongAction("正在检查更新…");
        AppUpdater.checkLatest((release, error) -> {
            if (isFinishing() || isDestroyed()) return;
            endLongAction();
            if (error != null || release == null) {
                AppLog.w("update", "检查更新失败：" + (error == null ? "未知错误" : error));
                MaterialDialog.showAlert(this, "检查更新失败",
                        error == null ? "未知错误" : error, "好", null);
                return;
            }
            String current = status.moduleVersion == null ? "" : status.moduleVersion;
            if (!AppUpdater.isNewer(release.tagName, current)) {
                AppLog.i("update", "已是最新版本：" + current + " / " + release.tagName);
                MaterialDialog.showAlert(this, "已是最新版本",
                        "当前版本：" + (current.isEmpty() ? "未知" : current)
                                + (release.tagName.isEmpty() ? "" : "\n最新版本：" + release.tagName),
                        "好", null);
                return;
            }
            String notes = release.body == null ? "" : release.body.trim();
            String latest = release.tagName == null ? "" : release.tagName.trim();
            String installer = release.assetName == null ? "" : release.assetName.trim();
            if (release.size > 0) {
                installer = (installer.isEmpty() ? "" : installer + " ")
                        + "（" + bytes(release.size) + "）";
            }
            MaterialDialog.showUpdate(this,
                    current.trim().isEmpty() ? "未知" : current.trim(),
                    latest.isEmpty() ? "未知" : latest,
                    installer.isEmpty() ? "未知" : installer,
                    notes,
                    () -> downloadUpdate(release));
        });
    }

    private void downloadUpdate(final AppUpdater.Release release) {
        if (!canMaintain()) return;
        AppLog.i("update", "开始下载更新包 " + release.tagName);
        beginLongAction("正在下载更新包…");
        AppUpdater.download(this, release, (file, error) -> {
            if (isFinishing() || isDestroyed()) return;
            endLongAction();
            if (error != null || file == null) {
                String message = error == null ? "未知错误" : error;
                AppLog.w("update", "下载更新包失败：" + message);
                MaterialDialog.showAlert(this, "下载更新包失败", message, "好", null);
                return;
            }
            beginLongAction("正在保存到 Download/NoAd…");
            AppUpdater.saveToDownload(release, file, (savedPath, saveError) -> {
                if (isFinishing() || isDestroyed()) return;
                endLongAction();
                file.delete();
                if (saveError != null) {
                    AppLog.w("update", "保存更新包失败：" + saveError);
                    String detail = saveError;
                    if (release.htmlUrl != null && !release.htmlUrl.isEmpty()) {
                        detail += "\n\n也可以从发布页手动下载：\n" + release.htmlUrl;
                    }
                    MaterialDialog.showAlert(this, "保存更新包失败", detail, "好", null);
                    return;
                }
                AppLog.i("update", "更新包已下载到 " + savedPath);
                MaterialDialog.showAlert(this, "更新包已下载",
                        "已保存到：\n" + savedPath
                                + "\n\n请在 Magisk / KernelSU 中手动刷入该 ZIP，然后重启设备。",
                        "好", null);
            });
        });
    }

    @Override
    protected void onActivityResult(int requestCode, int resultCode, Intent data) {
        super.onActivityResult(requestCode, resultCode, data);
        if (requestCode == REQ_RULES && !actionBusy) {
            reloadStatus(false);
        }
    }

    // ---------------------------------------------------------------------
    // Formatting helpers

    private static String number(long value) {
        return NumberFormat.getIntegerInstance(Locale.CHINA).format(value);
    }

    private static String relativeTime(long unixSeconds) {
        if (unixSeconds <= 0) return "从未更新";
        long now = System.currentTimeMillis() / 1000L;
        long diff = Math.max(0, now - unixSeconds);
        if (diff < 60) return "刚刚";
        if (diff < 3600) return TimeUnit.SECONDS.toMinutes(diff) + " 分钟前";
        if (diff < 86400) return TimeUnit.SECONDS.toHours(diff) + " 小时前";
        if (diff < 7 * 86400) return TimeUnit.SECONDS.toDays(diff) + " 天前";
        return date(unixSeconds);
    }

    private static String date(long unixSeconds) {
        if (unixSeconds <= 0) return "未知";
        try {
            return new SimpleDateFormat("yyyy-MM-dd", Locale.getDefault()).format(new Date(unixSeconds * 1000L));
        } catch (RuntimeException e) {
            return "未知";
        }
    }

    private static String shorten(String s, int max) {
        if (s == null) return "";
        s = s.replace('\n', ' ');
        if (s.length() <= max) return s;
        return s.substring(0, Math.max(0, max - 1)) + "…";
    }

    private String bytes(long n) {
        if (n <= 0) return "0 B";
        return Formatter.formatShortFileSize(this, n);
    }
}
