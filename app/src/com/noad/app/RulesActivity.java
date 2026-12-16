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
    private String mode = "all";

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        Ui.applySystemBars(this);
        String requested = getIntent() == null ? null : getIntent().getStringExtra("mode");
        if ("hosts".equals(requested) || "https".equals(requested)) mode = requested;
        buildUi();
        loadRules();
    }

    @Override
    protected void onDestroy() {
        dismissProgress();
        super.onDestroy();
    }

    private void buildUi() {
        boolean hostsMode = "hosts".equals(mode);
        boolean httpsMode = "https".equals(mode);
        boolean showHosts = hostsMode || (!hostsMode && !httpsMode);
        boolean showHttps = httpsMode || (!hostsMode && !httpsMode);
        String titleText = hostsMode ? "Hosts 规则" : (httpsMode ? "HTTPS 规则" : "规则管理");

        LinearLayout outer = new LinearLayout(this);
        outer.setOrientation(LinearLayout.VERTICAL);
        outer.setBackgroundColor(Ui.color(this, R.color.bg));

        LinearLayout topBar = Ui.topBar(this, titleText, true);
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

        TextView note = Ui.text(this, hostsMode
                        ? "修改后会立即重建 Hosts 并热重载过滤服务。白名单优先于所有拦截；每个输入框每行一条规则，以 # 开头的内容会被忽略。"
                        : httpsMode
                        ? "HTTPS 规则仅在“解密过滤”模式下生效，并适用于所有被解密的 HTTPS 连接（原生支持 HTTP/2 与 HTTP/1.1）。每行一条规则，以 # 开头的内容会被忽略。"
                        : "修改后会立即重建 Hosts 并热重载过滤服务。白名单优先于所有拦截；每个输入框每行一条规则，以 # 开头的内容会被忽略。",
                13f, R.color.secondary, Ui.regular(this));
        note.setLineSpacing(Ui.dp(this, 2f), 1f);
        LinearLayout.LayoutParams nlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        nlp.topMargin = Ui.dp(this, 8);
        nlp.bottomMargin = Ui.dp(this, 2);
        content.addView(note, nlp);

        customHostsEdit = addEditor(content, showHosts, "自定义 Hosts",
                "每行一个域名、0.0.0.0 域名或 ||域名^，会与基础规则和远程规则合并去重。",
                "例如：0.0.0.0 ads.example.com");
        allowlistEdit = addEditor(content, showHosts, "域名白名单",
                "这里的域名及其所有子域名会在 Hosts、DNS 和 HTTPS 过滤中放行。",
                "例如：example.com");
        urlRulesEdit = addEditor(content, showHttps, "HTTPS URL 规则",
                "仅在“解密过滤”模式下生效。格式为 域名/路径模式，* 匹配任意字符；\n也可使用 ||example.com/ads^（末尾 ^ 视为前缀通配）。",
                "例如：example.com/ads/*");
        bypassEdit = addEditor(content, showHttps, "HTTPS 解密绕过",
                "这些域名在“解密过滤”模式下直接透明转发，不进行 TLS 解密。\n它们仍会经过 SNI 域名拦截；适合证书固定的账号、支付、通讯类服务。",
                "例如：accounts.google.com");

        outer.addView(scroll);
        setContentView(outer);
    }

    private EditText addEditor(LinearLayout parent, boolean show, String title,
                               String description, String hint) {
        EditText edit = new EditText(this);
        edit.setTextSize(13.5f);
        edit.setTypeface(Typeface.MONOSPACE);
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
        if (!show) {
            return edit;
        }

        TextView heading = Ui.text(this, title, 15f, R.color.label, Ui.medium(this));
        LinearLayout.LayoutParams hlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        hlp.topMargin = Ui.dp(this, 22);
        hlp.leftMargin = Ui.dp(this, 2);
        parent.addView(heading, hlp);

        TextView desc = Ui.text(this, description, 13f, R.color.secondary, Ui.regular(this));
        desc.setLineSpacing(Ui.dp(this, 1.8f), 1f);
        LinearLayout.LayoutParams dlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        dlp.topMargin = Ui.dp(this, 5);
        dlp.leftMargin = Ui.dp(this, 2);
        dlp.rightMargin = Ui.dp(this, 2);
        parent.addView(desc, dlp);

        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, Ui.dp(this, 156));
        lp.topMargin = Ui.dp(this, 10);
        parent.addView(edit, lp);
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
