package com.noad.app;

import android.Manifest;
import android.app.Activity;
import android.app.Dialog;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.content.res.ColorStateList;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.provider.Settings;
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
    private static final int REQ_STATS_NOTIFICATION = 42;
    static final int TAB_PROTECTION = 0;
    static final int TAB_RULES = 1;
    static final int TAB_LOGS = 2;
    static final int TAB_MORE = 3;
    static final int TAB_COUNT = 4;
    static final String EXTRA_SELECTED_TAB = "selected_tab";
    private static final String STATE_SELECTED_TAB = "selected_tab";

    private LinearLayout root;
    private ScrollView scrollView;
    private LinearLayout content;
    private ImageView refreshButton;
    private MaterialNavigationBar navigationBar;

    private StatusModel status;
    private String loadError;
    private boolean loadingStatus;
    private boolean refreshPending, pendingUnlock;
    private boolean actionBusy;
    private boolean hasResumed;
    private Dialog activeProgress;
    private boolean pendingStatsNotificationEnable;
    private boolean pendingStatsNotificationSettings;
    private int currentTab = TAB_PROTECTION;
    private final int[] tabScrollY = new int[TAB_COUNT];
    private Integer pendingScrollY;

    private final Handler handler = new Handler(Looper.getMainLooper());

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        if (savedInstanceState != null) {
            int saved = savedInstanceState.getInt(STATE_SELECTED_TAB, TAB_PROTECTION);
            // Older builds used index 2 for "More"; the new logs entry is an
            // Activity, so a stored index 2 is a stale More tab.
            currentTab = saved == TAB_LOGS ? TAB_MORE : clampTab(saved);
        }
        int requestedTab = getIntent().getIntExtra(EXTRA_SELECTED_TAB, -1);
        if (savedInstanceState == null && requestedTab >= 0 && requestedTab != TAB_LOGS && requestedTab < TAB_COUNT) {
            currentTab = requestedTab;
        }
        if (savedInstanceState != null) {
            int[] savedY = savedInstanceState.getIntArray("tab_scroll");
            if (savedY != null && savedY.length == TAB_COUNT) {
                System.arraycopy(savedY, 0, tabScrollY, 0, TAB_COUNT);
                pendingScrollY = tabScrollY[currentTab];
            }
        }
        Ui.applySystemBars(this);
        AppLog.i("ui", "MainActivity 已创建");
        buildRoot();
        reloadStatus(false);
    }

    @Override
    protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        setIntent(intent);
        int requested = intent.getIntExtra(EXTRA_SELECTED_TAB, -1);
        if (requested < 0 || requested >= TAB_COUNT || requested == TAB_LOGS) return;
        currentTab = clampTab(requested);
        pendingScrollY = tabScrollY[currentTab];
        if (status != null) render();
    }

    @Override
    protected void onResume() {
        super.onResume();
        Ui.applySystemBars(this);
        handleStatsNotificationResume();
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

    @Override
    protected void onSaveInstanceState(Bundle outState) {
        tabScrollY[currentTab] = scrollView.getScrollY();
        outState.putIntArray("tab_scroll", tabScrollY);
        outState.putInt(STATE_SELECTED_TAB, currentTab);
        super.onSaveInstanceState(outState);
    }

    @Override
    public void onBackPressed() {
        if (currentTab != TAB_PROTECTION) {
            selectTab(TAB_PROTECTION);
            return;
        }
        super.onBackPressed();
    }

    private void buildRoot() {
        root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        root.setBackgroundColor(Ui.color(this, R.color.bg));

        // HyperOS-style large title with the refresh action overlaid at the end of the title row.
        // (Ui.largeTitleBar is a vertical block; the FrameLayout keeps the button beside the title.)
        refreshButton = Ui.iconButton(this, R.drawable.ic_refresh, R.color.blue, "刷新状态", v -> {
            if (!loadingStatus && !actionBusy) reloadStatus(false);
        });
        refreshButton.setAlpha(0.3f);
        FrameLayout header = new FrameLayout(this);
        header.addView(Ui.largeTitleBar(this, "NoAd", "清爽、安静的广告过滤"),
                new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT,
                        ViewGroup.LayoutParams.WRAP_CONTENT));
        FrameLayout.LayoutParams rlp = new FrameLayout.LayoutParams(Ui.dp(this, 44), Ui.dp(this, 44),
                Gravity.END | Gravity.TOP);
        rlp.topMargin = Ui.dp(this, 12);
        rlp.rightMargin = Ui.dp(this, 8);
        header.addView(refreshButton, rlp);
        root.addView(header);

        scrollView = new ScrollView(this);
        scrollView.setFillViewport(true);
        scrollView.setClipToPadding(false);
        scrollView.setOverScrollMode(View.OVER_SCROLL_NEVER);
        scrollView.setBackgroundColor(Ui.color(this, R.color.bg));
        content = new LinearLayout(this);
        content.setOrientation(LinearLayout.VERTICAL);
        content.setPadding(Ui.dp(this, 16), Ui.dp(this, 2), Ui.dp(this, 16), Ui.dp(this, 30));
        scrollView.addOnLayoutChangeListener((view, left, top, right, bottom, ol, ot, or, ob) -> {
            int side = Math.max(Ui.dp(this, 16), (right - left - Ui.dp(this, 640)) / 2);
            if (content.getPaddingLeft() != side) content.setPadding(side, content.getPaddingTop(), side, content.getPaddingBottom());
        });
        scrollView.addView(content, new ScrollView.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));
        root.addView(scrollView, new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f));

        navigationBar = new MaterialNavigationBar(this,
                new String[]{"防护", "规则", "日志", "更多"},
                new int[]{R.drawable.ic_shield, R.drawable.ic_rules,
                        R.drawable.ic_log, R.drawable.ic_more},
                currentTab,
                this::selectTab);
        root.addView(navigationBar, new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));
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
            refreshPending = true;
            pendingUnlock |= unlockAfter;
            return;
        }
        loadingStatus = true;
        render();
        NoadModule.fetchStatus((json, error) -> {
            if (isFinishing() || isDestroyed()) return;
            loadingStatus = false;
            if (refreshPending) {
                boolean unlock = unlockAfter || pendingUnlock;
                refreshPending = pendingUnlock = false;
                reloadStatus(unlock);
                return;
            }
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
        if (navigationBar != null) {
            navigationBar.setSelectedIndex(currentTab);
        }
        int scrollY = pendingScrollY != null ? pendingScrollY : scrollView.getScrollY();
        if (status != null) pendingScrollY = null;
        content.removeAllViews();
        boolean available = !loadingStatus && !actionBusy;
        refreshButton.setAlpha(available ? 1f : 0.3f);
        if (status == null) {
            if (loadingStatus) addLoadingCard();
            else addErrorCard();
        } else {
            switch (currentTab) {
                case TAB_RULES:
                    addWarnings();
                    addRulesTab();
                    break;
                case TAB_MORE:
                    addWarnings();
                    addDiagnosticsSection();
                    addStatsSection();
                    addStatsNotificationSection();
                    addAppearance();
                    addDataSection();
                    addAbout();
                    addFooter();
                    break;
                case TAB_PROTECTION:
                default:
                    addHero();
                    addWarnings();
                    addProtectionSection();
                    break;
            }
        }
        tabScrollY[currentTab] = scrollY;
        scrollView.post(() -> {
            if (scrollView != null) scrollView.scrollTo(0, scrollY);
        });
    }

    private void selectTab(int index) {
        if (index == TAB_LOGS) {
            if (!canMaintain()) return;
            startActivity(new Intent(this, LogsActivity.class));
            return;
        }
        int next = clampTab(index);
        if (next == currentTab) {
            if (scrollView != null) scrollView.smoothScrollTo(0, 0);
            return;
        }
        if (scrollView != null) {
            tabScrollY[currentTab] = scrollView.getScrollY();
        }
        currentTab = next;
        pendingScrollY = tabScrollY[next];
        render();
    }

    private static int clampTab(int index) {
        return index >= 0 && index < TAB_COUNT ? index : TAB_PROTECTION;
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
        ProtectionSummary state = ProtectionSummary.from(status);
        boolean active = state.filtering && !state.attention;
        LinearLayout hero = new LinearLayout(this);
        hero.setOrientation(LinearLayout.VERTICAL);
        hero.setBackground(Ui.gradient(this,
                Ui.color(this, active ? R.color.hero_start : R.color.hero_off_start),
                Ui.color(this, active ? R.color.hero_end : R.color.hero_off_end), 30));
        hero.setClipToOutline(true);
        hero.setPadding(Ui.dp(this, 22), Ui.dp(this, 20), Ui.dp(this, 20), Ui.dp(this, 20));
        LinearLayout.LayoutParams hlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        hlp.topMargin = Ui.dp(this, 6);
        hero.setLayoutParams(hlp);

        LinearLayout top = new LinearLayout(this);
        top.setOrientation(LinearLayout.HORIZONTAL);
        top.setGravity(Gravity.CENTER_VERTICAL);

        FrameLayout badge = new FrameLayout(this);
        badge.setBackground(Ui.rounded(this,
                Ui.color(this, active ? R.color.hero_badge : R.color.hero_off_badge), 23));
        badge.setLayoutParams(new LinearLayout.LayoutParams(Ui.dp(this, 46), Ui.dp(this, 46)));
        ImageView shield = Ui.iconView(this, state.attention ? R.drawable.ic_warning : R.drawable.ic_shield,
                Ui.color(this, active ? R.color.hero_icon : R.color.hero_off_icon), 24);
        badge.addView(shield, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        top.addView(badge);

        LinearLayout titles = new LinearLayout(this);
        titles.setOrientation(LinearLayout.VERTICAL);
        LinearLayout.LayoutParams tlp = new LinearLayout.LayoutParams(
                0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f);
        tlp.leftMargin = Ui.dp(this, 14);
        titles.setLayoutParams(tlp);

        TextView title = Ui.text(this, state.title, 21f,
                active ? R.color.hero_on : R.color.hero_off_on, Ui.semibold(this));
        titles.addView(title);
        TextView sub = Ui.text(this, state.detail, 13f,
                active ? R.color.hero_sub : R.color.hero_off_sub, Ui.regular(this));
        LinearLayout.LayoutParams slp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        slp.topMargin = Ui.dp(this, 3);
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

        LinearLayout metrics = new LinearLayout(this);
        metrics.setGravity(Gravity.CENTER_VERTICAL);
        metrics.setPadding(0, Ui.dp(this, 18), 0, 0);
        long queries = status.stats.dnsQueries, blocked = status.stats.dnsBlocked;
        String rate = queries > 0 && blocked <= queries
                ? String.format(Locale.getDefault(), "%.1f%%", blocked * 100.0 / queries) : "—";
        addMetric(metrics, "今日查询", number(queries), active);
        addMetric(metrics, "今日拦截", number(blocked), active);
        addMetric(metrics, "拦截率", rate, active);
        hero.addView(metrics);
        content.addView(hero);
    }

    private void addMetric(LinearLayout row, String label, String value, boolean active) {
        LinearLayout cell = new LinearLayout(this);
        cell.setOrientation(LinearLayout.VERTICAL);
        cell.setGravity(Gravity.CENTER_HORIZONTAL);
        TextView count = Ui.text(this, value, 18f, active ? R.color.hero_on : R.color.hero_off_on, Ui.semibold(this));
        count.setMaxLines(1);
        count.setAutoSizeTextTypeUniformWithConfiguration(10, 18, 1, android.util.TypedValue.COMPLEX_UNIT_SP);
        cell.addView(count, new LinearLayout.LayoutParams(-1, Ui.dp(this, 32)));
        count.setGravity(Gravity.CENTER);
        cell.addView(Ui.text(this, label, 12f, active ? R.color.hero_sub : R.color.hero_off_sub, Ui.regular(this)));
        cell.setContentDescription(label + " " + value);
        row.addView(cell, new LinearLayout.LayoutParams(0, -2, 1f));
    }

    private void addWarnings() {
        if (!status.moduleFound) {
            addWarningCard("未检测到 NoAd 模块",
                    "请确认已在模块管理器中安装 NoAd 模块并重启。若刚安装，请先重启设备后再打开本应用。");
            return;
        }
        if (!status.daemonRunning) {
            addWarningCard("后台服务未运行",
                    "NoAd 需要开机服务来应用 hosts/DNS 过滤与定时清理。请重启设备；如果问题持续，请在模块管理器中确认模块已启用。");
        }
        String errors = status.runtimeErrors();
        if (!errors.isEmpty()) {
            String title = !status.runtime.hostsError.isEmpty() ? "Hosts 挂载异常"
                    : !status.runtime.appExcludeError.isEmpty() ? "应用排除异常"
                    : !status.runtime.firewallError.isEmpty() ? "DNS 重定向异常"
                    : !status.runtime.dnsError.isEmpty() ? "DNS 解析异常" : "清理异常";
            addWarningCard(title, ProtectionSummary.advice(status));
        }
    }

    private void addWarningCard(String titleText, String bodyText) {
        LinearLayout card = new LinearLayout(this);
        card.setOrientation(LinearLayout.VERTICAL);
        card.setBackground(Ui.rounded(this, Ui.color(this, R.color.error_card), 22));
        card.setClipToOutline(true);
        card.setPadding(Ui.dp(this, 18), Ui.dp(this, 16), Ui.dp(this, 18), Ui.dp(this, 16));
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        lp.topMargin = Ui.dp(this, 14);
        card.setLayoutParams(lp);

        LinearLayout top = new LinearLayout(this);
        top.setOrientation(LinearLayout.HORIZONTAL);
        top.setGravity(Gravity.CENTER_VERTICAL);
        View tile = Ui.iconTile(this, R.drawable.ic_warning, R.color.orange);
        top.addView(tile);
        // error_card is derived from the dynamic error role, so the matching
        // on_error_container text tokens (not raw colours) keep warnings readable in every palette.
        TextView title = Ui.text(this, titleText, 15.5f, R.color.on_error_container, Ui.semibold(this));
        LinearLayout.LayoutParams tlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        tlp.leftMargin = Ui.dp(this, 10);
        title.setLayoutParams(tlp);
        top.addView(title);
        card.addView(top);

        TextView body = Ui.text(this, bodyText, 13f, R.color.on_error_container, Ui.regular(this));
        body.setAlpha(0.82f);
        body.setLineSpacing(Ui.dp(this, 2f), 1f);
        LinearLayout.LayoutParams blp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        blp.topMargin = Ui.dp(this, 8);
        body.setLayoutParams(blp);
        card.addView(body);
        LinearLayout actions = new LinearLayout(this);
        TextView retry = Ui.textButton(this, "重新检查", v -> reloadStatus(false));
        retry.setEnabled(!actionBusy && !loadingStatus);
        retry.setTextColor(Ui.color(this, R.color.on_error_container));
        actions.addView(retry);
        String details = status.runtimeErrors();
        if (!details.isEmpty()) {
            TextView more = Ui.textButton(this, "错误详情", v ->
                    MaterialDialog.showAlert(this, "后台原始信息", details, "关闭", null));
            more.setTextColor(Ui.color(this, R.color.on_error_container));
            actions.addView(more);
        }
        if (status.moduleFound) {
            TextView logs = Ui.textButton(this, "日志", v -> startActivity(new Intent(this, LogsActivity.class)
                    .putExtra(LogsActivity.OPEN_APP_LOG, true)));
            logs.setTextColor(Ui.color(this, R.color.on_error_container));
            actions.addView(logs);
        }
        card.addView(actions);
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
        content.addView(Ui.sectionLabel(this, "防护项目"));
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
        else if (!status.moduleFound || !status.daemonRunning) hostsSub = "等待后台服务";
        else if (!status.runtime.hostsError.isEmpty()) hostsSub = "挂载异常 · 规则可能未生效";
        else if (status.runtime.vpnPaused) hostsSub = "VPN 运行中 · 已暂停";
        else if (status.appExcludeCount > 0 || status.runtime.appExcludePaused) hostsSub = "已排除应用 · 全局 Hosts 暂停";
        else if (status.hosts.count == 0) hostsSub = "规则尚未加载";
        else hostsSub = "已加载 " + number(status.hosts.count) + " 条 · 更新于 " + relativeTime(status.hosts.lastUpdateUnix);
        addRow(hostsCard, Ui.row(this, R.drawable.ic_shield, R.color.orange, "Hosts 规则", hostsSub,
                hostsSwitch, false, modify, null), true);

        // DNS
        LinearLayout dnsCard = newProtectionCard(false);
        MaterialSwitch dnsSwitch = makeSwitch(status.config.dnsEnabled, modify,
                (v, checked) -> requestConfig("dns_enabled", checked ? "1" : "0"));
        dnsSwitch.setContentDescription("DNS 过滤开关");
        addRow(dnsCard, Ui.row(this, R.drawable.ic_globe, R.color.blue, "DNS 过滤", dnsSubtitle(),
                dnsSwitch, false, modify, null), true);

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

    private void addRulesTab() {
        boolean maintain = canMaintain();

        content.addView(Ui.sectionLabel(this, "Hosts 规则"));
        LinearLayout hostsCard = Ui.card(this);
        addRow(hostsCard, Ui.row(this, R.drawable.ic_rules, R.color.blue, "Hosts 规则管理",
                hostsRulesSubtitle(), null, true, maintain, v -> openRules()), true);
        addRow(hostsCard, Ui.row(this, R.drawable.ic_globe, R.color.blue, "规则集订阅",
                subscriptionsSubtitle(), null, true, maintain,
                v -> startForMaintain(SubscriptionsActivity.class)), false);
        addRow(hostsCard, Ui.row(this, R.drawable.ic_refresh, R.color.blue, "立即更新 Hosts 规则",
                hostsUpdateSubtitle(), null, true, maintain, v -> updateHosts()), false);
        content.addView(hostsCard);

        content.addView(Ui.sectionLabel(this, "DNS 过滤"));
        LinearLayout dnsCard = Ui.card(this);
        addRow(dnsCard, Ui.row(this, R.drawable.ic_apps, R.color.pink, "排除应用",
                appExcludeSubtitle(), null, true, maintain,
                v -> startForMaintain(AppExcludeActivity.class)), true);
        addRow(dnsCard, Ui.row(this, R.drawable.ic_globe, R.color.blue, "DNS 上游",
                dnsUpstreamSubtitle(), null, true, maintain,
                v -> startForMaintain(UpstreamActivity.class)), false);
        content.addView(dnsCard);

        content.addView(Ui.sectionLabel(this, "域名工具"));
        LinearLayout toolsCard = Ui.card(this);
        addRow(toolsCard, Ui.row(this, R.drawable.ic_search, R.color.purple, "域名 AI 解析",
                "配置 AI 模型 API，输入域名获取拦截 / 放行建议", null, true, maintain,
                v -> startForMaintain(AiAnalyzeActivity.class)), true);
        content.addView(toolsCard);

        addInfoNote("排除应用启用时，全局 Hosts 规则会暂停，DNS 透明过滤对其余应用生效并跳过已排除应用；"
                + "若系统不支持 UID 绕过或应用 UID 暂不可用，透明过滤会整体暂停，避免排除应用断网。");
    }

    private void addInfoNote(String text) {
        TextView note = Ui.text(this, text, 12.5f, R.color.secondary, Ui.regular(this));
        note.setLineSpacing(Ui.dp(this, 2f), 1f);
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        lp.topMargin = Ui.dp(this, 16);
        lp.leftMargin = Ui.dp(this, 4);
        lp.rightMargin = Ui.dp(this, 4);
        content.addView(note, lp);
    }

    private void startForMaintain(Class<?> cls) {
        if (!canMaintain()) return;
        startActivity(new Intent(this, cls));
    }

    private String hostsRulesSubtitle() {
        int custom = status.hosts.customCount;
        int allow = status.hosts.allowCount;
        if (custom > 0 || allow > 0) {
            return "自定义 " + number(custom) + " 条 · 放行 " + number(allow) + " 个";
        }
        return "编辑自定义 Hosts 与域名白名单";
    }

    private String subscriptionsSubtitle() {
        if (status.hosts.sourcesTotal > 0) {
            String text = "共 " + number(status.hosts.sourcesTotal) + " 个规则源";
            if (status.hosts.sourcesFailed > 0) {
                text += " · " + number(status.hosts.sourcesFailed) + " 个失败";
            }
            return text;
        }
        return "管理外部规则集与镜像地址";
    }

    private String hostsUpdateSubtitle() {
        if (status.hosts.lastUpdateUnix > 0) {
            return "上次更新 " + relativeTime(status.hosts.lastUpdateUnix);
        }
        return "从 sources.txt 下载并合并规则";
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

    private void openRules() {
        if (!canMaintain()) return;
        startActivityForResult(new Intent(this, RulesActivity.class), REQ_RULES);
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
            return "AdGuard 核心 · 今日拦截 " + number(status.stats.dnsBlocked) + " 次";
        }
        if (!status.runtime.dnsError.isEmpty()) return shorten(status.runtime.dnsError, 56);
        return "已启用 · 等待生效";
    }

    private String vpnSubtitle() {
        if (!status.config.vpnCompat) return "已关闭 · 不对 VPN 与加速器做特殊避让";
        if (!status.moduleFound || !status.daemonRunning) return "已配置 · 等待后台服务";
        if (!status.config.enabled) return "已配置 · 全局保护已暂停";
        if (status.runtime.vpnPaused) {
            return "检测到 VPN / 加速器 · 已暂停透明过滤";
        }
        if (status.runtime.vpnActive) {
            return "检测到 VPN / 加速器 · 等待暂停生效";
        }
        return "未检测到 VPN / 加速器";
    }

    private String appExcludeSubtitle() {
        if (status.appExcludeCount <= 0) {
            return "选择不经过过滤的应用（启用后全局 Hosts 暂停）";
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
        return count + " · 全局 Hosts 暂停 · DNS 已跳过";
    }

    private String dnsUpstreamSubtitle() {
        String upstreams = status.config.dnsUpstreams;
        if (upstreams == null || upstreams.trim().isEmpty()) {
            return "设置本地 DNS 查询使用的上游服务器";
        }
        return shorten(upstreams.trim(), 48);
    }

    private String cleanupSubtitle() {
        if (!status.config.cleanupEnabled) return "已关闭";
        String base = "每 " + status.config.cleanupIntervalHours + " 小时";
        if (!status.config.enabled) return base + " · 全局保护已暂停";
        if (status.cleanup.lastCleanupUnix <= 0) return base + " · 尚未清理";
        return base + " · 上次 " + relativeTime(status.cleanup.lastCleanupUnix)
                + " · 释放 " + bytes(status.cleanup.lastFreedBytes);
    }

    private void addDiagnosticsSection() {
        content.addView(Ui.sectionLabel(this, "运行状态"));
        LinearLayout card = Ui.card(this);
        addRow(card, Ui.row(this, R.drawable.ic_info, R.color.blue, "运行状态与诊断",
                "查看模块、Hosts、DNS 和防火墙状态，导出脱敏报告", null, true, canMaintain(),
                v -> startActivity(new Intent(this, DiagnosticsActivity.class))), true);
        content.addView(card);
    }

    private void addStatsSection() {
        content.addView(Ui.sectionLabel(this, "今日统计"));
        LinearLayout card = Ui.card(this);
        addStat(card, "DNS 查询", number(status.stats.dnsQueries), true);
        addStat(card, "DNS 拦截", number(status.stats.dnsBlocked), false);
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

    private void addStatsNotificationSection() {
        content.addView(Ui.sectionLabel(this, "通知栏统计"));
        LinearLayout card = Ui.card(this);
        boolean enabled = StatsNotificationService.isEnabled(this);
        boolean permitted = StatsNotificationService.hasNotificationPermission(this);
        MaterialSwitch sw = makeSwitch(enabled && permitted, true,
                (v, checked) -> onStatsNotificationToggled(v, checked));
        sw.setContentDescription("通知栏常驻统计开关");
        addRow(card, Ui.row(this, R.drawable.ic_log, R.color.blue, "通知栏常驻统计",
                statsNotificationSubtitle(), sw, false, true, null), true);
        content.addView(card);
        addInfoNote("开启后会在通知栏常驻显示今日及累计拦截数据；仅在你授予通知权限后生效，关闭后立即移除通知。");
    }

    private String statsNotificationSubtitle() {
        boolean armed = StatsNotificationService.isEnabled(this);
        boolean permitted = StatsNotificationService.hasNotificationPermission(this);
        if (!armed) return "在通知栏常驻显示今日与累计拦截数据";
        if (!permitted) return "需要通知权限 · 点击开关重新授权";
        return "今日拦截 " + number(status.stats.dnsBlocked)
                + " 次 · 累计 " + number(status.stats.totalDnsBlocked) + " 次";
    }

    private void onStatsNotificationToggled(MaterialSwitch view, boolean checked) {
        if (!checked) {
            StatsNotificationService.setEnabled(this, false);
            StatsNotificationService.stop(this);
            AppLog.i("stats-notify", "通知栏常驻统计已关闭");
            if (status != null) render();
            return;
        }
        if (StatsNotificationService.hasNotificationPermission(this)) {
            StatsNotificationService.setEnabled(this, true);
            StatsNotificationService.start(this);
            AppLog.i("stats-notify", "通知栏常驻统计已开启");
            if (status != null) render();
            return;
        }
        StatsNotificationService.setEnabled(this, false);
        boolean runtimeNeeded = Build.VERSION.SDK_INT >= 33
                && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS)
                != PackageManager.PERMISSION_GRANTED;
        if (runtimeNeeded) {
            view.setChecked(false, false);
            pendingStatsNotificationEnable = true;
            requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS},
                    REQ_STATS_NOTIFICATION);
            return;
        }
        view.setChecked(false, false);
        MaterialDialog.showConfirm(this, "通知权限未开启",
                "需要允许 NoAd 发送通知，才能开启通知栏常驻统计。请在系统通知设置中开启后返回。",
                "去设置", "取消", false, () -> {
                    pendingStatsNotificationSettings = true;
                    openNotificationSettings();
                });
    }

    private void handleStatsNotificationResume() {
        if (pendingStatsNotificationSettings) {
            pendingStatsNotificationSettings = false;
            if (StatsNotificationService.hasNotificationPermission(this)) {
                StatsNotificationService.setEnabled(this, true);
                AppLog.i("stats-notify", "通知权限已授予，通知栏常驻统计开启");
            }
        }
        if (StatsNotificationService.isEnabled(this)
                && StatsNotificationService.hasNotificationPermission(this)) {
            StatsNotificationService.start(this);
        } else {
            StatsNotificationService.stop(this);
        }
    }

    private void openNotificationSettings() {
        try {
            Intent intent = new Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS);
            intent.putExtra(Settings.EXTRA_APP_PACKAGE, getPackageName());
            startActivity(intent);
        } catch (Exception e) {
            AppLog.w("stats-notify", "无法打开通知设置: " + e.getMessage());
            MaterialDialog.showAlert(this, "无法打开系统设置",
                    "请手动在系统设置 → 应用 → NoAd → 通知中允许通知。", "好", null);
        }
    }

    private void addAbout() {
        content.addView(Ui.sectionLabel(this, "关于"));
        LinearLayout card = Ui.card(this);
        String version = status.moduleVersion == null || status.moduleVersion.isEmpty() ? "" : " " + status.moduleVersion;
        addRow(card, Ui.row(this, R.drawable.ic_info, R.color.blue, "NoAd" + version,
                "Magisk 模块 · Hosts / DNS 过滤（AdGuard 核心）· 域名 AI 解析 · 广告缓存清理", null, false, true, null), true);
        addRow(card, Ui.row(this, R.drawable.ic_download, R.color.blue, "检查更新",
                "从 GitHub Releases 下载更新包，随后手动刷入", null, true, canMaintain(),
                v -> checkForUpdates()), false);
        content.addView(card);
    }

    // ---------------------------------------------------------------------
    // Appearance (theme colour source chooser)

    private void addAppearance() {
        content.addView(Ui.sectionLabel(this, "外观"));
        LinearLayout card = Ui.card(this);
        // The coloured dot is a small visual preview of the active accent; Ui.row's icon tile
        // is tinted with the same primary role.
        TextView dot = Ui.text(this, "●", 17f, R.color.blue, Ui.regular(this));
        addRow(card, Ui.row(this, R.drawable.ic_palette, R.color.blue, "主题颜色",
                "当前：" + ThemeManager.modeLabel(this)
                        + (Ui.isNight(this) ? " · 深色模式" : " · 浅色模式"),
                dot, true, true, v -> showAppearanceSheet()), true);
        content.addView(card);
        addInfoNote("Android 12 及以上跟随系统动态取色；旧版本会从壁纸自动提取主色。"
                + "选择下方固定配色可覆盖自动取色，深浅色始终跟随系统。");
    }

    private void showAppearanceSheet() {
        MaterialDialog.showActionSheet(this, "主题颜色", "选择取色方式，切换后会立即应用到全部界面。",
                ThemeManager.OPTIONS, ThemeManager.selectedOption(this), this::applyAppearanceMode);
    }

    private void applyAppearanceMode(int index) {
        if (index < 0 || index == ThemeManager.getMode(this)) return;
        ThemeManager.setMode(this, index);
        // The palette is rebuilt from the new mode; recreation rebuilds every view with its colours.
        recreate();
    }

    private void addDataSection() {
        content.addView(Ui.sectionLabel(this, "数据"));
        LinearLayout card = Ui.card(this);
        addRow(card, Ui.row(this, R.drawable.ic_download, R.color.blue, "备份与恢复",
                "导出 / 导入配置、自定义规则、订阅和排除应用", null, true, canMaintain(),
                v -> startForMaintain(BackupActivity.class)), true);
        content.addView(card);
        addInfoNote("备份不包含 AI 解析设置、API Key、日志、缓存和模块二进制文件。");
    }

    private void addFooter() {
        TextView footer = Ui.text(this,
                "NoAd 默认不上传应用数据；域名 AI 解析只在你主动点击后，把域名与提示内容发送到你配置的 AI API。\n"
                        + "API Key 仅保存在本机应用私有存储。DNS 过滤由 AdGuard（dnsproxy + URL Filter）核心提供；Hosts 过滤与广告缓存清理保持独立开关。",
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
    public void onRequestPermissionsResult(int requestCode, String[] permissions, int[] grantResults) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults);
        if (requestCode != REQ_STATS_NOTIFICATION) return;
        pendingStatsNotificationEnable = false;
        boolean granted = grantResults.length > 0
                && grantResults[0] == PackageManager.PERMISSION_GRANTED
                && StatsNotificationService.hasNotificationPermission(this);
        if (granted) {
            StatsNotificationService.setEnabled(this, true);
            StatsNotificationService.start(this);
            AppLog.i("stats-notify", "通知栏常驻统计已开启");
            if (status != null) render();
        } else {
            StatsNotificationService.setEnabled(this, false);
            if (status != null) render();
            MaterialDialog.showAlert(this, "通知权限未开启",
                    "没有通知权限，无法在通知栏显示统计。你可以在系统设置中为 NoAd 开启通知后再次打开此开关。",
                    "好", null);
        }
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
