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
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import org.json.JSONObject;

/** Editors for custom hosts, allowlist, HTTPS URL rules and MITM bypass domains. */
public class RulesActivity extends Activity {
    private EditText customHostsEdit;
    private EditText allowlistEdit;
    private EditText urlRulesEdit;
    private EditText bypassEdit;
    private TextView saveButton;

    private boolean loaded;
    private boolean saving;
    private boolean loading;

    private String initialCustom = "";
    private String initialAllow = "";
    private String initialUrl = "";
    private String initialBypass = "";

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
        FrameLayout.LayoutParams blp = new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT,
                Gravity.START | Gravity.CENTER_VERTICAL);
        topBar.addView(back, blp);

        TextView title = Ui.text(this, "规则管理", 17f, R.color.label, Ui.semibold(this));
        title.setGravity(Gravity.CENTER);
        FrameLayout.LayoutParams tlp = new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT,
                Gravity.CENTER);
        topBar.addView(title, tlp);

        saveButton = Ui.text(this, "保存", 17f, R.color.blue, Ui.semibold(this));
        saveButton.setGravity(Gravity.CENTER);
        saveButton.setPadding(Ui.dp(this, 10), Ui.dp(this, 8), Ui.dp(this, 4), Ui.dp(this, 8));
        saveButton.setClickable(true);
        saveButton.setFocusable(true);
        saveButton.setForeground(Ui.ripple(this, Ui.color(this, R.color.pressed)));
        saveButton.setOnClickListener(v -> save());
        saveButton.setEnabled(false);
        saveButton.setAlpha(0.35f);
        FrameLayout.LayoutParams slp = new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT,
                Gravity.END | Gravity.CENTER_VERTICAL);
        topBar.addView(saveButton, slp);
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

        TextView note = Ui.text(this,
                "修改后会立即重建 Hosts 并热重载过滤服务。白名单优先于所有拦截；每个输入框每行一条规则，以 # 开头的内容会被忽略。",
                12.5f, R.color.secondary, Ui.regular(this));
        note.setLineSpacing(Ui.dp(this, 2f), 1f);
        LinearLayout.LayoutParams nlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        nlp.topMargin = Ui.dp(this, 16);
        nlp.bottomMargin = Ui.dp(this, 2);
        content.addView(note, nlp);

        customHostsEdit = addEditor(content, "自定义 Hosts",
                "每行一个域名、0.0.0.0 域名或 ||域名^，会与基础规则和远程规则合并去重。",
                "例如：0.0.0.0 ads.example.com");
        allowlistEdit = addEditor(content, "域名白名单",
                "这里的域名及其所有子域名会在 Hosts、DNS 和 HTTPS 过滤中放行。",
                "例如：example.com");
        urlRulesEdit = addEditor(content, "HTTPS URL 规则",
                "仅在“解密过滤”模式下生效。格式为 域名/路径模式，* 匹配任意字符；\n也可使用 ||example.com/ads^（末尾 ^ 视为前缀通配）。",
                "例如：example.com/ads/*");
        bypassEdit = addEditor(content, "HTTPS 解密绕过",
                "这些域名在“解密过滤”模式下直接透明转发，不进行 TLS 解密。\n它们仍会经过 SNI 域名拦截；适合证书固定的账号、支付、通讯类服务。",
                "例如：accounts.google.com");

        outer.addView(scroll);
        setContentView(outer);
    }

    private EditText addEditor(LinearLayout parent, String title, String description, String hint) {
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

        LinearLayout card = Ui.card(this);
        card.setBackground(Ui.rounded(this, Ui.color(this, R.color.card), 14));
        LinearLayout.LayoutParams clp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        clp.topMargin = Ui.dp(this, 8);
        card.setLayoutParams(clp);

        EditText edit = new EditText(this);
        edit.setTextSize(13f);
        edit.setTypeface(Typeface.MONOSPACE);
        edit.setTextColor(Ui.color(this, R.color.label));
        edit.setHintTextColor(Ui.color(this, R.color.tertiary));
        edit.setHint(hint);
        edit.setBackground(null);
        edit.setGravity(Gravity.TOP | Gravity.START);
        edit.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_MULTI_LINE
                | InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS);
        edit.setImeOptions(EditorInfo.IME_FLAG_NO_EXTRACT_UI);
        edit.setHorizontallyScrolling(false);
        edit.setVerticalScrollBarEnabled(true);
        edit.setOverScrollMode(View.OVER_SCROLL_IF_CONTENT_SCROLLS);
        edit.setPadding(Ui.dp(this, 14), Ui.dp(this, 12), Ui.dp(this, 14), Ui.dp(this, 12));
        edit.setEnabled(false);
        card.addView(edit, new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, Ui.dp(this, 148)));
        parent.addView(card);
        return edit;
    }

    private void loadRules() {
        loading = true;
        dismissProgress();
        activeProgress = IosDialog.showProgress(this, "正在读取规则…");
        NoadModule.fetchRules((json, error) -> {
            if (isFinishing() || isDestroyed()) return;
            dismissProgress();
            loading = false;
            if (error != null || json == null) {
                IosDialog.showAlert(this, "读取规则失败", error == null ? "未知错误" : error, "好", this::finish);
                return;
            }
            initialCustom = json.optString("custom_hosts", "");
            initialAllow = json.optString("allowlist", "");
            initialUrl = json.optString("url_rules", "");
            initialBypass = json.optString("bypass", "");
            customHostsEdit.setText(initialCustom);
            allowlistEdit.setText(initialAllow);
            urlRulesEdit.setText(initialUrl);
            bypassEdit.setText(initialBypass);
            setEditorsEnabled(true);
            loaded = true;
            saveButton.setEnabled(true);
            saveButton.setAlpha(1f);
        });
    }

    private void setEditorsEnabled(boolean enabled) {
        customHostsEdit.setEnabled(enabled);
        allowlistEdit.setEnabled(enabled);
        urlRulesEdit.setEnabled(enabled);
        bypassEdit.setEnabled(enabled);
    }

    private boolean isDirty() {
        if (!loaded) return false;
        return !text(customHostsEdit).equals(initialCustom)
                || !text(allowlistEdit).equals(initialAllow)
                || !text(urlRulesEdit).equals(initialUrl)
                || !text(bypassEdit).equals(initialBypass);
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
        IosDialog.showConfirm(this, "放弃更改？", "尚未保存的规则修改将丢失。", "放弃", "继续编辑", true, this::finish);
    }

    private void save() {
        if (saving || loading || !loaded) return;
        saving = true;
        saveButton.setEnabled(false);
        saveButton.setAlpha(0.35f);
        dismissProgress();
        activeProgress = IosDialog.showProgress(this, "正在应用规则…");
        NoadModule.saveRules(this, text(customHostsEdit), text(allowlistEdit),
                text(urlRulesEdit), text(bypassEdit), (json, error) -> {
                    if (isFinishing() || isDestroyed()) return;
                    dismissProgress();
                    saving = false;
                    if (error == null && json != null && json.optBoolean("ok", false)) {
                        String message = "已保存：自定义 Hosts " + json.optInt("custom_hosts", 0)
                                + " 条，白名单 " + json.optInt("allowlist", 0)
                                + " 个，URL 规则 " + json.optInt("url_rules", 0)
                                + " 条，绕过域名 " + json.optInt("bypass", 0)
                                + " 个。\n\n后台将在数秒内重新加载规则。";
                        saveButton.setEnabled(true);
                        saveButton.setAlpha(1f);
                        IosDialog.showAlert(this, "规则已保存", message, "好", this::finish);
                    } else {
                        saveButton.setEnabled(true);
                        saveButton.setAlpha(1f);
                        String msg = error != null ? error
                                : (json != null ? json.optString("error", "未知错误") : "未知错误");
                        IosDialog.showAlert(this, "保存失败", msg, "好", null);
                    }
                });
    }

    @Override
    public void onBackPressed() {
        if (saving || loading) return;
        if (isDirty()) {
            IosDialog.showConfirm(this, "放弃更改？", "尚未保存的规则修改将丢失。", "放弃", "继续编辑", true, this::finish);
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
