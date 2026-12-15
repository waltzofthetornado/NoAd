package com.noad.app;

import android.app.Activity;
import android.app.Dialog;
import android.content.Intent;
import android.graphics.Typeface;
import android.os.Bundle;
import android.text.InputType;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.inputmethod.EditorInfo;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;
import java.util.Locale;

/** Adds, edits or deletes one external hosts rule-set subscription. */
public class SubscriptionEditActivity extends Activity {
    private EditText nameEdit;
    private EditText urlsEdit;
    private IosSwitch enabledSwitch;
    private TextView saveButton;

    private Dialog activeProgress;
    private int index = -1;
    private boolean isNew = true;
    private boolean saving;
    private boolean loaded;
    private boolean initError;
    private String initErrorMessage = "";

    private String initialName = "";
    private String initialUrls = "";
    private boolean initialEnabled = true;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        Ui.applySystemBars(this);
        readExtras();
        buildUi();
        if (initError) {
            IosDialog.showAlert(this, "读取规则集失败",
                    initErrorMessage.isEmpty() ? "未知错误" : initErrorMessage, "好", this::finish);
        }
    }

    @Override
    protected void onDestroy() {
        dismissProgress();
        super.onDestroy();
    }

    private void readExtras() {
        index = getIntent().getIntExtra("index", -1);
        String raw = getIntent().getStringExtra("item");
        if (index >= 0) {
            if (raw == null) {
                initError = true;
                initErrorMessage = "缺少规则集数据";
                return;
            }
            try {
                JSONObject item = new JSONObject(raw);
                initialName = item.optString("name", "");
                JSONArray urls = item.optJSONArray("urls");
                StringBuilder sb = new StringBuilder();
                if (urls != null) {
                    for (int i = 0; i < urls.length(); i++) {
                        if (i > 0) sb.append('\n');
                        sb.append(urls.optString(i, ""));
                    }
                }
                initialUrls = sb.toString();
                initialEnabled = item.optBoolean("enabled", true);
                isNew = false;
            } catch (Exception e) {
                initError = true;
                initErrorMessage = "无法读取规则集：" + e.getMessage();
            }
        }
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
        back.setOnClickListener(v -> confirmDiscard());
        topBar.addView(back, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT,
                Gravity.START | Gravity.CENTER_VERTICAL));

        TextView title = Ui.text(this, isNew ? "添加规则集" : "编辑规则集",
                17f, R.color.label, Ui.semibold(this));
        title.setGravity(Gravity.CENTER);
        topBar.addView(title, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT,
                Gravity.CENTER));

        saveButton = Ui.text(this, "保存", 17f, R.color.blue, Ui.semibold(this));
        saveButton.setGravity(Gravity.CENTER);
        saveButton.setPadding(Ui.dp(this, 10), Ui.dp(this, 8), Ui.dp(this, 4), Ui.dp(this, 8));
        saveButton.setClickable(true);
        saveButton.setFocusable(true);
        saveButton.setForeground(Ui.ripple(this, Ui.color(this, R.color.pressed)));
        saveButton.setOnClickListener(v -> saveSubscription());
        saveButton.setEnabled(!initError);
        saveButton.setAlpha(initError ? 0.35f : 1f);
        topBar.addView(saveButton, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT,
                Gravity.END | Gravity.CENTER_VERTICAL));
        outer.addView(topBar);

        View topLine = new View(this);
        topLine.setBackgroundColor(Ui.color(this, R.color.separator));
        outer.addView(topLine, new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, Math.max(1, Ui.dp(this, 0.5f))));

        ScrollView scroll = new ScrollView(this);
        scroll.setFillViewport(true);
        scroll.setClipToPadding(false);
        scroll.setOverScrollMode(View.OVER_SCROLL_NEVER);
        scroll.setLayoutParams(new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f));
        LinearLayout content = new LinearLayout(this);
        content.setOrientation(LinearLayout.VERTICAL);
        content.setPadding(Ui.dp(this, 16), Ui.dp(this, 4), Ui.dp(this, 16), Ui.dp(this, 34));
        scroll.addView(content, new ScrollView.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));

        addFieldHeader(content, "名称", "显示在订阅列表中。留空时后台会根据订阅地址自动命名。");
        LinearLayout nameCard = Ui.card(this);
        nameCard.setBackground(Ui.rounded(this, Ui.color(this, R.color.card), 14));
        LinearLayout.LayoutParams nclp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        nclp.topMargin = Ui.dp(this, 8);
        nameCard.setLayoutParams(nclp);
        nameEdit = createNameEditor();
        nameEdit.setText(initialName);
        nameEdit.setSelection(nameEdit.getText().length());
        nameCard.addView(nameEdit, new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));
        content.addView(nameCard);

        addFieldHeader(content, "订阅地址",
                "每行一个 http/https 地址；同一规则集的镜像地址也可以用 | 分隔。更新时按顺序尝试，任意一个成功即可。");
        LinearLayout urlsCard = Ui.card(this);
        urlsCard.setBackground(Ui.rounded(this, Ui.color(this, R.color.card), 14));
        LinearLayout.LayoutParams uclp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        uclp.topMargin = Ui.dp(this, 8);
        urlsCard.setLayoutParams(uclp);
        urlsEdit = createUrlsEditor();
        urlsEdit.setText(initialUrls);
        urlsEdit.setSelection(urlsEdit.getText().length());
        urlsCard.addView(urlsEdit, new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, Ui.dp(this, 148)));
        content.addView(urlsCard);

        LinearLayout statusCard = Ui.card(this);
        LinearLayout.LayoutParams sclp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        sclp.topMargin = Ui.dp(this, 20);
        statusCard.setLayoutParams(sclp);
        enabledSwitch = new IosSwitch(this);
        enabledSwitch.setChecked(initialEnabled, false);
        enabledSwitch.setContentDescription("启用规则集开关");
        View statusRow = Ui.row(this, 0, 0, "启用规则集",
                "停用后立即从 Hosts 移除对应规则，本地缓存会保留",
                enabledSwitch, false, true,
                v -> enabledSwitch.setChecked(!enabledSwitch.isChecked(), true));
        Ui.addRow(statusCard, statusRow, true);
        content.addView(statusCard);

        if (!isNew) {
            LinearLayout deleteCard = Ui.card(this);
            LinearLayout.LayoutParams dclp = new LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
            dclp.topMargin = Ui.dp(this, 20);
            deleteCard.setLayoutParams(dclp);
            TextView deleteButton = Ui.text(this, "删除规则集", 16f, R.color.red, Ui.regular(this));
            deleteButton.setGravity(Gravity.CENTER);
            deleteButton.setMinHeight(Ui.dp(this, 52));
            deleteButton.setPadding(Ui.dp(this, 16), Ui.dp(this, 14), Ui.dp(this, 16), Ui.dp(this, 14));
            deleteButton.setClickable(true);
            deleteButton.setFocusable(true);
            deleteButton.setForeground(Ui.ripple(this, Ui.color(this, R.color.pressed)));
            deleteButton.setOnClickListener(v -> confirmDelete());
            deleteCard.addView(deleteButton, new LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));
            content.addView(deleteCard);
        }

        TextView footer = Ui.text(this,
                "删除或停用后，对应规则会立即从 Hosts 移除；新增或更换地址后，请点击「立即更新 Hosts 规则」下载规则。",
                12f, R.color.tertiary, Ui.regular(this));
        footer.setGravity(Gravity.CENTER);
        footer.setLineSpacing(Ui.dp(this, 2f), 1f);
        LinearLayout.LayoutParams flp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        flp.topMargin = Ui.dp(this, 22);
        content.addView(footer, flp);

        outer.addView(scroll);
        setContentView(outer);
        loaded = true;
    }

    private void addFieldHeader(LinearLayout parent, String title, String description) {
        TextView heading = Ui.text(this, title, 14f, R.color.label, Ui.semibold(this));
        LinearLayout.LayoutParams hlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        hlp.topMargin = Ui.dp(this, 20);
        hlp.leftMargin = Ui.dp(this, 4);
        parent.addView(heading, hlp);

        TextView desc = Ui.text(this, description, 12f, R.color.secondary, Ui.regular(this));
        desc.setLineSpacing(Ui.dp(this, 1.5f), 1f);
        LinearLayout.LayoutParams dlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        dlp.topMargin = Ui.dp(this, 4);
        dlp.leftMargin = Ui.dp(this, 4);
        dlp.rightMargin = Ui.dp(this, 4);
        parent.addView(desc, dlp);
    }

    private EditText createNameEditor() {
        EditText edit = new EditText(this);
        edit.setTextSize(15f);
        edit.setTextColor(Ui.color(this, R.color.label));
        edit.setHintTextColor(Ui.color(this, R.color.tertiary));
        edit.setHint("例如：AdAway");
        edit.setBackground(null);
        edit.setPadding(Ui.dp(this, 14), Ui.dp(this, 12), Ui.dp(this, 14), Ui.dp(this, 12));
        edit.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS);
        edit.setSingleLine(true);
        edit.setMaxLines(1);
        return edit;
    }

    private EditText createUrlsEditor() {
        EditText edit = new EditText(this);
        edit.setTextSize(13f);
        edit.setTypeface(Typeface.MONOSPACE);
        edit.setTextColor(Ui.color(this, R.color.label));
        edit.setHintTextColor(Ui.color(this, R.color.tertiary));
        edit.setHint("https://adaway.org/hosts.txt");
        edit.setBackground(null);
        edit.setGravity(Gravity.TOP | Gravity.START);
        edit.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_MULTI_LINE
                | InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS);
        edit.setImeOptions(EditorInfo.IME_FLAG_NO_EXTRACT_UI);
        edit.setHorizontallyScrolling(false);
        edit.setVerticalScrollBarEnabled(true);
        edit.setOverScrollMode(View.OVER_SCROLL_IF_CONTENT_SCROLLS);
        edit.setPadding(Ui.dp(this, 14), Ui.dp(this, 12), Ui.dp(this, 14), Ui.dp(this, 12));
        return edit;
    }

    private static String text(EditText edit) {
        return edit.getText() == null ? "" : edit.getText().toString();
    }

    private boolean isDirty() {
        if (!loaded) return false;
        return !text(nameEdit).equals(initialName)
                || !text(urlsEdit).equals(initialUrls)
                || enabledSwitch.isChecked() != initialEnabled;
    }

    private void confirmDiscard() {
        if (saving) return;
        if (!isDirty()) {
            finish();
            return;
        }
        IosDialog.showConfirm(this, "放弃更改？", "尚未保存的规则集修改将丢失。",
                "放弃", "继续编辑", true, this::finish);
    }

    private List<String> parseUrls(String raw) {
        List<String> out = new ArrayList<>();
        if (raw == null) return out;
        for (String line : raw.split("[\\r\\n|]+")) {
            String u = line.trim();
            if (!u.isEmpty()) out.add(u);
        }
        return out;
    }

    private void saveSubscription() {
        if (saving || initError) return;
        String name = text(nameEdit).trim();
        List<String> urls = parseUrls(text(urlsEdit));
        if (urls.isEmpty()) {
            IosDialog.showAlert(this, "无法保存", "请至少填写一个订阅地址。", "好", null);
            return;
        }
        if (name.codePointCount(0, name.length()) > 80) {
            IosDialog.showAlert(this, "无法保存", "规则集名称最多 80 个字符。", "好", null);
            return;
        }
        if (urls.size() > 16) {
            IosDialog.showAlert(this, "无法保存", "一个规则集最多支持 16 个订阅地址。", "好", null);
            return;
        }
        for (String u : urls) {
            String lower = u.toLowerCase(Locale.ROOT);
            if (!lower.startsWith("http://") && !lower.startsWith("https://")) {
                IosDialog.showAlert(this, "无法保存",
                        "订阅地址只支持 http/https：" + shorten(u, 80), "好", null);
                return;
            }
        }

        final JSONObject item = new JSONObject();
        try {
            JSONArray urlArray = new JSONArray();
            for (String u : urls) urlArray.put(u);
            item.put("name", name);
            item.put("urls", urlArray);
            item.put("enabled", enabledSwitch.isChecked());
        } catch (Exception e) {
            IosDialog.showAlert(this, "无法保存", "构建订阅数据失败：" + e.getMessage(), "好", null);
            return;
        }

        beginSave("正在保存并应用更改…");
        NoadModule.fetchSubscriptions((json, error) -> {
            if (isFinishing() || isDestroyed()) return;
            if (error != null || json == null || !json.optBoolean("ok", false)) {
                String msg = error != null ? error
                        : (json != null ? json.optString("error", "读取订阅失败") : "读取订阅失败");
                failSave("读取订阅失败", msg);
                return;
            }
            JSONArray list = json.optJSONArray("subscriptions");
            if (list == null) list = new JSONArray();
            JSONArray updated = new JSONArray();
            if (isNew) {
                for (int i = 0; i < list.length(); i++) updated.put(list.opt(i));
                updated.put(item);
            } else {
                if (index < 0 || index >= list.length()) {
                    failSave("保存订阅失败", "订阅列表已变化，请返回后重试。");
                    return;
                }
                for (int i = 0; i < list.length(); i++) {
                    updated.put(i == index ? item : list.opt(i));
                }
            }
            NoadModule.saveSubscriptions(this, updated, (savedJson, saveError) -> {
                if (isFinishing() || isDestroyed()) return;
                if (saveError == null && savedJson != null && savedJson.optBoolean("ok", false)) {
                    dismissProgress();
                    saving = false;
                    saveButton.setEnabled(true);
                    saveButton.setAlpha(1f);
                    setResult(RESULT_OK);
                    finish();
                } else {
                    String msg = saveError != null ? saveError
                            : (savedJson != null ? savedJson.optString("error", "保存订阅失败") : "保存订阅失败");
                    failSave("保存订阅失败", msg);
                }
            });
        });
    }

    private void confirmDelete() {
        if (saving || isNew) return;
        String name = text(nameEdit).trim();
        if (name.isEmpty()) name = "未命名规则集";
        IosDialog.showConfirm(this, "删除规则集？",
                "“" + name + "”将从订阅列表中移除，并立即从已挂载的 Hosts 规则中删除对应域名。",
                "删除", "取消", true, this::deleteSubscription);
    }

    private void deleteSubscription() {
        if (saving || isNew || index < 0) return;
        beginSave("正在删除并同步 Hosts…");
        NoadModule.fetchSubscriptions((json, error) -> {
            if (isFinishing() || isDestroyed()) return;
            if (error != null || json == null || !json.optBoolean("ok", false)) {
                String msg = error != null ? error
                        : (json != null ? json.optString("error", "读取订阅失败") : "读取订阅失败");
                failSave("删除订阅失败", msg);
                return;
            }
            JSONArray list = json.optJSONArray("subscriptions");
            if (list == null || index < 0 || index >= list.length()) {
                failSave("删除订阅失败", "订阅列表已变化，请返回后重试。");
                return;
            }
            JSONArray updated = new JSONArray();
            for (int i = 0; i < list.length(); i++) {
                if (i != index) updated.put(list.opt(i));
            }
            NoadModule.saveSubscriptions(this, updated, (savedJson, saveError) -> {
                if (isFinishing() || isDestroyed()) return;
                if (saveError == null && savedJson != null && savedJson.optBoolean("ok", false)) {
                    dismissProgress();
                    saving = false;
                    setResult(RESULT_OK);
                    finish();
                } else {
                    String msg = saveError != null ? saveError
                            : (savedJson != null ? savedJson.optString("error", "删除订阅失败") : "删除订阅失败");
                    failSave("删除订阅失败", msg);
                }
            });
        });
    }

    private void beginSave(String message) {
        saving = true;
        saveButton.setEnabled(false);
        saveButton.setAlpha(0.35f);
        dismissProgress();
        activeProgress = IosDialog.showProgress(this, message);
    }

    private void failSave(String title, String message) {
        dismissProgress();
        saving = false;
        saveButton.setEnabled(true);
        saveButton.setAlpha(1f);
        IosDialog.showAlert(this, title, message, "好", null);
    }

    private static String shorten(String s, int max) {
        if (s == null) return "";
        s = s.replace('\n', ' ');
        if (s.length() <= max) return s;
        return s.substring(0, Math.max(0, max - 1)) + "…";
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

    @Override
    public void onBackPressed() {
        if (saving) return;
        if (isDirty()) {
            IosDialog.showConfirm(this, "放弃更改？", "尚未保存的规则集修改将丢失。",
                    "放弃", "继续编辑", true, this::finish);
        } else {
            super.onBackPressed();
        }
    }
}
