package com.noad.app;

import android.app.Activity;
import android.app.Dialog;
import android.content.SharedPreferences;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.text.InputType;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.inputmethod.EditorInfo;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import android.widget.Toast;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URI;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * Text-only domain analysis via a user-configured OpenAI-compatible Chat
 * Completions endpoint. The API key is stored in app-private SharedPreferences
 * and is only sent to the configured endpoint when the user requests analysis.
 */
public class AiAnalyzeActivity extends Activity {
    static final String EXTRA_DOMAIN = "domain";

    private static final String PREFS = "ai_settings";
    private static final String KEY_ENDPOINT = "endpoint";
    private static final String KEY_MODEL = "model";
    private static final String KEY_API_KEY = "api_key";
    private static final int MAX_RESPONSE_BYTES = 2 * 1024 * 1024;
    private static final int MAX_ERROR_BYTES = 8 * 1024;
    private static final int CONNECT_TIMEOUT_MS = 15000;
    private static final int READ_TIMEOUT_MS = 60000;

    private static final String SYSTEM_PROMPT =
            "你是 NoAd 的广告与追踪域名分析助手。你只能根据域名命名、公开常识和常见广告/追踪/统计基础设施特征进行判断，"
                    + "不得编造无法确认的公司归属或恶意结论。"
                    + "如果域名看起来是普通网站，建议放行；无法确定时建议 unknown。\n"
                    + "只返回一个合法 JSON 对象，不要使用 Markdown 代码块，字段如下：\n"
                    + "{\"suggestion\":\"block|allow|unknown\",\"confidence\":0到100的整数,"
                    + "\"category\":\"广告|追踪|统计|恶意|普通|未知\",\"reason\":\"不超过120字的中文理由\"}";

    private EditText endpointEdit;
    private EditText modelEdit;
    private EditText apiKeyEdit;
    private EditText domainEdit;
    private ScrollView scrollView;
    private LinearLayout resultCard;
    private TextView resultBadge;
    private TextView resultDomain;
    private TextView resultDetails;
    private TextView resultRaw;
    private TextView blockButton;
    private TextView allowButton;
    private TextView analyzeButton;
    private LinearLayout resultActions;

    private Dialog activeProgress;
    private ExecutorService executor;
    private final Handler mainHandler = new Handler(Looper.getMainLooper());
    private boolean analyzing;
    private boolean addingRule;
    private String lastDomain = "";
    private AiResult lastResult;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        Ui.applySystemBars(this);
        executor = Executors.newSingleThreadExecutor();
        buildUi();
        loadSettings();
        String prefill = getIntent() == null ? "" : getIntent().getStringExtra(EXTRA_DOMAIN);
        if (prefill != null && !prefill.trim().isEmpty()) {
            domainEdit.setText(prefill.trim());
            domainEdit.setSelection(domainEdit.getText().length());
        }
    }

    @Override
    protected void onDestroy() {
        mainHandler.removeCallbacksAndMessages(null);
        dismissProgress();
        if (executor != null) {
            executor.shutdownNow();
            executor = null;
        }
        super.onDestroy();
    }

    private void buildUi() {
        LinearLayout outer = new LinearLayout(this);
        outer.setOrientation(LinearLayout.VERTICAL);
        outer.setBackgroundColor(Ui.color(this, R.color.bg));

        LinearLayout topBar = Ui.topBar(this, "域名 AI 解析", true);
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

        LinearLayout introCard = new LinearLayout(this);
        introCard.setOrientation(LinearLayout.VERTICAL);
        introCard.setBackground(Ui.rounded(this, Ui.color(this, R.color.surface_container), 20));
        introCard.setPadding(Ui.dp(this, 16), Ui.dp(this, 14), Ui.dp(this, 16), Ui.dp(this, 14));
        TextView intro = Ui.text(this,
                "使用你自己配置的 AI 模型 API 分析域名是否可能属于广告、追踪或统计基础设施。"
                        + "解析结果仅供参考，不会自动修改规则。",
                13f, R.color.secondary, Ui.regular(this));
        intro.setLineSpacing(Ui.dp(this, 2f), 1f);
        introCard.addView(intro);
        LinearLayout.LayoutParams ilp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        ilp.topMargin = Ui.dp(this, 14);
        content.addView(introCard, ilp);

        LinearLayout modelCard = addSectionCard(content, "AI 模型 API",
                "兼容 OpenAI Chat Completions 的接口（如 OpenAI、DeepSeek 等）。"
                        + "请填写完整的 /chat/completions 地址；仅支持 HTTPS。"
                        + "API Key 仅保存在本机应用私有存储中。");

        endpointEdit = createEditor(InputType.TYPE_CLASS_TEXT
                | InputType.TYPE_TEXT_VARIATION_URI | InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS,
                "https://api.openai.com/v1/chat/completions", false);
        addField(modelCard, "API 地址",
                "例如：https://api.openai.com/v1/chat/completions 或 https://api.deepseek.com/chat/completions",
                endpointEdit);

        modelEdit = createEditor(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS,
                "例如：gpt-4o-mini 或 deepseek-chat", false);
        addField(modelCard, "模型名称",
                "填写该 API 支持的模型名称，例如 gpt-4o-mini、deepseek-chat。", modelEdit);

        apiKeyEdit = createEditor(InputType.TYPE_CLASS_TEXT
                | InputType.TYPE_TEXT_VARIATION_PASSWORD | InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS,
                "例如：sk-...", true);
        addField(modelCard, "API Key",
                "按服务要求填写；使用 Bearer 方式发送。不需要认证的接口可以留空。", apiKeyEdit);

        TextView saveButton = Ui.filledButton(this, "保存 API 设置", v -> saveSettings());
        LinearLayout.LayoutParams slp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        slp.topMargin = Ui.dp(this, 16);
        modelCard.addView(saveButton, slp);

        LinearLayout domainCard = addSectionCard(content, "解析域名",
                "输入域名或完整 HTTPS URL；例如 example.com 或 https://example.com/ads.js。"
                        + "点击解析后，域名与提示内容会发送到上面的 AI API。");
        domainEdit = createEditor(InputType.TYPE_CLASS_TEXT
                | InputType.TYPE_TEXT_VARIATION_URI | InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS,
                "例如：example.com", false);
        domainEdit.setImeOptions(EditorInfo.IME_ACTION_GO);
        domainEdit.setOnEditorActionListener((v, actionId, event) -> {
            if (actionId == EditorInfo.IME_ACTION_GO || actionId == EditorInfo.IME_ACTION_DONE) {
                analyze();
                return true;
            }
            return false;
        });
        addField(domainCard, "域名或 HTTPS URL", null, domainEdit);

        analyzeButton = Ui.filledButton(this, "开始 AI 解析", v -> analyze());
        LinearLayout.LayoutParams alp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        alp.topMargin = Ui.dp(this, 16);
        domainCard.addView(analyzeButton, alp);

        buildResultCard(content);

        TextView privacy = Ui.text(this,
                "隐私提示：点击解析会把域名和提示内容发送到上述第三方 API；API Key 不会写入模块配置或日志。"
                        + "第三方服务的计费、数据保留和隐私政策由服务提供方决定。",
                12f, R.color.tertiary, Ui.regular(this));
        privacy.setLineSpacing(Ui.dp(this, 2f), 1f);
        LinearLayout.LayoutParams plp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        plp.topMargin = Ui.dp(this, 22);
        content.addView(privacy, plp);

        outer.addView(scrollView);
        setContentView(outer);
    }

    /** A rounded settings group with a 16sp title and helper text. */
    private LinearLayout addSectionCard(LinearLayout parent, String title, String description) {
        LinearLayout card = Ui.card(this);
        card.setPadding(Ui.dp(this, 18), Ui.dp(this, 18), Ui.dp(this, 18), Ui.dp(this, 18));
        LinearLayout.LayoutParams clp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        clp.topMargin = Ui.dp(this, 14);
        card.setLayoutParams(clp);

        TextView heading = Ui.text(this, title, 16f, R.color.label, Ui.semibold(this));
        card.addView(heading);
        TextView desc = Ui.text(this, description, 13f, R.color.secondary, Ui.regular(this));
        desc.setLineSpacing(Ui.dp(this, 2f), 1f);
        LinearLayout.LayoutParams dlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        dlp.topMargin = Ui.dp(this, 6);
        card.addView(desc, dlp);
        parent.addView(card);
        return card;
    }

    /** Appends one labelled input inside an existing settings card. */
    private void addField(LinearLayout card, String label, String description, EditText edit) {
        TextView heading = Ui.text(this, label, 13.5f, R.color.secondary, Ui.medium(this));
        LinearLayout.LayoutParams hlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        hlp.topMargin = Ui.dp(this, 18);
        card.addView(heading, hlp);
        if (description != null && !description.isEmpty()) {
            TextView hint = Ui.text(this, description, 12.5f, R.color.tertiary, Ui.regular(this));
            hint.setLineSpacing(Ui.dp(this, 1.5f), 1f);
            LinearLayout.LayoutParams dlp = new LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
            dlp.topMargin = Ui.dp(this, 3);
            card.addView(hint, dlp);
        }
        LinearLayout.LayoutParams elp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        elp.topMargin = Ui.dp(this, 8);
        card.addView(edit, elp);
    }

    private EditText createEditor(int inputType, String hint, boolean password) {
        EditText edit = new EditText(this);
        edit.setTextSize(15f);
        edit.setTextColor(Ui.color(this, R.color.label));
        edit.setHintTextColor(Ui.color(this, R.color.tertiary));
        edit.setHint(hint);
        edit.setBackground(Ui.fieldBackground(this));
        edit.setInputType(inputType);
        edit.setSingleLine(true);
        edit.setMaxLines(1);
        edit.setPadding(Ui.dp(this, 16), Ui.dp(this, 13), Ui.dp(this, 16), Ui.dp(this, 13));
        if (password) {
            edit.setImeOptions(EditorInfo.IME_ACTION_DONE);
        }
        return edit;
    }

    private void buildResultCard(LinearLayout content) {
        resultCard = Ui.card(this);
        resultCard.setVisibility(View.GONE);
        LinearLayout.LayoutParams cardLp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        cardLp.topMargin = Ui.dp(this, 14);
        resultCard.setLayoutParams(cardLp);

        LinearLayout inner = new LinearLayout(this);
        inner.setOrientation(LinearLayout.VERTICAL);
        inner.setPadding(Ui.dp(this, 18), Ui.dp(this, 18), Ui.dp(this, 18), Ui.dp(this, 18));

        TextView title = Ui.text(this, "AI 解析结果", 16f, R.color.label, Ui.semibold(this));
        inner.addView(title);

        LinearLayout head = new LinearLayout(this);
        head.setOrientation(LinearLayout.HORIZONTAL);
        head.setGravity(Gravity.CENTER_VERTICAL);
        LinearLayout.LayoutParams hlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        hlp.topMargin = Ui.dp(this, 12);
        inner.addView(head, hlp);

        resultBadge = Ui.text(this, "", 12.5f, R.color.label, Ui.medium(this));
        resultBadge.setPadding(Ui.dp(this, 10), Ui.dp(this, 5), Ui.dp(this, 10), Ui.dp(this, 5));
        head.addView(resultBadge);

        resultDomain = Ui.text(this, "", 14.5f, R.color.label, Ui.medium(this));
        LinearLayout.LayoutParams dlp = new LinearLayout.LayoutParams(0,
                ViewGroup.LayoutParams.WRAP_CONTENT, 1f);
        dlp.leftMargin = Ui.dp(this, 10);
        head.addView(resultDomain, dlp);

        resultDetails = Ui.text(this, "", 13.5f, R.color.secondary, Ui.regular(this));
        resultDetails.setLineSpacing(Ui.dp(this, 2.5f), 1f);
        LinearLayout.LayoutParams detlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        detlp.topMargin = Ui.dp(this, 12);
        inner.addView(resultDetails, detlp);

        resultRaw = Ui.text(this, "", 12.5f, R.color.secondary, Ui.regular(this));
        resultRaw.setLineSpacing(Ui.dp(this, 2f), 1f);
        resultRaw.setTextIsSelectable(true);
        resultRaw.setBackground(Ui.rounded(this, Ui.color(this, R.color.fill), 16));
        resultRaw.setPadding(Ui.dp(this, 12), Ui.dp(this, 10), Ui.dp(this, 12), Ui.dp(this, 10));
        LinearLayout.LayoutParams rlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        rlp.topMargin = Ui.dp(this, 12);
        inner.addView(resultRaw, rlp);

        resultActions = new LinearLayout(this);
        resultActions.setOrientation(LinearLayout.HORIZONTAL);
        LinearLayout.LayoutParams alay = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        alay.topMargin = Ui.dp(this, 16);
        inner.addView(resultActions, alay);

        blockButton = Ui.filledButton(this, "加入拦截规则", v -> addRule(false));
        LinearLayout.LayoutParams blp = new LinearLayout.LayoutParams(0,
                ViewGroup.LayoutParams.WRAP_CONTENT, 1f);
        blp.rightMargin = Ui.dp(this, 6);
        resultActions.addView(blockButton, blp);

        allowButton = Ui.filledButton(this, "加入放行规则", v -> addRule(true));
        LinearLayout.LayoutParams alp = new LinearLayout.LayoutParams(0,
                ViewGroup.LayoutParams.WRAP_CONTENT, 1f);
        alp.leftMargin = Ui.dp(this, 6);
        resultActions.addView(allowButton, alp);

        resultCard.addView(inner);
        content.addView(resultCard);
    }

    private void loadSettings() {
        SharedPreferences prefs = getSharedPreferences(PREFS, MODE_PRIVATE);
        endpointEdit.setText(prefs.getString(KEY_ENDPOINT, ""));
        modelEdit.setText(prefs.getString(KEY_MODEL, ""));
        apiKeyEdit.setText(prefs.getString(KEY_API_KEY, ""));
    }

    private static String text(EditText edit) {
        return edit == null || edit.getText() == null ? "" : edit.getText().toString().trim();
    }

    private String settingsError() {
        String endpoint = text(endpointEdit);
        if (endpoint.isEmpty()) return "请填写 AI API 地址。";
        if (!isHttpsUrl(endpoint)) return "AI API 地址必须是有效的 HTTPS 地址（需包含完整路径）。";
        if (text(modelEdit).isEmpty()) return "请填写模型名称。";
        return null;
    }

    private void persistSettings() {
        SharedPreferences.Editor editor = getSharedPreferences(PREFS, MODE_PRIVATE).edit();
        editor.putString(KEY_ENDPOINT, text(endpointEdit));
        editor.putString(KEY_MODEL, text(modelEdit));
        editor.putString(KEY_API_KEY, text(apiKeyEdit));
        editor.apply();
    }

    private void saveSettings() {
        String error = settingsError();
        if (error != null) {
            MaterialDialog.showAlert(this, "无法保存 API 设置", error, "好", null);
            return;
        }
        persistSettings();
        AppLog.i("ai", "AI API 设置已保存");
        Toast.makeText(this, "AI API 设置已保存", Toast.LENGTH_SHORT).show();
    }

    private static boolean isHttpsUrl(String value) {
        try {
            URL url = new URL(value);
            return "https".equalsIgnoreCase(url.getProtocol())
                    && url.getHost() != null && !url.getHost().isEmpty();
        } catch (Exception e) {
            return false;
        }
    }

    private void analyze() {
        if (analyzing) return;
        String domain = normalizeDomainInput(text(domainEdit));
        if (domain == null) {
            MaterialDialog.showAlert(this, "域名无效",
                    "请输入有效域名或 HTTPS URL，例如 example.com 或 https://example.com/ads.js。"
                            + "\n不支持 IP、通配符和订阅规则语法。", "好", null);
            return;
        }
        String error = settingsError();
        if (error != null) {
            MaterialDialog.showAlert(this, "AI API 尚未配置", error
                    + "\n\n请先在上方填写并保存 AI 模型 API。", "好", null);
            return;
        }
        persistSettings();
        final String endpoint = text(endpointEdit);
        final String model = text(modelEdit);
        final String apiKey = text(apiKeyEdit);
        analyzing = true;
        domainEdit.setEnabled(false);
        analyzeButton.setEnabled(false);
        analyzeButton.setAlpha(0.38f);
        setRuleButtonsEnabled(false);
        dismissProgress();
        activeProgress = MaterialDialog.showProgress(this, "AI 正在分析域名…");
        AppLog.i("ai", "开始 AI 解析：" + domain);

        executor.execute(() -> {
            try {
                String content = requestChatCompletion(endpoint, model, apiKey, domain);
                AiResult result = parseResult(domain, content);
                mainHandler.post(() -> {
                    if (isFinishing() || isDestroyed()) return;
                    finishAnalyze();
                    if (result == null) {
                        MaterialDialog.showAlert(this, "AI 解析失败",
                                "AI API 返回了空内容。", "好", null);
                        return;
                    }
                    lastDomain = domain;
                    lastResult = result;
                    showResult(result);
                    AppLog.i("ai", "AI 解析完成：" + domain);
                });
            } catch (Exception e) {
                final String message = friendlyError(e);
                mainHandler.post(() -> {
                    if (isFinishing() || isDestroyed()) return;
                    finishAnalyze();
                    AppLog.w("ai", "AI 解析失败：" + message);
                    MaterialDialog.showAlert(this, "AI 解析失败", message, "好", null);
                });
            }
        });
    }

    private void finishAnalyze() {
        analyzing = false;
        dismissProgress();
        if (domainEdit != null) domainEdit.setEnabled(true);
        if (analyzeButton != null) {
            analyzeButton.setEnabled(true);
            analyzeButton.setAlpha(1f);
        }
        setRuleButtonsEnabled(lastResult != null && !addingRule);
    }

    private void showResult(AiResult result) {
        resultCard.setVisibility(View.VISIBLE);
        resultDomain.setText(result.domain);
        String label;
        int colorRes;
        if ("block".equals(result.suggestion)) {
            label = "建议拦截";
            colorRes = R.color.fill_strong;
        } else if ("allow".equals(result.suggestion)) {
            label = "建议放行";
            colorRes = R.color.secondary_container;
        } else {
            label = "不确定";
            colorRes = R.color.fill;
        }
        resultBadge.setText(label);
        resultBadge.setBackground(Ui.rounded(this, Ui.color(this, colorRes), 14));

        StringBuilder details = new StringBuilder();
        details.append("置信度：");
        if (result.confidence >= 0) details.append(result.confidence).append('%');
        else details.append("未提供");
        details.append('\n').append("分类：")
                .append(result.category == null || result.category.isEmpty() ? "未知" : result.category);
        if (result.reason != null && !result.reason.isEmpty()) {
            details.append('\n').append("理由：").append(result.reason);
        }
        resultDetails.setText(details.toString());
        if (result.parsed) {
            resultRaw.setVisibility(View.GONE);
        } else {
            resultRaw.setVisibility(View.VISIBLE);
            resultRaw.setText("AI 原始回复：\n" + result.raw);
        }
        setRuleButtonsEnabled(true);
        scrollView.post(() -> {
            if (resultCard != null) scrollView.smoothScrollTo(0, Math.max(0, resultCard.getTop()));
        });
    }

    private void setRuleButtonsEnabled(boolean enabled) {
        if (blockButton != null) {
            blockButton.setEnabled(enabled);
            blockButton.setAlpha(enabled ? 1f : 0.38f);
        }
        if (allowButton != null) {
            allowButton.setEnabled(enabled);
            allowButton.setAlpha(enabled ? 1f : 0.38f);
        }
    }

    private static String friendlyError(Exception e) {
        String message = e.getMessage();
        if (message == null || message.trim().isEmpty()) {
            message = e.getClass().getSimpleName();
        }
        if (message.length() > 600) message = message.substring(0, 600) + "…";
        return message;
    }

    private String requestChatCompletion(String endpoint, String model, String apiKey, String domain)
            throws Exception {
        if (!isHttpsUrl(endpoint)) {
            throw new IOException("AI API 地址必须是 HTTPS 地址");
        }
        JSONObject payload = new JSONObject();
        payload.put("model", model);
        JSONArray messages = new JSONArray();
        messages.put(new JSONObject().put("role", "system").put("content", SYSTEM_PROMPT));
        messages.put(new JSONObject().put("role", "user").put("content", "待分析域名：" + domain));
        payload.put("messages", messages);
        payload.put("stream", false);
        byte[] bodyBytes = payload.toString().getBytes(StandardCharsets.UTF_8);

        HttpURLConnection conn = null;
        try {
            conn = (HttpURLConnection) new URL(endpoint).openConnection();
            conn.setConnectTimeout(CONNECT_TIMEOUT_MS);
            conn.setReadTimeout(READ_TIMEOUT_MS);
            conn.setRequestMethod("POST");
            conn.setDoOutput(true);
            conn.setRequestProperty("Accept", "application/json");
            conn.setRequestProperty("Content-Type", "application/json; charset=utf-8");
            conn.setRequestProperty("User-Agent", "NoAd-Android");
            if (apiKey != null && !apiKey.isEmpty()) {
                conn.setRequestProperty("Authorization", "Bearer " + apiKey);
            }
            conn.setFixedLengthStreamingMode(bodyBytes.length);
            try (OutputStream out = conn.getOutputStream()) {
                out.write(bodyBytes);
                out.flush();
            }
            int code = conn.getResponseCode();
            if (code < 200 || code >= 300) {
                InputStream errorStream = conn.getErrorStream();
                String errorBody = errorStream == null ? ""
                        : new String(readLimited(errorStream, MAX_ERROR_BYTES), StandardCharsets.UTF_8);
                if (errorBody.length() > 500) errorBody = errorBody.substring(0, 500) + "…";
                throw new IOException("AI API 返回 HTTP " + code
                        + (errorBody.isEmpty() ? "" : ": " + errorBody));
            }
            String body = new String(readLimited(conn.getInputStream(), MAX_RESPONSE_BYTES),
                    StandardCharsets.UTF_8);
            String content = extractAssistantContent(body);
            if (content.trim().isEmpty()) {
                throw new IOException("AI API 返回内容为空");
            }
            return content;
        } finally {
            if (conn != null) conn.disconnect();
        }
    }

    private static byte[] readLimited(InputStream in, int maxBytes) throws IOException {
        try (InputStream input = in; ByteArrayOutputStream out = new ByteArrayOutputStream()) {
            byte[] buffer = new byte[8192];
            int total = 0;
            int read;
            while ((read = input.read(buffer)) > 0) {
                total += read;
                if (total > maxBytes) throw new IOException("AI API 响应过大");
                out.write(buffer, 0, read);
            }
            return out.toByteArray();
        }
    }

    private static String extractAssistantContent(String body) throws Exception {
        JSONObject root = new JSONObject(body);
        JSONArray choices = root.optJSONArray("choices");
        if (choices != null && choices.length() > 0) {
            JSONObject choice = choices.optJSONObject(0);
            if (choice != null) {
                JSONObject message = choice.optJSONObject("message");
                if (message != null) {
                    String content = contentText(message.opt("content"));
                    if (content != null && !content.trim().isEmpty()) return content;
                }
                String text = choice.optString("text", "");
                if (!text.trim().isEmpty()) return text;
            }
        }
        String output = root.optString("output_text", "");
        if (!output.trim().isEmpty()) return output;
        throw new IOException("AI API 返回中没有 choices[0].message.content");
    }

    private static String contentText(Object content) {
        if (content instanceof String) return (String) content;
        if (content instanceof JSONArray) {
            JSONArray parts = (JSONArray) content;
            StringBuilder sb = new StringBuilder();
            for (int i = 0; i < parts.length(); i++) {
                Object part = parts.opt(i);
                if (part instanceof String) {
                    sb.append((String) part);
                } else if (part instanceof JSONObject) {
                    JSONObject obj = (JSONObject) part;
                    String text = obj.optString("text", "");
                    if (text.isEmpty()) text = obj.optString("content", "");
                    sb.append(text);
                }
            }
            return sb.toString();
        }
        return null;
    }

    private static AiResult parseResult(String domain, String raw) {
        String cleaned = stripFence(raw);
        JSONObject json = null;
        int start = cleaned.indexOf('{');
        int end = cleaned.lastIndexOf('}');
        if (start >= 0 && end > start) {
            try {
                json = new JSONObject(cleaned.substring(start, end + 1));
            } catch (Exception ignored) {
                json = null;
            }
        }
        if (json == null) {
            return new AiResult(domain, "unknown", -1, "未知", "", raw, false);
        }
        String suggestion = json.optString("suggestion", "").trim().toLowerCase(Locale.ROOT);
        if (suggestion.isEmpty() && json.has("block")) {
            suggestion = json.optBoolean("block", false) ? "block" : "allow";
        }
        if (suggestion.contains("block") || suggestion.contains("拦截")
                || suggestion.contains("deny") || suggestion.contains("danger")) {
            suggestion = "block";
        } else if (suggestion.contains("allow") || suggestion.contains("放行")
                || suggestion.contains("safe") || suggestion.contains("pass")) {
            suggestion = "allow";
        } else {
            suggestion = "unknown";
        }
        int confidence = parsePercent(json.opt("confidence"));
        String category = json.optString("category", "").trim();
        String reason = json.optString("reason", "").trim();
        if (reason.isEmpty()) reason = json.optString("explanation", "").trim();
        return new AiResult(domain, suggestion, confidence, category, reason, raw, true);
    }

    private static String stripFence(String raw) {
        String s = raw == null ? "" : raw.trim();
        if (s.startsWith("```")) {
            int newline = s.indexOf('\n');
            if (newline >= 0) s = s.substring(newline + 1).trim();
            if (s.endsWith("```")) s = s.substring(0, s.length() - 3).trim();
        }
        return s;
    }

    private static int parsePercent(Object value) {
        if (value == null) return -1;
        if (value instanceof Number) {
            int n = ((Number) value).intValue();
            return n < 0 ? -1 : Math.min(100, n);
        }
        String s = String.valueOf(value).trim();
        StringBuilder digits = new StringBuilder();
        for (int i = 0; i < s.length(); i++) {
            char c = s.charAt(i);
            if (c >= '0' && c <= '9') digits.append(c);
            else if (digits.length() > 0) break;
        }
        if (digits.length() == 0) return -1;
        try {
            return Math.min(100, Integer.parseInt(digits.toString()));
        } catch (Exception e) {
            return -1;
        }
    }

    private static final class AiResult {
        final String domain;
        final String suggestion;
        final int confidence;
        final String category;
        final String reason;
        final String raw;
        final boolean parsed;

        AiResult(String domain, String suggestion, int confidence, String category,
                 String reason, String raw, boolean parsed) {
            this.domain = domain;
            this.suggestion = suggestion;
            this.confidence = confidence;
            this.category = category;
            this.reason = reason;
            this.raw = raw;
            this.parsed = parsed;
        }
    }

    private static String normalizeDomainInput(String raw) {
        if (raw == null) return null;
        String value = raw.trim();
        if (value.isEmpty()) return null;
        if (value.contains("://")) {
            try {
                URI uri = new URI(value);
                String host = uri.getHost();
                if (host == null || host.isEmpty()) return null;
                value = host;
            } catch (Exception e) {
                return null;
            }
        } else {
            int slash = value.indexOf('/');
            if (slash >= 0) value = value.substring(0, slash);
            int q = value.indexOf('?');
            if (q >= 0) value = value.substring(0, q);
            int hash = value.indexOf('#');
            if (hash >= 0) value = value.substring(0, hash);
        }
        value = value.trim().toLowerCase(Locale.ROOT);
        if (value.startsWith("@@")) value = value.substring(2);
        if (value.startsWith("||")) value = value.substring(2);
        if (value.startsWith("*.")) value = value.substring(2);
        if (value.startsWith(".")) value = value.substring(1);
        if (value.endsWith("^")) value = value.substring(0, value.length() - 1);
        if (value.endsWith(".")) value = value.substring(0, value.length() - 1);
        int colon = value.indexOf(':');
        if (colon >= 0) value = value.substring(0, colon);
        return isValidDomain(value) ? value : null;
    }

    private static boolean isValidDomain(String host) {
        if (host == null || host.isEmpty() || host.length() > 253) return false;
        String[] labels = host.split("\\.", -1);
        if (labels.length < 2) return false;
        for (int i = 0; i < labels.length; i++) {
            String label = labels[i];
            if (label.isEmpty() || label.length() > 63) return false;
            if (label.charAt(0) == '-' || label.charAt(label.length() - 1) == '-') return false;
            boolean allDigits = true;
            for (int j = 0; j < label.length(); j++) {
                char c = label.charAt(j);
                if (c >= '0' && c <= '9') continue;
                allDigits = false;
                if (!(c >= 'a' && c <= 'z') && c != '-') return false;
            }
            if (allDigits && i == labels.length - 1) return false;
        }
        return true;
    }

    private static String normalizeRuleDomain(String raw) {
        return normalizeDomainInput(raw);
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
            String domain = normalizeRuleDomain(line);
            if (domain != null) {
                addDomain(domains, domain);
                continue;
            }
            if (!allowFile && line.startsWith("||")) continue;
            String[] fields = line.split("\\s+");
            if (fields.length < 2) continue;
            for (int i = 1; i < fields.length; i++) {
                addDomain(domains, normalizeRuleDomain(fields[i]));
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

    private void addRule(final boolean allow) {
        if (addingRule || analyzing || lastDomain.isEmpty()) return;
        addingRule = true;
        setRuleButtonsEnabled(false);
        dismissProgress();
        activeProgress = MaterialDialog.showProgress(this,
                allow ? "正在添加放行规则…" : "正在添加拦截规则…");
        NoadModule.fetchRules((json, error) -> {
            if (isFinishing() || isDestroyed()) {
                dismissProgress();
                addingRule = false;
                return;
            }
            if (error != null || json == null || !json.optBoolean("ok", false)) {
                ruleFailed(allow ? "添加放行规则失败" : "添加拦截规则失败",
                        error != null ? error
                                : (json == null ? "未知错误" : json.optString("error", "未知错误")));
                return;
            }
            final String customHosts = json.optString("custom_hosts", "");
            final String allowlist = json.optString("allowlist", "");
            String coveredAllow = coveringDomain(parseRuleDomains(allowlist, true), lastDomain);
            if (coveredAllow != null) {
                if (allow) {
                    ruleFailed("已有放行规则", "该域名已被现有放行规则覆盖：" + coveredAllow);
                } else {
                    ruleFailed("无法添加拦截规则",
                            "该域名已被现有放行规则覆盖：" + coveredAllow
                                    + "\n放行规则优先，请先在规则管理中移除对应放行规则。");
                }
                return;
            }
            if (!allow) {
                String coveredBlock = coveringDomain(parseRuleDomains(customHosts, false), lastDomain);
                if (coveredBlock != null) {
                    ruleFailed("已有拦截规则", "该域名已被现有拦截规则覆盖：" + coveredBlock);
                    return;
                }
            }
            String updatedCustomHosts = allow
                    ? customHosts : appendRuleLine(customHosts, "0.0.0.0 " + lastDomain);
            String updatedAllowlist = allow
                    ? appendRuleLine(allowlist, lastDomain) : allowlist;
            NoadModule.saveRules(this, updatedCustomHosts, updatedAllowlist,
                    (saveJson, saveError) -> {
                        if (isFinishing() || isDestroyed()) {
                            dismissProgress();
                            addingRule = false;
                            return;
                        }
                        if (saveError != null || saveJson == null
                                || !saveJson.optBoolean("ok", false)) {
                            ruleFailed(allow ? "添加放行规则失败" : "添加拦截规则失败",
                                    saveError != null ? saveError
                                            : (saveJson == null ? "未知错误"
                                            : saveJson.optString("error", "未知错误")));
                            return;
                        }
                        dismissProgress();
                        addingRule = false;
                        setRuleButtonsEnabled(lastResult != null);
                        AppLog.i("ai", (allow ? "加入放行规则：" : "加入拦截规则：") + lastDomain);
                        String message = allow
                                ? "已将 " + lastDomain + " 加入放行规则（白名单）。"
                                + "\n子域名同样生效；后台将在数秒内重新加载规则。"
                                : "已将 " + lastDomain + " 加入拦截规则（自定义 Hosts）。"
                                + "\n后台将在数秒内重新加载规则。";
                        MaterialDialog.showAlert(this,
                                allow ? "已添加放行规则" : "已添加拦截规则", message, "好", null);
                    });
        });
    }

    private void ruleFailed(String title, String message) {
        dismissProgress();
        addingRule = false;
        setRuleButtonsEnabled(lastResult != null);
        MaterialDialog.showAlert(this, title, message, "好", null);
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
