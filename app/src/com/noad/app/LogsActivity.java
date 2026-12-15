package com.noad.app;

import android.app.Activity;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.Context;
import android.graphics.Typeface;
import android.os.Bundle;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.FrameLayout;
import android.widget.HorizontalScrollView;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import android.widget.Toast;

import org.json.JSONObject;

/** Read-only viewer for daemon, hosts, mount, install and application logs. */
public class LogsActivity extends Activity {
    private static final int DISPLAY_LINES = 300;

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

        FrameLayout topBar = new FrameLayout(this);
        topBar.setLayoutParams(new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, Ui.dp(this, 52)));
        topBar.setPadding(Ui.dp(this, 8), 0, Ui.dp(this, 8), 0);

        LinearLayout back = new LinearLayout(this);
        back.setOrientation(LinearLayout.HORIZONTAL);
        back.setGravity(Gravity.CENTER_VERTICAL);
        back.setClickable(true);
        back.setFocusable(true);
        back.setForeground(Ui.ripple(this, Ui.color(this, R.color.pressed)));
        ImageView backIcon = Ui.iconView(this, R.drawable.ic_chevron_left, Ui.color(this, R.color.blue), 20);
        back.addView(backIcon, new LinearLayout.LayoutParams(Ui.dp(this, 22), Ui.dp(this, 22)));
        TextView backText = Ui.text(this, "返回", 17f, R.color.blue, Ui.regular(this));
        back.addView(backText);
        back.setPadding(Ui.dp(this, 2), Ui.dp(this, 8), Ui.dp(this, 10), Ui.dp(this, 8));
        back.setOnClickListener(v -> finish());
        topBar.addView(back, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT,
                Gravity.START | Gravity.CENTER_VERTICAL));

        TextView title = Ui.text(this, "运行日志", 17f, R.color.label, Ui.semibold(this));
        title.setGravity(Gravity.CENTER);
        topBar.addView(title, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT,
                Gravity.CENTER));

        TextView refresh = Ui.text(this, "刷新", 17f, R.color.blue, Ui.semibold(this));
        refresh.setGravity(Gravity.CENTER);
        refresh.setPadding(Ui.dp(this, 10), Ui.dp(this, 8), Ui.dp(this, 4), Ui.dp(this, 8));
        refresh.setClickable(true);
        refresh.setFocusable(true);
        refresh.setForeground(Ui.ripple(this, Ui.color(this, R.color.pressed)));
        refresh.setOnClickListener(v -> loadCurrent());
        topBar.addView(refresh, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT,
                Gravity.END | Gravity.CENTER_VERTICAL));
        outer.addView(topBar);

        View topLine = new View(this);
        topLine.setBackgroundColor(Ui.color(this, R.color.separator));
        outer.addView(topLine, new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, Math.max(1, Ui.dp(this, 0.5f))));

        TextView note = Ui.text(this,
                "显示最近 " + DISPLAY_LINES + " 行。日志可能包含域名与应用包名，复制或分享前请检查。",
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
    }

    private void selectTab(int index, boolean reload) {
        if (index < 0 || index >= TABS.length) return;
        activeTab = index;
        for (int i = 0; i < tabViews.length; i++) {
            boolean active = i == activeTab;
            tabViews[i].setTextColor(Ui.color(this, active ? R.color.white : R.color.secondary));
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
        String text = content == null ? "" : content.trim();
        if (text.isEmpty()) {
            logView.setText(emptyText);
            copyButton.setEnabled(false);
            copyButton.setAlpha(0.35f);
            return;
        }
        logView.setText(text);
        copyButton.setEnabled(true);
        copyButton.setAlpha(1f);
        logScroll.post(() -> logScroll.fullScroll(View.FOCUS_DOWN));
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
        Toast.makeText(this, "已复制当前日志", Toast.LENGTH_SHORT).show();
        AppLog.i("logs", "已复制 " + TABS[activeTab].label + " 日志");
    }
}
