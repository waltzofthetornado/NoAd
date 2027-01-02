package com.noad.app;

import android.app.Activity;
import android.app.Dialog;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.Context;
import android.content.Intent;
import android.graphics.Typeface;
import android.os.Bundle;
import android.text.Editable;
import android.text.InputType;
import android.text.SpannableStringBuilder;
import android.text.Spanned;
import android.text.TextPaint;
import android.text.TextWatcher;
import android.text.method.LinkMovementMethod;
import android.text.style.ClickableSpan;
import android.view.Gravity;
import android.view.inputmethod.EditorInfo;
import android.view.View;
import android.view.ViewGroup;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.HorizontalScrollView;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import android.widget.Toast;

import org.json.JSONObject;
import org.json.JSONArray;

import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/** Viewer for rule decisions, cleanup logs, and aggregated app/module logs. */
public class LogsActivity extends Activity {
    private static final int DISPLAY_LINES = 2000;
    private static final int APP_BUNDLE_LINES = 1000;
    private static final Pattern DOMAIN_PATTERN = Pattern.compile(
            "(?i)(?<![A-Za-z0-9_-])(?:[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?\\.)+"
                    + "(?:[A-Za-z]{2,63}|xn--[A-Za-z0-9-]{2,59})(?![A-Za-z0-9_-])");

    private static final class Tab {
        final String label;
        final String file;
        final String title;

        Tab(String label, String file, String title) {
            this.label = label;
            this.file = file;
            this.title = title;
        }
    }

    private static final Tab[] TABS = new Tab[]{
            new Tab("规则", "rule-matches.log", "规则命中与未命中日志"),
            new Tab("清理", "clean.log", "广告缓存清理日志"),
            new Tab("应用", null, "应用与模块日志")
    };

    private TextView[] tabViews;
    private int activeTab;
    private int requestSeq;

    private TextView fileLabel;
    private TextView copyButton;
    private TextView noteView;
    private TextView logView;
    private ScrollView logScroll;
    private EditText searchInput;
    private TextView searchCount;
    private TextView clearSearch;
    private LinearLayout quickAddBar;
    private LinearLayout aiQuickBar;
    private EditText quickAddInput;
    private TextView quickAllowButton;
    private TextView quickBlockButton;
    private Dialog quickProgress;
    private boolean ruleSaving;
    static final String OPEN_APP_LOG = "open_app_log";
    private final Runnable pendingSearch = this::applySearch;
    private String[] lines, foldedLines;
    private String rawLog = "";
    private String emptyLogText = "";

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        Ui.applySystemBars(this);
        AppLog.i("logs", "打开运行日志");
        buildUi();
        selectTab(getIntent().getBooleanExtra(OPEN_APP_LOG, false) ? 2 : 0, true);
    }

    @Override
    protected void onDestroy() {
        searchInput.removeCallbacks(pendingSearch);
        dismissQuickProgress();
        super.onDestroy();
    }

    private void buildUi() {
        LinearLayout outer = new LinearLayout(this);
        outer.setOrientation(LinearLayout.VERTICAL);
        outer.setBackgroundColor(Ui.color(this, R.color.bg));

        LinearLayout topBar = Ui.topBar(this, "运行日志", true);
        TextView refresh = Ui.textButton(this, "刷新", v -> loadCurrent());
        topBar.addView(refresh);
        outer.addView(topBar);

        noteView = Ui.text(this,
                "",
                12.5f, R.color.secondary, Ui.regular(this));
        noteView.setLineSpacing(Ui.dp(this, 1.8f), 1f);
        noteView.setPadding(Ui.dp(this, 20), Ui.dp(this, 4), Ui.dp(this, 20), Ui.dp(this, 2));
        outer.addView(noteView, new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));

        HorizontalScrollView tabsScroll = new HorizontalScrollView(this);
        tabsScroll.setHorizontalScrollBarEnabled(false);
        tabsScroll.setOverScrollMode(View.OVER_SCROLL_NEVER);
        tabsScroll.setFillViewport(false);
        LinearLayout tabs = new LinearLayout(this);
        tabs.setOrientation(LinearLayout.HORIZONTAL);
        tabs.setPadding(Ui.dp(this, 16), Ui.dp(this, 8), Ui.dp(this, 16), Ui.dp(this, 8));
        tabsScroll.addView(tabs);
        tabViews = new TextView[TABS.length];
        for (int i = 0; i < TABS.length; i++) {
            final int index = i;
            TextView tab = Ui.text(this, TABS[i].label, 13.5f, R.color.label, Ui.medium(this));
            tab.setGravity(Gravity.CENTER);
            tab.setMinHeight(Ui.dp(this, 36));
            tab.setPadding(Ui.dp(this, 16), Ui.dp(this, 8), Ui.dp(this, 16), Ui.dp(this, 8));
            tab.setClickable(true);
            tab.setFocusable(true);
            tab.setForeground(Ui.ripple(this, Ui.color(this, R.color.pressed)));
            tab.setOnClickListener(v -> selectTab(index, true));
            LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
            lp.rightMargin = Ui.dp(this, 8);
            tabs.addView(tab, lp);
            tabViews[i] = tab;
        }
        outer.addView(tabsScroll, new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));

        quickAddBar = new LinearLayout(this);
        quickAddBar.setOrientation(LinearLayout.HORIZONTAL);
        quickAddBar.setGravity(Gravity.CENTER_VERTICAL);
        quickAddBar.setBackground(Ui.rounded(this, Ui.color(this, R.color.fill), 24));
        quickAddBar.setPadding(Ui.dp(this, 18), 0, Ui.dp(this, 4), 0);

        quickAddInput = new EditText(this);
        quickAddInput.setHint("输入或点击日志域名");
        quickAddInput.setSingleLine(true);
        quickAddInput.setTextSize(14.5f);
        quickAddInput.setTextColor(Ui.color(this, R.color.label));
        quickAddInput.setHintTextColor(Ui.color(this, R.color.tertiary));
        quickAddInput.setBackground(null);
        quickAddInput.setPadding(0, 0, 0, 0);
        quickAddInput.setGravity(Gravity.CENTER_VERTICAL);
        quickAddInput.setImeOptions(EditorInfo.IME_ACTION_DONE);
        quickAddInput.setInputType(InputType.TYPE_CLASS_TEXT
                | InputType.TYPE_TEXT_VARIATION_URI);
        quickAddInput.setTypeface(Ui.regular(this));
        quickAddInput.setContentDescription("AI 解析和快捷规则共用的域名");
        quickAddBar.addView(quickAddInput, new LinearLayout.LayoutParams(
                0, Ui.dp(this, 44), 1f));

        quickAllowButton = Ui.textButton(this, "放行规则", v -> quickAddRule(true));
        quickAllowButton.setContentDescription("快捷添加放行规则");
        quickAddBar.addView(quickAllowButton);

        quickBlockButton = Ui.textButton(this, "拦截规则", v -> quickAddRule(false));
        quickBlockButton.setContentDescription("快捷添加拦截规则");
        quickAddBar.addView(quickBlockButton);

        LinearLayout.LayoutParams quickLp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        quickLp.leftMargin = Ui.dp(this, 16);
        quickLp.rightMargin = Ui.dp(this, 16);
        quickLp.topMargin = Ui.dp(this, 8);
        outer.addView(quickAddBar, quickLp);
        quickAddBar.setVisibility(View.GONE);

        aiQuickBar = new LinearLayout(this);
        aiQuickBar.setOrientation(LinearLayout.HORIZONTAL);
        aiQuickBar.setGravity(Gravity.CENTER_VERTICAL);
        aiQuickBar.setPadding(Ui.dp(this, 8), 0, Ui.dp(this, 8), 0);
        TextView aiQuickButton = Ui.textButton(this, "AI 解析域名",
                v -> openAiAnalysis());
        aiQuickButton.setContentDescription("用 AI 解析上方输入的域名，点击日志中的域名可自动填入");
        aiQuickBar.addView(aiQuickButton);
        aiQuickBar.addView(Ui.textButton(this, "查规则来源", v -> RuleTrace.open(this, quickAddInput.getText().toString())));
        LinearLayout.LayoutParams aiLp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        aiLp.leftMargin = Ui.dp(this, 10);
        aiLp.rightMargin = Ui.dp(this, 10);
        aiLp.topMargin = Ui.dp(this, 4);
        outer.addView(aiQuickBar, aiLp);
        aiQuickBar.setVisibility(View.GONE);

        LinearLayout searchBox = new LinearLayout(this);
        searchBox.setOrientation(LinearLayout.HORIZONTAL);
        searchBox.setGravity(Gravity.CENTER_VERTICAL);
        searchBox.setBackground(Ui.rounded(this, Ui.color(this, R.color.fill), 24));
        searchBox.setPadding(Ui.dp(this, 16), 0, Ui.dp(this, 8), 0);

        searchInput = new EditText(this);
        searchInput.setHint("搜索当前日志");
        searchInput.setSingleLine(true);
        searchInput.setTextSize(14.5f);
        searchInput.setTextColor(Ui.color(this, R.color.label));
        searchInput.setHintTextColor(Ui.color(this, R.color.tertiary));
        searchInput.setBackground(null);
        searchInput.setPadding(0, 0, 0, 0);
        searchInput.setGravity(Gravity.CENTER_VERTICAL);
        searchInput.setImeOptions(EditorInfo.IME_ACTION_SEARCH);
        searchInput.setInputType(InputType.TYPE_CLASS_TEXT);
        searchInput.setTypeface(Ui.regular(this));
        searchInput.setContentDescription("搜索日志");
        searchInput.addTextChangedListener(new TextWatcher() {
            @Override
            public void beforeTextChanged(CharSequence s, int start, int count, int after) {
            }

            @Override
            public void onTextChanged(CharSequence s, int start, int before, int count) {
                searchInput.removeCallbacks(pendingSearch);
                if (copyButton != null) copyButton.setEnabled(false);
                if (searchInput.length() == 0) applySearch();
                else searchInput.postDelayed(pendingSearch, 180);
            }

            @Override
            public void afterTextChanged(Editable s) {
            }
        });
        searchBox.addView(searchInput, new LinearLayout.LayoutParams(0,
                Ui.dp(this, 44), 1f));

        searchCount = Ui.text(this, "", 12f, R.color.secondary, Ui.regular(this));
        searchCount.setGravity(Gravity.CENTER_VERTICAL);
        searchCount.setVisibility(View.GONE);
        searchBox.addView(searchCount);

        clearSearch = Ui.text(this, "清除", 12.5f, R.color.blue, Ui.semibold(this));
        clearSearch.setGravity(Gravity.CENTER_VERTICAL);
        clearSearch.setPadding(Ui.dp(this, 12), Ui.dp(this, 8), Ui.dp(this, 8), Ui.dp(this, 8));
        clearSearch.setClickable(true);
        clearSearch.setFocusable(true);
        clearSearch.setForeground(Ui.ripple(this, Ui.color(this, R.color.pressed)));
        clearSearch.setVisibility(View.GONE);
        clearSearch.setOnClickListener(v -> searchInput.setText(""));
        searchBox.addView(clearSearch);

        LinearLayout.LayoutParams searchLp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        searchLp.leftMargin = Ui.dp(this, 16);
        searchLp.rightMargin = Ui.dp(this, 16);
        searchLp.topMargin = Ui.dp(this, 8);
        outer.addView(searchBox, searchLp);

        LinearLayout card = Ui.card(this);
        card.setClipToOutline(true);
        LinearLayout.LayoutParams cardLp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f);
        cardLp.leftMargin = Ui.dp(this, 16);
        cardLp.rightMargin = Ui.dp(this, 16);
        cardLp.topMargin = Ui.dp(this, 10);
        cardLp.bottomMargin = Ui.dp(this, 16);
        outer.addView(card, cardLp);

        LinearLayout header = new LinearLayout(this);
        header.setOrientation(LinearLayout.HORIZONTAL);
        header.setGravity(Gravity.CENTER_VERTICAL);
        header.setPadding(Ui.dp(this, 18), Ui.dp(this, 10), Ui.dp(this, 10), Ui.dp(this, 10));
        fileLabel = Ui.text(this, "", 12.5f, R.color.secondary, Ui.regular(this));
        fileLabel.setSingleLine(true);
        fileLabel.setEllipsize(android.text.TextUtils.TruncateAt.END);
        header.addView(fileLabel, new LinearLayout.LayoutParams(0,
                ViewGroup.LayoutParams.WRAP_CONTENT, 1f));
        copyButton = Ui.text(this, "复制", 14f, R.color.blue, Ui.semibold(this));
        copyButton.setPadding(Ui.dp(this, 14), Ui.dp(this, 8), Ui.dp(this, 12), Ui.dp(this, 8));
        copyButton.setClickable(true);
        copyButton.setFocusable(true);
        copyButton.setForeground(Ui.ripple(this, Ui.color(this, R.color.pressed)));
        copyButton.setOnClickListener(v -> copyCurrent());
        header.addView(copyButton);
        card.addView(header);

        View hair = new View(this);
        hair.setBackgroundColor(Ui.color(this, R.color.separator));
        card.addView(hair, new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, Math.max(1, Ui.dp(this, 0.5f))));

        logScroll = new ScrollView(this);
        logScroll.setFillViewport(true);
        logScroll.setClipToPadding(false);
        logScroll.setOverScrollMode(View.OVER_SCROLL_IF_CONTENT_SCROLLS);
        logScroll.setLayoutParams(new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f));
        logView = Ui.text(this, "", 12f, R.color.label, Typeface.MONOSPACE);
        logView.setTextIsSelectable(true);
        logView.setLinksClickable(true);
        logView.setMovementMethod(LinkMovementMethod.getInstance());
        logView.setLineSpacing(Ui.dp(this, 2f), 1f);
        logView.setPadding(Ui.dp(this, 16), Ui.dp(this, 12), Ui.dp(this, 16), Ui.dp(this, 16));
        logScroll.addView(logView, new ScrollView.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));
        card.addView(logScroll);

        MaterialNavigationBar bottomNav = new MaterialNavigationBar(this,
                new String[]{"防护", "规则", "日志", "更多"},
                new int[]{R.drawable.ic_shield, R.drawable.ic_rules,
                        R.drawable.ic_log, R.drawable.ic_more},
                MainActivity.TAB_LOGS,
                this::selectMainTab);
        outer.addView(bottomNav, new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));
        setContentView(outer);
        outer.setFocusableInTouchMode(true);
        outer.requestFocus();
    }

    private void selectTab(int index, boolean reload) {
        if (index < 0 || index >= TABS.length) return;
        activeTab = index;
        for (int i = 0; i < tabViews.length; i++) {
            boolean active = i == activeTab;
            tabViews[i].setTextColor(Ui.color(this, active ? R.color.on_secondary_container : R.color.secondary));
            tabViews[i].setBackground(active
                    ? Ui.rounded(this, Ui.color(this, R.color.secondary_container), 18)
                    : Ui.rounded(this, Ui.color(this, R.color.fill), 18));
        }
        if (quickAddBar != null) quickAddBar.setVisibility(View.VISIBLE);
        if (aiQuickBar != null) aiQuickBar.setVisibility(View.VISIBLE);
        updateNote();
        if (reload) loadCurrent();
    }

    private void updateNote() {
        if (noteView == null) return;
        if (activeTab == 0) {
            noteView.setText("最多显示最近 " + DISPLAY_LINES
                    + " 行；点击日志中的域名可填入上方输入框，供 AI 解析或添加规则；可在下方搜索。"
                    + "日志可能包含域名与应用包名，复制或分享前请检查。");
        } else if (activeTab == 1) {
            noteView.setText("最多显示最近 " + DISPLAY_LINES
                    + " 行；点击日志中的域名可填入上方输入框，供 AI 解析或添加规则，也可搜索。"
                    + "日志可能包含域名与应用包名，复制或分享前请检查。");
        } else {
            noteView.setText("汇总显示应用日志与模块日志的最新片段；"
                    + "点击日志中的域名可填入上方输入框，供 AI 解析或添加规则。"
                    + "日志可能包含域名与应用包名，复制或分享前请检查。");
        }
    }

    private void loadCurrent() {
        final Tab tab = TABS[activeTab];
        final int token = ++requestSeq;
        fileLabel.setText(tab.title + (tab.file == null ? " · 汇总" : " · " + tab.file));
        copyButton.setEnabled(false);
        copyButton.setAlpha(0.35f);
        showContent("", "正在读取…");
        if (tab.file == null) {
            loadApplicationBundle(token);
            return;
        }
        NoadModule.fetchLog(tab.file, (json, error) -> {
            if (isFinishing() || isDestroyed() || token != requestSeq) return;
            if (error != null) {
                AppLog.w("logs", "读取 " + tab.file + " 失败：" + error);
                showContent("读取失败：\n" + error, "");
                return;
            }
            if (json == null || !json.optBoolean("ok", false)) {
                String message = json != null ? json.optString("error", "未知错误") : "未知错误";
                AppLog.w("logs", "读取 " + tab.file + " 失败：" + message);
                showContent("读取失败：\n" + message, "");
                return;
            }
            if (json.optBoolean("missing", false)) {
                showContent("", "暂无 " + tab.file + "。");
                return;
            }
            showContent(json.optString("content", ""), "暂无日志。");
        });
    }

    private void loadApplicationBundle(final int token) {
        NoadModule.fetchLogBundle((json, error) -> {
            if (isFinishing() || isDestroyed() || token != requestSeq) return;
            StringBuilder content = new StringBuilder();
            if (error != null) {
                AppLog.w("logs", "读取模块日志失败：" + error);
                appendSection(content, "模块日志", "读取失败：" + error);
            } else if (json == null || !json.optBoolean("ok", false)) {
                String message = json != null ? json.optString("error", "未知错误") : "未知错误";
                AppLog.w("logs", "读取模块日志失败：" + message);
                appendSection(content, "模块日志", "读取失败：" + message);
            } else {
                JSONArray files = json.optJSONArray("files");
                if (files != null) {
                    for (int i = 0; i < files.length(); i++) {
                        JSONObject entry = files.optJSONObject(i);
                        if (entry == null) continue;
                        String file = entry.optString("file", "");
                        String body = entry.optString("content", "");
                        String errorText = entry.optString("error", "");
                        if (!errorText.isEmpty()) {
                            appendSection(content,
                                    bundleTitle(file) + " · " + file,
                                    "读取失败：" + errorText);
                            continue;
                        }
                        if (body.trim().isEmpty()) continue;
                        appendSection(content,
                                bundleTitle(file) + " · " + file,
                                body);
                    }
                }
            }
            String appLog = AppLog.readTail(APP_BUNDLE_LINES);
            if (appLog != null && !appLog.trim().isEmpty()) {
                appendSection(content, "NoAd 应用 · app.log", appLog);
            }
            showContent(content.toString(), "暂无应用或模块日志。");
        });
    }

    private static void appendSection(StringBuilder target, String title, String body) {
        if (target.length() > 0) target.append("\n\n");
        target.append("========== ").append(title).append(" ==========\n");
        target.append(body == null ? "" : body.trim());
    }

    private static String bundleTitle(String file) {
        switch (file) {
            case "daemon.log":
                return "守护进程 / 功能启动";
            case "hosts.log":
                return "Hosts 规则更新";
            case "mount.log":
                return "规则挂载";
            case "apk-install.log":
                return "APK 安装";
            case "init.log":
                return "模块初始化";
            case "hosts-build.log":
                return "Hosts 离线构建";
            default:
                return "模块日志";
        }
    }

    private void quickAddRule(final boolean allow) {
        if (ruleSaving) return;
        final String domain = normalizeQuickDomain(
                quickAddInput.getText() == null ? "" : quickAddInput.getText().toString());
        if (domain == null) {
            MaterialDialog.showAlert(this, "域名无效",
                    "请输入有效域名，例如 example.com（不支持 IP 或 URL 路径）。", "好", null);
            return;
        }
        ruleSaving = true;
        setQuickAddBusy(true);
        quickProgress = MaterialDialog.showProgress(this,
                allow ? "正在添加放行规则…" : "正在添加拦截规则…");
        NoadModule.fetchRules((json, error) -> {
            if (isFinishing() || isDestroyed()) {
                dismissQuickProgress();
                ruleSaving = false;
                return;
            }
            if (error != null || json == null || !json.optBoolean("ok", false)) {
                quickAddFailed(allow ? "添加放行规则失败" : "添加拦截规则失败",
                        error != null ? error
                                : (json == null ? "未知错误" : json.optString("error", "未知错误")));
                return;
            }
            final String customHosts = json.optString("custom_hosts", "");
            final String allowlist = json.optString("allowlist", "");
            String coveredAllow = coveringDomain(parseRuleDomains(allowlist, true), domain);
            if (coveredAllow != null) {
                if (allow) {
                    quickAddFailed("已有放行规则",
                            "该域名已被现有放行规则覆盖：" + coveredAllow);
                } else {
                    quickAddFailed("无法添加拦截规则",
                            "该域名已被现有放行规则覆盖：" + coveredAllow
                                    + "\n放行规则优先，请先在规则管理中移除对应放行规则。");
                }
                return;
            }
            if (!allow) {
                String coveredBlock = coveringDomain(parseRuleDomains(customHosts, false), domain);
                if (coveredBlock != null) {
                    quickAddFailed("已有拦截规则",
                            "该域名已被现有拦截规则覆盖：" + coveredBlock);
                    return;
                }
            }
            String updatedCustomHosts = allow
                    ? customHosts : appendRuleLine(customHosts, "0.0.0.0 " + domain);
            String updatedAllowlist = allow
                    ? appendRuleLine(allowlist, domain) : allowlist;
            NoadModule.saveRules(this, updatedCustomHosts, updatedAllowlist,
                    (saveJson, saveError) -> {
                        if (isFinishing() || isDestroyed()) {
                            dismissQuickProgress();
                            ruleSaving = false;
                            return;
                        }
                        if (saveError != null || saveJson == null
                                || !saveJson.optBoolean("ok", false)) {
                            quickAddFailed(allow ? "添加放行规则失败" : "添加拦截规则失败",
                                    saveError != null ? saveError
                                            : (saveJson == null ? "未知错误"
                                            : saveJson.optString("error", "未知错误")));
                            return;
                        }
                        dismissQuickProgress();
                        ruleSaving = false;
                        setQuickAddBusy(false);
                        quickAddInput.setText("");
                        AppLog.i("logs",
                                (allow ? "快捷添加放行规则：" : "快捷添加拦截规则：") + domain);
                        String message = allow
                                ? "已将 " + domain + " 加入放行规则（白名单）。\n"
                                + "子域名同样生效；后台将在数秒内重新加载规则。"
                                : "已将 " + domain + " 加入拦截规则（自定义 Hosts）。\n"
                                + "后台将在数秒内重新加载规则。";
                        MaterialDialog.showAlert(this,
                                allow ? "已添加放行规则" : "已添加拦截规则",
                                message, "好", null);
                    });
        });
    }

    private void quickAddFailed(String title, String message) {
        dismissQuickProgress();
        ruleSaving = false;
        setQuickAddBusy(false);
        MaterialDialog.showAlert(this, title, message, "好", null);
    }

    private void dismissQuickProgress() {
        if (quickProgress != null) {
            quickProgress.dismiss();
            quickProgress = null;
        }
    }

    private void setQuickAddBusy(boolean busy) {
        if (quickAddInput != null) quickAddInput.setEnabled(!busy);
        if (quickAllowButton != null) {
            quickAllowButton.setEnabled(!busy);
            quickAllowButton.setAlpha(busy ? 0.38f : 1f);
        }
        if (quickBlockButton != null) {
            quickBlockButton.setEnabled(!busy);
            quickBlockButton.setAlpha(busy ? 0.38f : 1f);
        }
    }

    private static String normalizeQuickDomain(String raw) {
        if (raw == null) return null;
        String d = raw.trim().toLowerCase(Locale.ROOT);
        if (d.startsWith("@@")) d = d.substring(2);
        if (d.startsWith("||")) d = d.substring(2);
        if (d.startsWith("*.")) d = d.substring(2);
        if (d.startsWith(".")) d = d.substring(1);
        if (d.endsWith("^")) d = d.substring(0, d.length() - 1);
        if (d.endsWith(".")) d = d.substring(0, d.length() - 1);
        return isValidQuickDomain(d) ? d : null;
    }

    private static boolean isValidQuickDomain(String host) {
        if (host == null || host.isEmpty() || host.length() > 253) return false;
        String[] labels = host.split("\\.", -1);
        if (labels.length < 2) return false;
        for (int i = 0; i < labels.length; i++) {
            String label = labels[i];
            if (label.isEmpty() || label.length() > 63) return false;
            if (label.charAt(0) == '-' || label.charAt(label.length() - 1) == '-') {
                return false;
            }
            boolean allDigits = true;
            for (int j = 0; j < label.length(); j++) {
                char c = label.charAt(j);
                if (c >= '0' && c <= '9') continue;
                allDigits = false;
                if (!(c >= 'a' && c <= 'z')) {
                    if (c != '-') return false;
                }
            }
            if (allDigits && i == labels.length - 1) return false;
        }
        return true;
    }

    private static List<String> parseRuleDomains(String text, boolean allowFile) {
        List<String> domains = new ArrayList<>();
        if (text == null) return domains;
        String[] lines = text.replace("\r\n", "\n").replace('\r', '\n').split("\n", -1);
        for (String raw : lines) {
            String line = raw.trim();
            if (line.isEmpty() || line.startsWith("#") || line.startsWith("!")) continue;
            int hash = line.indexOf('#');
            if (hash >= 0) line = line.substring(0, hash).trim();
            if (line.isEmpty()) continue;
            String domain = normalizeQuickDomain(line);
            if (domain != null) {
                addDomain(domains, domain);
                continue;
            }
            if (!allowFile && line.startsWith("||")) continue;
            String[] fields = line.split("\\s+");
            if (fields.length < 2) continue;
            for (int i = 1; i < fields.length; i++) {
                addDomain(domains, normalizeQuickDomain(fields[i]));
            }
        }
        return domains;
    }

    private static void addDomain(List<String> domains, String domain) {
        if (domain != null && !domains.contains(domain)) domains.add(domain);
    }

    private static String coveringDomain(List<String> rules, String domain) {
        String current = domain;
        while (true) {
            if (rules.contains(current)) return current;
            int dot = current.indexOf('.');
            if (dot < 0) break;
            current = current.substring(dot + 1);
        }
        return null;
    }

    private static String appendRuleLine(String text, String line) {
        String base = text == null ? "" : text.trim();
        if (base.isEmpty()) return line + "\n";
        return base + "\n" + line + "\n";
    }

    private void selectMainTab(int index) {
        if (index == MainActivity.TAB_LOGS) {
            if (logScroll != null) logScroll.scrollTo(0, 0);
            return;
        }
        Intent intent = new Intent(this, MainActivity.class);
        intent.addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP | Intent.FLAG_ACTIVITY_SINGLE_TOP);
        intent.putExtra(MainActivity.EXTRA_SELECTED_TAB, index);
        startActivity(intent);
        finish();
    }

    private void openAiAnalysis() {
        Intent intent = new Intent(this, AiAnalyzeActivity.class);
        String domain = quickAddInput == null || quickAddInput.getText() == null
                ? "" : quickAddInput.getText().toString().trim();
        if (!domain.isEmpty()) {
            intent.putExtra(AiAnalyzeActivity.EXTRA_DOMAIN, domain);
        }
        startActivity(intent);
    }

    private void fillDomainFromLog(String domain) {
        String normalized = normalizeQuickDomain(domain);
        if (normalized == null || quickAddInput == null) return;
        quickAddInput.setText(normalized);
        quickAddInput.setSelection(quickAddInput.length());
        Toast.makeText(this, "已填入域名：" + normalized, Toast.LENGTH_SHORT).show();
        AppLog.i("logs", "点击域名填入：" + normalized);
    }

    private void setLogContent(String text) {
        SpannableStringBuilder styled = new SpannableStringBuilder(text);
        Matcher matcher = DOMAIN_PATTERN.matcher(text);
        while (matcher.find()) {
            String domain = normalizeQuickDomain(matcher.group());
            if (domain == null || isKnownFileSuffix(domain)) continue;
            final String target = domain;
            ClickableSpan span = new ClickableSpan() {
                @Override
                public void onClick(View widget) {
                    fillDomainFromLog(target);
                }

                @Override
                public void updateDrawState(TextPaint ds) {
                    super.updateDrawState(ds);
                    ds.setColor(Ui.color(LogsActivity.this, R.color.label));
                    ds.setUnderlineText(true);
                    ds.bgColor = Ui.color(LogsActivity.this, R.color.fill_strong);
                }
            };
            styled.setSpan(span, matcher.start(), matcher.end(),
                    Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
        }
        logView.setText(styled);
    }

    private static boolean isKnownFileSuffix(String domain) {
        int dot = domain.lastIndexOf('.');
        if (dot < 0) return false;
        String suffix = domain.substring(dot + 1).toLowerCase(Locale.ROOT);
        switch (suffix) {
            case "log": case "old": case "zip": case "apk": case "md": case "json":
            case "txt": case "conf": case "properties": case "xml": case "sh": case "go":
            case "java": case "py": case "dex": case "so": case "crt": case "key":
            case "pem": case "db": case "bin": case "yml": case "yaml": case "html":
            case "htm": case "css": case "js": case "png": case "jpg": case "jpeg":
            case "webp": case "gif": case "svg": case "ini": case "cfg": case "csv":
            case "kt": case "gradle": case "lock": case "toml": case "c": case "h":
            case "cc": case "cpp": case "rs": case "rb": case "php": case "sql":
            case "ts": case "tsx": case "jsx":
                return true;
            default:
                return false;
        }
    }

    private void showContent(String content, String emptyText) {
        searchInput.removeCallbacks(pendingSearch);
        lines = foldedLines = null;
        rawLog = content == null ? "" : content.trim();
        emptyLogText = emptyText == null ? "" : emptyText;
        applySearch();
    }

    private void applySearch() {
        if (logView == null || searchInput == null) return;
        String query = searchInput.getText().toString().trim();
        String lower = query.toLowerCase(Locale.ROOT);
        boolean searching = !lower.isEmpty();
        searchCount.setVisibility(searching ? View.VISIBLE : View.GONE);
        clearSearch.setVisibility(searching ? View.VISIBLE : View.GONE);
        if (rawLog.isEmpty()) {
            logView.setText(emptyLogText);
            copyButton.setEnabled(false);
            copyButton.setAlpha(0.35f);
            searchCount.setText(searching ? "匹配 0 行" : "");
            logScroll.post(() -> logScroll.scrollTo(0, 0));
            return;
        }
        String display;
        if (!searching) {
            display = rawLog;
            searchCount.setText("");
        } else {
            if (lines == null) {
                lines = rawLog.split("\n", -1);
                foldedLines = new String[lines.length];
                for (int i = 0; i < lines.length; i++) foldedLines[i] = lines[i].toLowerCase(Locale.ROOT);
            }
            StringBuilder matched = new StringBuilder();
            int count = 0;
            for (int i = 0; i < lines.length; i++) {
                if (foldedLines[i].contains(lower)) {
                    String line = lines[i];
                    if (count > 0) matched.append('\n');
                    matched.append(line);
                    count++;
                }
            }
            searchCount.setText("匹配 " + count + " 行");
            if (count == 0) {
                logView.setText("没有匹配的日志行。");
                if (copyButton != null) copyButton.setEnabled(false);
                copyButton.setAlpha(0.35f);
                logScroll.post(() -> logScroll.scrollTo(0, 0));
                return;
            }
            display = matched.toString();
        }
        setLogContent(display);
        copyButton.setEnabled(true);
        copyButton.setAlpha(1f);
        logScroll.post(() -> {
            if (searching) logScroll.scrollTo(0, 0);
            else logScroll.fullScroll(View.FOCUS_DOWN);
        });
    }

    private void copyCurrent() {
        CharSequence body = logView.getText();
        if (body == null || body.length() == 0) {
            Toast.makeText(this, "当前没有可复制的日志", Toast.LENGTH_SHORT).show();
            return;
        }
        ClipboardManager manager = (ClipboardManager) getSystemService(Context.CLIPBOARD_SERVICE);
        if (manager == null) {
            Toast.makeText(this, "无法访问剪贴板", Toast.LENGTH_SHORT).show();
            return;
        }
        manager.setPrimaryClip(ClipData.newPlainText("NoAd log", body));
        Toast.makeText(this, "已复制当前显示的日志", Toast.LENGTH_SHORT).show();
        AppLog.i("logs", "已复制 " + TABS[activeTab].label + " 日志");
    }
}
