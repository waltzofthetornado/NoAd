package com.noad.app;

import android.app.Activity;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.Context;
import android.graphics.Typeface;
import android.os.Bundle;
import android.text.Editable;
import android.text.InputType;
import android.text.TextWatcher;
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

import java.util.Locale;

/** Read-only viewer for daemon, hosts, mount, install and application logs. */
public class LogsActivity extends Activity {
    private static final int DISPLAY_LINES = 2000;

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
            new Tab("后台", "daemon.log", "后台守护进程日志"),
            new Tab("规则", "hosts.log", "Hosts 规则构建日志"),
            new Tab("命中", "rule-matches.log", "规则命中与未命中日志"),
            new Tab("挂载", "mount.log", "Hosts / CA 挂载日志"),
            new Tab("安装", "apk-install.log", "内置应用安装日志"),
            new Tab("清理", "clean.log", "广告缓存清理日志"),
            new Tab("初始化", "init.log", "模块初始化日志"),
            new Tab("应用", null, "NoAd 应用日志")
    };

    private TextView[] tabViews;
    private int activeTab;
    private int requestSeq;

    private TextView fileLabel;
    private TextView copyButton;
    private TextView logView;
    private ScrollView logScroll;
    private EditText searchInput;
    private TextView searchCount;
    private TextView clearSearch;
    private String rawLog = "";
    private String emptyLogText = "";

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        Ui.applySystemBars(this);
        AppLog.i("logs", "打开运行日志");
        buildUi();
        selectTab(0, true);
    }

    private void buildUi() {
        LinearLayout outer = new LinearLayout(this);
        outer.setOrientation(LinearLayout.VERTICAL);
        outer.setBackgroundColor(Ui.color(this, R.color.bg));

        LinearLayout topBar = Ui.topBar(this, "运行日志", true);
        TextView refresh = Ui.textButton(this, "刷新", v -> loadCurrent());
        topBar.addView(refresh);
        outer.addView(topBar);

        TextView note = Ui.text(this,
                "最多显示最近 " + DISPLAY_LINES + " 行，可在下方搜索。日志可能包含域名与应用包名，复制或分享前请检查。",
                12f, R.color.secondary, Ui.regular(this));
        note.setPadding(Ui.dp(this, 20), Ui.dp(this, 10), Ui.dp(this, 20), Ui.dp(this, 2));
        outer.addView(note, new LinearLayout.LayoutParams(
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
            tab.setMinHeight(Ui.dp(this, 34));
            tab.setPadding(Ui.dp(this, 14), Ui.dp(this, 7), Ui.dp(this, 14), Ui.dp(this, 7));
            tab.setClickable(true);
            tab.setFocusable(true);
            tab.setOnClickListener(v -> selectTab(index, true));
            LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
            lp.rightMargin = Ui.dp(this, 7);
            tabs.addView(tab, lp);
            tabViews[i] = tab;
        }
        outer.addView(tabsScroll, new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));

        LinearLayout searchBox = new LinearLayout(this);
        searchBox.setOrientation(LinearLayout.HORIZONTAL);
        searchBox.setGravity(Gravity.CENTER_VERTICAL);
        searchBox.setBackground(Ui.rounded(this, Ui.color(this, R.color.fill), 10));
        searchBox.setPadding(Ui.dp(this, 14), 0, Ui.dp(this, 8), 0);

        searchInput = new EditText(this);
        searchInput.setHint("搜索当前日志");
        searchInput.setSingleLine(true);
        searchInput.setTextSize(14f);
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
                applySearch();
            }

            @Override
            public void afterTextChanged(Editable s) {
            }
        });
        searchBox.addView(searchInput, new LinearLayout.LayoutParams(0,
                Ui.dp(this, 42), 1f));

        searchCount = Ui.text(this, "", 12f, R.color.secondary, Ui.regular(this));
        searchCount.setGravity(Gravity.CENTER_VERTICAL);
        searchCount.setVisibility(View.GONE);
        searchBox.addView(searchCount);

        clearSearch = Ui.text(this, "清除", 12.5f, R.color.blue, Ui.semibold(this));
        clearSearch.setGravity(Gravity.CENTER_VERTICAL);
        clearSearch.setPadding(Ui.dp(this, 10), Ui.dp(this, 8), Ui.dp(this, 2), Ui.dp(this, 8));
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
        searchLp.topMargin = Ui.dp(this, 4);
        outer.addView(searchBox, searchLp);

        LinearLayout card = Ui.card(this);
        LinearLayout.LayoutParams cardLp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f);
        cardLp.leftMargin = Ui.dp(this, 16);
        cardLp.rightMargin = Ui.dp(this, 16);
        cardLp.topMargin = Ui.dp(this, 6);
        cardLp.bottomMargin = Ui.dp(this, 20);
        outer.addView(card, cardLp);

        LinearLayout header = new LinearLayout(this);
        header.setOrientation(LinearLayout.HORIZONTAL);
        header.setGravity(Gravity.CENTER_VERTICAL);
        header.setPadding(Ui.dp(this, 16), Ui.dp(this, 10), Ui.dp(this, 8), Ui.dp(this, 10));
        fileLabel = Ui.text(this, "", 12.5f, R.color.secondary, Ui.regular(this));
        fileLabel.setSingleLine(true);
        fileLabel.setEllipsize(android.text.TextUtils.TruncateAt.END);
        header.addView(fileLabel, new LinearLayout.LayoutParams(0,
                ViewGroup.LayoutParams.WRAP_CONTENT, 1f));
        copyButton = Ui.text(this, "复制", 14f, R.color.blue, Ui.semibold(this));
        copyButton.setPadding(Ui.dp(this, 12), Ui.dp(this, 6), Ui.dp(this, 10), Ui.dp(this, 6));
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
        logView = Ui.text(this, "", 11.5f, R.color.label, Typeface.MONOSPACE);
        logView.setTextIsSelectable(true);
        logView.setLineSpacing(Ui.dp(this, 2f), 1f);
        logView.setPadding(Ui.dp(this, 14), Ui.dp(this, 12), Ui.dp(this, 14), Ui.dp(this, 16));
        logScroll.addView(logView, new ScrollView.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));
        card.addView(logScroll);

        setContentView(outer);
        outer.setFocusableInTouchMode(true);
        outer.requestFocus();
    }

    private void selectTab(int index, boolean reload) {
        if (index < 0 || index >= TABS.length) return;
        activeTab = index;
        for (int i = 0; i < tabViews.length; i++) {
            boolean active = i == activeTab;
            tabViews[i].setTextColor(Ui.color(this, active ? R.color.on_primary : R.color.secondary));
            tabViews[i].setBackground(active
                    ? Ui.rounded(this, Ui.color(this, R.color.blue), 9)
                    : Ui.rounded(this, Ui.color(this, R.color.fill), 9));
        }
        if (reload) loadCurrent();
    }

    private void loadCurrent() {
        final Tab tab = TABS[activeTab];
        final int token = ++requestSeq;
        fileLabel.setText(tab.title + (tab.file == null ? " · app.log" : " · " + tab.file));
        copyButton.setEnabled(false);
        copyButton.setAlpha(0.35f);
        logView.setText("正在读取…");
        if (tab.file == null) {
            String text = AppLog.readTail(DISPLAY_LINES);
            if (token != requestSeq) return;
            showContent(text, "暂无应用日志。");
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

    private void showContent(String content, String emptyText) {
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
            String[] lines = rawLog.split("\n", -1);
            StringBuilder matched = new StringBuilder();
            int count = 0;
            for (String line : lines) {
                if (line.toLowerCase(Locale.ROOT).contains(lower)) {
                    if (count > 0) matched.append('\n');
                    matched.append(line);
                    count++;
                }
            }
            searchCount.setText("匹配 " + count + " 行");
            if (count == 0) {
                logView.setText("没有匹配的日志行。");
                copyButton.setEnabled(false);
                copyButton.setAlpha(0.35f);
                logScroll.post(() -> logScroll.scrollTo(0, 0));
                return;
            }
            display = matched.toString();
        }
        logView.setText(display);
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
