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
import android.widget.Toast;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;
import java.util.Locale;

/** Adds, edits or deletes one external hosts rule-set subscription. */
public class SubscriptionEditActivity extends Activity {
    private static final int MAX_SUBSCRIPTIONS = 64;

    private EditText nameEdit;
    private EditText urlsEdit;
    private MaterialSwitch allowSwitch;
    private MaterialSwitch enabledSwitch;
    private TextView saveButton;
    private ScrollView scrollView;
    private ImageView presetChevron;
    private LinearLayout presetList;
    private boolean presetMenuExpanded;

    private Dialog activeProgress;
    private int index = -1;
    private boolean isNew = true;
    private boolean saving;
    private boolean loaded;
    private boolean initError;
    private String initErrorMessage = "";

    private String initialName = "";
    private String initialUrls = "";
    private String initialCategory = SubscriptionCategories.BLOCK;
    private boolean initialEnabled = true;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        Ui.applySystemBars(this);
        readExtras();
        buildUi();
        if (initError) {
            MaterialDialog.showAlert(this, "读取规则集失败",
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
                initialCategory = SubscriptionCategories.normalize(item.optString("category", ""));
                initialEnabled = item.optBoolean("enabled", true);
                isNew = false;
            } catch (Exception e) {
                initError = true;
                initErrorMessage = "无法读取规则集：" + e.getMessage();
            }
        } else {
            initialCategory = SubscriptionCategories.normalize(getIntent().getStringExtra("category"));
        }
    }

    private void buildUi() {
        LinearLayout outer = new LinearLayout(this);
        outer.setOrientation(LinearLayout.VERTICAL);
        outer.setBackgroundColor(Ui.color(this, R.color.bg));

        LinearLayout topBar = Ui.topBar(this, isNew ? "添加规则集" : "编辑规则集", true);
        saveButton = Ui.textButton(this, "保存", v -> saveSubscription());
        saveButton.setEnabled(!initError);
        saveButton.setAlpha(initError ? 0.38f : 1f);
        topBar.addView(saveButton);
        outer.addView(topBar);

        scrollView = new ScrollView(this);
        scrollView.setFillViewport(true);
        scrollView.setClipToPadding(false);
        scrollView.setOverScrollMode(View.OVER_SCROLL_NEVER);
        scrollView.setLayoutParams(new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f));
        LinearLayout content = new LinearLayout(this);
        content.setOrientation(LinearLayout.VERTICAL);
        content.setPadding(Ui.dp(this, 16), Ui.dp(this, 0), Ui.dp(this, 16), Ui.dp(this, 34));
        scrollView.addView(content, new ScrollView.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));

        addFieldHeader(content, "名称", "显示在订阅列表中。留空时后台会根据订阅地址自动命名。");
        nameEdit = createNameEditor();
        nameEdit.setText(initialName);
        nameEdit.setSelection(nameEdit.getText().length());
        LinearLayout.LayoutParams nlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        nlp.topMargin = Ui.dp(this, 10);
        content.addView(nameEdit, nlp);

        addFieldHeader(content, "订阅地址",
                "每行一个 http/https 地址；同一规则集的镜像地址也可以用 | 分隔。更新时按顺序尝试，任意一个成功即可。");
        urlsEdit = createUrlsEditor();
        urlsEdit.setText(initialUrls);
        urlsEdit.setSelection(urlsEdit.getText().length());
        LinearLayout.LayoutParams ulp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, Ui.dp(this, 156));
        ulp.topMargin = Ui.dp(this, 10);
        content.addView(urlsEdit, ulp);

        addFieldHeader(content, "规则类型",
                "拦截规则用于屏蔽匹配域名；放行规则优先级更高，用于解除误拦截。两类规则分别缓存、分别导入。");
        LinearLayout categoryCard = Ui.card(this);
        LinearLayout.LayoutParams cclp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        cclp.topMargin = Ui.dp(this, 10);
        categoryCard.setLayoutParams(cclp);
        allowSwitch = new MaterialSwitch(this);
        allowSwitch.setChecked(SubscriptionCategories.ALLOW.equals(initialCategory), false);
        allowSwitch.setContentDescription("作为放行规则（白名单）");
        View categoryRow = Ui.row(this, 0, 0, "放行规则（白名单）",
                "关闭为拦截规则（黑名单）；开启为放行规则，放行规则优先级更高。",
                allowSwitch, false, true,
                v -> allowSwitch.setChecked(!allowSwitch.isChecked(), true));
        Ui.addRow(categoryCard, categoryRow, true);
        content.addView(categoryCard);

        LinearLayout statusCard = Ui.card(this);
        LinearLayout.LayoutParams sclp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        sclp.topMargin = Ui.dp(this, 20);
        statusCard.setLayoutParams(sclp);
        enabledSwitch = new MaterialSwitch(this);
        enabledSwitch.setChecked(initialEnabled, false);
        enabledSwitch.setContentDescription("启用规则集开关");
        View statusRow = Ui.row(this, 0, 0, "启用规则集",
                "停用后立即从规则中移除，本地缓存会保留",
                enabledSwitch, false, true,
                v -> enabledSwitch.setChecked(!enabledSwitch.isChecked(), true));
        Ui.addRow(statusCard, statusRow, true);
        content.addView(statusCard);

        if (isNew) {
            addRecommendedMenu(content);
        }

        if (!isNew) {
            LinearLayout deleteCard = Ui.card(this);
            LinearLayout.LayoutParams dclp = new LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
            dclp.topMargin = Ui.dp(this, 20);
            deleteCard.setLayoutParams(dclp);
            deleteCard.setBackground(null);
            TextView deleteButton = Ui.text(this, "删除规则集", 15f, R.color.red, Ui.medium(this));
            deleteButton.setGravity(Gravity.CENTER);
            deleteButton.setMinHeight(Ui.dp(this, 48));
            deleteButton.setPadding(Ui.dp(this, 16), Ui.dp(this, 12), Ui.dp(this, 16), Ui.dp(this, 12));
            deleteButton.setBackground(Ui.rounded(this, Ui.color(this, R.color.error_container), 24));
            deleteButton.setClickable(true);
            deleteButton.setFocusable(true);
            deleteButton.setForeground(Ui.ripple(this, Ui.color(this, R.color.pressed)));
            deleteButton.setOnClickListener(v -> confirmDelete());
            LinearLayout.LayoutParams dbp = new LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
            dbp.leftMargin = Ui.dp(this, 16);
            dbp.rightMargin = Ui.dp(this, 16);
            dbp.topMargin = Ui.dp(this, 10);
            dbp.bottomMargin = Ui.dp(this, 10);
            deleteCard.addView(deleteButton, dbp);
            content.addView(deleteCard);
        }

        TextView footer = Ui.text(this,
                "删除或停用后，规则会立即重新生效；新增或更换地址后，请点击「立即更新全部规则」下载规则。",
                12f, R.color.tertiary, Ui.regular(this));
        footer.setGravity(Gravity.CENTER);
        footer.setLineSpacing(Ui.dp(this, 2f), 1f);
        LinearLayout.LayoutParams flp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        flp.topMargin = Ui.dp(this, 22);
        content.addView(footer, flp);

        outer.addView(scrollView);
        setContentView(outer);
        loaded = true;
    }

    private void addRecommendedMenu(LinearLayout content) {
        LinearLayout card = Ui.card(this);
        LinearLayout.LayoutParams cardLp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        cardLp.topMargin = Ui.dp(this, 20);
        card.setLayoutParams(cardLp);

        presetChevron = Ui.iconView(this, R.drawable.ic_chevron_right,
                Ui.color(this, R.color.tertiary), 20);
        View header = Ui.row(this, R.drawable.ic_download, R.color.green,
                "推荐规则集", "点击展开常用拦截 / 放行规则集",
                presetChevron, false, true, v -> togglePresetMenu());
        Ui.addRow(card, header, true);

        presetList = new LinearLayout(this);
        presetList.setOrientation(LinearLayout.VERTICAL);
        presetList.setVisibility(View.GONE);

        String[] categories = new String[]{SubscriptionCategories.BLOCK, SubscriptionCategories.ALLOW};
        for (String category : categories) {
            RulesetPresets.Preset[] presets = RulesetPresets.forCategory(category);
            if (presets.length == 0) continue;
            TextView heading = Ui.text(this, SubscriptionCategories.label(category),
                    12.5f, R.color.secondary, Ui.medium(this));
            heading.setPadding(Ui.dp(this, 16), Ui.dp(this, 12), Ui.dp(this, 16), Ui.dp(this, 6));
            presetList.addView(heading);
            for (final RulesetPresets.Preset preset : presets) {
                TextView action = Ui.text(this, "使用", 14f, R.color.blue, Ui.semibold(this));
                action.setGravity(Gravity.CENTER);
                action.setMinWidth(Ui.dp(this, 48));
                action.setMinHeight(Ui.dp(this, 40));
                action.setPadding(Ui.dp(this, 8), Ui.dp(this, 6), Ui.dp(this, 4), Ui.dp(this, 6));
                int iconColor = SubscriptionCategories.ALLOW.equals(category)
                        ? R.color.green : R.color.orange;
                View row = Ui.row(this, R.drawable.ic_download, iconColor,
                        preset.name, preset.description, action, false, true,
                        v -> usePreset(preset));
                Ui.addRow(presetList, row, presetList.getChildCount() == 0);
            }
        }
        card.addView(presetList);
        content.addView(card);
    }

    private void togglePresetMenu() {
        if (presetList == null) return;
        presetMenuExpanded = !presetMenuExpanded;
        presetList.setVisibility(presetMenuExpanded ? View.VISIBLE : View.GONE);
        if (presetChevron != null) {
            presetChevron.animate().rotation(presetMenuExpanded ? 90f : 0f).setDuration(160).start();
        }
    }

    private void usePreset(final RulesetPresets.Preset preset) {
        if (preset == null || saving) return;
        String currentName = text(nameEdit).trim();
        String currentUrls = text(urlsEdit).trim();
        if (!currentName.isEmpty() || !currentUrls.isEmpty()) {
            MaterialDialog.showConfirm(this, "使用推荐规则集？",
                    "将用“" + preset.name + "”替换当前填写的名称和订阅地址。",
                    "替换", "取消", false, () -> fillPreset(preset));
            return;
        }
        fillPreset(preset);
    }

    private void fillPreset(RulesetPresets.Preset preset) {
        if (preset == null) return;
        StringBuilder urls = new StringBuilder();
        for (int i = 0; i < preset.urls.length; i++) {
            if (i > 0) urls.append('\n');
            urls.append(preset.urls[i]);
        }
        nameEdit.setText(preset.name);
        urlsEdit.setText(urls.toString());
        allowSwitch.setChecked(SubscriptionCategories.ALLOW.equals(preset.category), true);
        enabledSwitch.setChecked(true, true);
        togglePresetMenu();
        if (scrollView != null) {
            scrollView.post(() -> scrollView.smoothScrollTo(0, 0));
        }
        Toast.makeText(this, "已填充推荐规则集，请检查后保存", Toast.LENGTH_SHORT).show();
    }

    private void addFieldHeader(LinearLayout parent, String title, String description) {
        TextView heading = Ui.text(this, title, 15f, R.color.label, Ui.medium(this));
        LinearLayout.LayoutParams hlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        hlp.topMargin = Ui.dp(this, 22);
        hlp.leftMargin = Ui.dp(this, 2);
        parent.addView(heading, hlp);

        TextView desc = Ui.text(this, description, 13f, R.color.secondary, Ui.regular(this));
        desc.setLineSpacing(Ui.dp(this, 1.5f), 1f);
        LinearLayout.LayoutParams dlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        dlp.topMargin = Ui.dp(this, 5);
        dlp.leftMargin = Ui.dp(this, 2);
        dlp.rightMargin = Ui.dp(this, 2);
        parent.addView(desc, dlp);
    }

    private EditText createNameEditor() {
        EditText edit = new EditText(this);
        edit.setTextSize(16f);
        edit.setTextColor(Ui.color(this, R.color.label));
        edit.setHintTextColor(Ui.color(this, R.color.tertiary));
        edit.setHint("例如：AdAway");
        edit.setBackground(Ui.fieldBackground(this));
        edit.setPadding(Ui.dp(this, 14), Ui.dp(this, 12), Ui.dp(this, 14), Ui.dp(this, 12));
        edit.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS);
        edit.setSingleLine(true);
        edit.setMaxLines(1);
        return edit;
    }

    private EditText createUrlsEditor() {
        EditText edit = new EditText(this);
        edit.setTextSize(13.5f);
        edit.setTypeface(Typeface.MONOSPACE);
        edit.setTextColor(Ui.color(this, R.color.label));
        edit.setHintTextColor(Ui.color(this, R.color.tertiary));
        edit.setHint("https://adaway.org/hosts.txt");
        edit.setBackground(Ui.fieldBackground(this));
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
        boolean initialAllow = SubscriptionCategories.ALLOW.equals(initialCategory);
        return !text(nameEdit).equals(initialName)
                || !text(urlsEdit).equals(initialUrls)
                || allowSwitch.isChecked() != initialAllow
                || enabledSwitch.isChecked() != initialEnabled;
    }

    private void confirmDiscard() {
        if (saving) return;
        if (!isDirty()) {
            finish();
            return;
        }
        MaterialDialog.showConfirm(this, "放弃更改？", "尚未保存的规则集修改将丢失。",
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
            MaterialDialog.showAlert(this, "无法保存", "请至少填写一个订阅地址。", "好", null);
            return;
        }
        if (name.codePointCount(0, name.length()) > 80) {
            MaterialDialog.showAlert(this, "无法保存", "规则集名称最多 80 个字符。", "好", null);
            return;
        }
        if (urls.size() > 16) {
            MaterialDialog.showAlert(this, "无法保存", "一个规则集最多支持 16 个订阅地址。", "好", null);
            return;
        }
        for (String u : urls) {
            String lower = u.toLowerCase(Locale.ROOT);
            if (!lower.startsWith("http://") && !lower.startsWith("https://")) {
                MaterialDialog.showAlert(this, "无法保存",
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
            item.put("category", allowSwitch.isChecked()
                    ? SubscriptionCategories.ALLOW : SubscriptionCategories.BLOCK);
            item.put("enabled", enabledSwitch.isChecked());
        } catch (Exception e) {
            MaterialDialog.showAlert(this, "无法保存", "构建订阅数据失败：" + e.getMessage(), "好", null);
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
            if (isNew && list.length() >= MAX_SUBSCRIPTIONS) {
                failSave("无法保存规则集",
                        "最多只能保存 " + MAX_SUBSCRIPTIONS + " 个规则集，请先删除不用的规则集。");
                return;
            }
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
        MaterialDialog.showConfirm(this, "删除规则集？",
                "“" + name + "”将从订阅列表中移除，并立即重新生成已挂载的规则。",
                "删除", "取消", true, this::deleteSubscription);
    }

    private void deleteSubscription() {
        if (saving || isNew || index < 0) return;
        beginSave("正在删除并同步规则…");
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
        activeProgress = MaterialDialog.showProgress(this, message);
    }

    private void failSave(String title, String message) {
        dismissProgress();
        saving = false;
        saveButton.setEnabled(true);
        saveButton.setAlpha(1f);
        MaterialDialog.showAlert(this, title, message, "好", null);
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
            MaterialDialog.showConfirm(this, "放弃更改？", "尚未保存的规则集修改将丢失。",
                    "放弃", "继续编辑", true, this::finish);
        } else {
            super.onBackPressed();
        }
    }
}
