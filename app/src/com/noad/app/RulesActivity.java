package com.noad.app;

import android.app.Activity;
import android.app.Dialog;
import android.graphics.Typeface;
import android.os.Bundle;
import android.text.InputType;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.inputmethod.EditorInfo;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import org.json.JSONObject;

/** Editors for custom hosts and allowlist rules. */
public class RulesActivity extends Activity {
    private EditText customHostsEdit;
    private EditText allowlistEdit;
    private TextView saveButton;

    private boolean loaded;
    private boolean saving;
    private boolean loading;

    private String initialCustom = "";
    private String initialAllow = "";

    private Dialog activeProgress;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        Ui.applySystemBars(this);
        buildUi();
        loadRules();
    }

    @Override
    protected void onDestroy() {
        dismissProgress();
        super.onDestroy();
    }

    private void buildUi() {
        LinearLayout outer = new LinearLayout(this);
        outer.setOrientation(LinearLayout.VERTICAL);
        outer.setBackgroundColor(Ui.color(this, R.color.bg));

        LinearLayout topBar = Ui.topBar(this, "Hosts 规则", true);
        saveButton = Ui.textButton(this, "保存", v -> save());
        saveButton.setEnabled(false);
        saveButton.setAlpha(0.38f);
        topBar.addView(saveButton);
        outer.addView(topBar);

        ScrollView scroll = new ScrollView(this);
        scroll.setFillViewport(true);
        scroll.setClipToPadding(false);
        scroll.setOverScrollMode(View.OVER_SCROLL_NEVER);
        scroll.setLayoutParams(new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f));
        LinearLayout content = new LinearLayout(this);
        content.setOrientation(LinearLayout.VERTICAL);
        content.setPadding(Ui.dp(this, 16), Ui.dp(this, 0), Ui.dp(this, 16), Ui.dp(this, 34));
        scroll.addView(content, new ScrollView.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));

        LinearLayout noteCard = new LinearLayout(this);
        noteCard.setOrientation(LinearLayout.VERTICAL);
        noteCard.setBackground(Ui.rounded(this, Ui.color(this, R.color.surface_container), 20));
        noteCard.setPadding(Ui.dp(this, 16), Ui.dp(this, 14), Ui.dp(this, 16), Ui.dp(this, 14));
        TextView note = Ui.text(this,
                "修改后会立即重建 Hosts 并热重载过滤服务。白名单优先于所有拦截；每个输入框每行一条规则，以 # 开头的内容会被忽略。",
                13f, R.color.secondary, Ui.regular(this));
        note.setLineSpacing(Ui.dp(this, 2f), 1f);
        noteCard.addView(note);
        LinearLayout.LayoutParams nlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        nlp.topMargin = Ui.dp(this, 8);
        content.addView(noteCard, nlp);

        customHostsEdit = addEditor(content, "自定义 Hosts",
                "每行一个域名、0.0.0.0 域名或 ||域名^，会与基础规则和远程规则合并去重。",
                "例如：0.0.0.0 ads.example.com");
        allowlistEdit = addEditor(content, "域名白名单",
                "这里的域名及其所有子域名会在 Hosts 与 DNS 过滤中放行。",
                "例如：example.com");

        outer.addView(scroll);
        setContentView(outer);
    }

    private EditText addEditor(LinearLayout parent, String title,
                               String description, String hint) {
        LinearLayout card = Ui.card(this);
        card.setPadding(Ui.dp(this, 18), Ui.dp(this, 18), Ui.dp(this, 18), Ui.dp(this, 18));
        LinearLayout.LayoutParams clp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        clp.topMargin = Ui.dp(this, 14);

        EditText edit = new EditText(this);
        edit.setTextSize(13.5f);
        edit.setTypeface(Typeface.MONOSPACE);
        edit.setLineSpacing(Ui.dp(this, 2f), 1f);
        edit.setTextColor(Ui.color(this, R.color.label));
        edit.setHintTextColor(Ui.color(this, R.color.tertiary));
        edit.setHint(hint);
        edit.setBackground(Ui.fieldBackground(this));
        edit.setGravity(Gravity.TOP | Gravity.START);
        edit.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_MULTI_LINE
                | InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS);
        edit.setImeOptions(EditorInfo.IME_FLAG_NO_EXTRACT_UI);
        edit.setHorizontallyScrolling(false);
        edit.setVerticalScrollBarEnabled(true);
        edit.setOverScrollMode(View.OVER_SCROLL_IF_CONTENT_SCROLLS);
        edit.setPadding(Ui.dp(this, 14), Ui.dp(this, 12), Ui.dp(this, 14), Ui.dp(this, 12));
        edit.setEnabled(false);

        TextView heading = Ui.text(this, title, 16f, R.color.label, Ui.semibold(this));
        card.addView(heading);

        TextView desc = Ui.text(this, description, 13f, R.color.secondary, Ui.regular(this));
        desc.setLineSpacing(Ui.dp(this, 1.8f), 1f);
        LinearLayout.LayoutParams dlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        dlp.topMargin = Ui.dp(this, 6);
        card.addView(desc, dlp);

        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, Ui.dp(this, 156));
        lp.topMargin = Ui.dp(this, 12);
        card.addView(edit, lp);
        parent.addView(card, clp);
        return edit;
    }

    private void loadRules() {
        loading = true;
        dismissProgress();
        activeProgress = MaterialDialog.showProgress(this, "正在读取规则…");
        NoadModule.fetchRules((json, error) -> {
            if (isFinishing() || isDestroyed()) return;
            dismissProgress();
            loading = false;
            if (error != null || json == null) {
                MaterialDialog.showAlert(this, "读取规则失败", error == null ? "未知错误" : error, "好", this::finish);
                return;
            }
            initialCustom = json.optString("custom_hosts", "");
            initialAllow = json.optString("allowlist", "");
            customHostsEdit.setText(initialCustom);
            allowlistEdit.setText(initialAllow);
            setEditorsEnabled(true);
            loaded = true;
            saveButton.setEnabled(true);
            saveButton.setAlpha(1f);
        });
    }

    private void setEditorsEnabled(boolean enabled) {
        customHostsEdit.setEnabled(enabled);
        allowlistEdit.setEnabled(enabled);
    }

    private boolean isDirty() {
        if (!loaded) return false;
        return !text(customHostsEdit).equals(initialCustom)
                || !text(allowlistEdit).equals(initialAllow);
    }

    private static String text(EditText edit) {
        return edit.getText() == null ? "" : edit.getText().toString();
    }

    private void confirmDiscard() {
        if (saving || loading) return;
        if (!isDirty()) {
            finish();
            return;
        }
        MaterialDialog.showConfirm(this, "放弃更改？", "尚未保存的规则修改将丢失。", "放弃", "继续编辑", true, this::finish);
    }

    private void save() {
        if (saving || loading || !loaded) return;
        saving = true;
        saveButton.setEnabled(false);
        saveButton.setAlpha(0.35f);
        dismissProgress();
        activeProgress = MaterialDialog.showProgress(this, "正在应用规则…");
        NoadModule.saveRules(this, text(customHostsEdit), text(allowlistEdit),
                (json, error) -> {
                    if (isFinishing() || isDestroyed()) return;
                    dismissProgress();
                    saving = false;
                    if (error == null && json != null && json.optBoolean("ok", false)) {
                        String message = "已保存：自定义 Hosts " + json.optInt("custom_hosts", 0)
                                + " 条，白名单 " + json.optInt("allowlist", 0) + " 个。"
                                + "\n\n后台将在数秒内重新加载规则。";
                        saveButton.setEnabled(true);
                        saveButton.setAlpha(1f);
                        MaterialDialog.showAlert(this, "规则已保存", message, "好", this::finish);
                    } else {
                        saveButton.setEnabled(true);
                        saveButton.setAlpha(1f);
                        String msg = error != null ? error
                                : (json != null ? json.optString("error", "未知错误") : "未知错误");
                        MaterialDialog.showAlert(this, "保存失败", msg, "好", null);
                    }
                });
    }

    @Override
    public void onBackPressed() {
        if (saving || loading) return;
        if (isDirty()) {
            MaterialDialog.showConfirm(this, "放弃更改？", "尚未保存的规则修改将丢失。", "放弃", "继续编辑", true, this::finish);
        } else {
            super.onBackPressed();
        }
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
}
