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

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;

/** Editor for the plain-DNS servers used by NoAd's local filtering resolver. */
public class UpstreamActivity extends Activity {
    private static final String[] RECOMMENDED = {
            "223.5.5.5", "119.29.29.29", "1.1.1.1", "8.8.8.8"
    };

    private EditText upstreamEdit;
    private TextView saveButton;
    private TextView testButton;
    private TextView resetButton;
    private TextView resultText;
    private Dialog activeProgress;
    private boolean busy;
    private String initialText = "";

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        Ui.applySystemBars(this);
        buildUi();
        loadStatus(null);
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

        LinearLayout topBar = Ui.topBar(this, "DNS 上游服务器", true);
        saveButton = Ui.textButton(this, "保存", v -> save());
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
        content.setPadding(Ui.dp(this, 16), 0, Ui.dp(this, 16), Ui.dp(this, 34));
        scroll.addView(content, new ScrollView.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));

        TextView note = Ui.text(this,
                "每行填写一个纯 DNS 服务器，支持 IPv4、IPv6 和可选端口，最多 8 个。"
                        + "IPv6 可写为 2400:3200::1 或 [2400:3200::1]:53。\n\n"
                        + "仅支持普通 DNS，不支持 DoH、DoT、域名或带路径的地址。"
                        + "推荐使用本地网络可达且可信的解析服务。保存后过滤服务会自动重载；"
                        + "若服务器不可达或网络拦截了出站 DNS，保护可能被安全停用，届时可恢复推荐值。",
                13f, R.color.secondary, Ui.regular(this));
        note.setLineSpacing(Ui.dp(this, 2f), 1f);
        LinearLayout.LayoutParams nlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        nlp.topMargin = Ui.dp(this, 8);
        nlp.bottomMargin = Ui.dp(this, 4);
        content.addView(note, nlp);

        TextView heading = Ui.text(this, "服务器列表", 15f, R.color.label, Ui.medium(this));
        LinearLayout.LayoutParams hlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        hlp.topMargin = Ui.dp(this, 20);
        hlp.leftMargin = Ui.dp(this, 2);
        content.addView(heading, hlp);

        upstreamEdit = new EditText(this);
        upstreamEdit.setTextSize(13.5f);
        upstreamEdit.setTypeface(Typeface.MONOSPACE);
        upstreamEdit.setTextColor(Ui.color(this, R.color.label));
        upstreamEdit.setHintTextColor(Ui.color(this, R.color.tertiary));
        upstreamEdit.setHint("每行一个 IP 地址，例如：\n223.5.5.5\n[2606:4700:4700::1111]:53");
        upstreamEdit.setBackground(Ui.fieldBackground(this));
        upstreamEdit.setGravity(Gravity.TOP | Gravity.START);
        upstreamEdit.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_MULTI_LINE
                | InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS);
        upstreamEdit.setImeOptions(EditorInfo.IME_FLAG_NO_EXTRACT_UI);
        upstreamEdit.setHorizontallyScrolling(false);
        upstreamEdit.setMinLines(6);
        upstreamEdit.setVerticalScrollBarEnabled(true);
        upstreamEdit.setOverScrollMode(View.OVER_SCROLL_IF_CONTENT_SCROLLS);
        upstreamEdit.setPadding(Ui.dp(this, 14), Ui.dp(this, 12), Ui.dp(this, 14), Ui.dp(this, 12));
        upstreamEdit.setEnabled(false);
        LinearLayout.LayoutParams elp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        elp.topMargin = Ui.dp(this, 8);
        content.addView(upstreamEdit, elp);

        resetButton = Ui.textButton(this, "填入推荐值", v -> resetRecommended());
        LinearLayout.LayoutParams rlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        rlp.topMargin = Ui.dp(this, 8);
        rlp.gravity = Gravity.START;
        content.addView(resetButton, rlp);

        testButton = Ui.filledButton(this, "测试这些服务器", v -> test());
        LinearLayout.LayoutParams tlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        tlp.topMargin = Ui.dp(this, 18);
        content.addView(testButton, tlp);

        resultText = Ui.text(this, "", 13f, R.color.secondary, Ui.regular(this));
        resultText.setLineSpacing(Ui.dp(this, 2f), 1f);
        LinearLayout.LayoutParams txtlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        txtlp.topMargin = Ui.dp(this, 12);
        content.addView(resultText, txtlp);

        saveButton.setEnabled(false);
        saveButton.setAlpha(0.38f);
        setButtonsEnabled(false);
        outer.addView(scroll);
        setContentView(outer);
    }

    private void dismissProgress() {
        if (activeProgress != null) {
            try {
                activeProgress.dismiss();
            } catch (Exception ignored) {
            }
            activeProgress = null;
        }
    }

    private void setButtonsEnabled(boolean enabled) {
        boolean on = enabled && !busy;
        for (TextView button : new TextView[]{saveButton, testButton, resetButton}) {
            if (button == null) continue;
            button.setEnabled(on);
            button.setAlpha(on ? 1f : 0.38f);
        }
        if (upstreamEdit != null) upstreamEdit.setEnabled(!busy);
    }

    private static String formatServers(JSONArray array) {
        if (array == null) return "";
        StringBuilder out = new StringBuilder();
        for (int i = 0; i < array.length(); i++) {
            String value = array.optString(i, "").trim();
            if (value.isEmpty()) continue;
            if (out.length() > 0) out.append('\n');
            out.append(value);
        }
        return out.toString();
    }

    private void loadStatus(final String savedNotice) {
        if (busy || isFinishing() || isDestroyed()) return;
        busy = true;
        setButtonsEnabled(false);
        dismissProgress();
        activeProgress = MaterialDialog.showProgress(this, savedNotice == null
                ? "正在读取 DNS 设置…" : "正在确认保存结果…");
        NoadModule.fetchStatus((json, error) -> {
            if (isFinishing() || isDestroyed()) return;
            dismissProgress();
            busy = false;
            if (error != null || json == null || !json.optBoolean("ok", false)) {
                String message = error != null ? error
                        : (json != null ? json.optString("error", "读取 DNS 设置失败") : "读取 DNS 设置失败");
                if (upstreamEdit.getText().length() == 0) {
                    upstreamEdit.setText(String.join("\n", RECOMMENDED));
                }
                setButtonsEnabled(true);
                MaterialDialog.showAlert(this, "读取 DNS 设置失败", message, "好", null);
                return;
            }
            JSONObject config = json.optJSONObject("config");
            String servers = formatServers(config == null ? null : config.optJSONArray("dns_upstreams"));
            upstreamEdit.setText(servers);
            upstreamEdit.setSelection(upstreamEdit.getText().length());
            initialText = servers;
            setButtonsEnabled(true);
            if (savedNotice != null) {
                resultText.setText("已保存。过滤服务将自动热重载，可在首页查看保护状态。");
                MaterialDialog.showAlert(this, "DNS 上游已保存", savedNotice, "好", null);
            }
        });
    }

    private List<String> parseInput() {
        List<String> out = new ArrayList<>();
        String[] lines = upstreamEdit.getText().toString().split("\\r?\\n");
        for (String line : lines) {
            String value = line.trim();
            if (!value.isEmpty()) out.add(value);
        }
        return out;
    }

    private void resetRecommended() {
        if (busy) return;
        upstreamEdit.setText(String.join("\n", RECOMMENDED));
        upstreamEdit.setSelection(upstreamEdit.getText().length());
        resultText.setText("已填入推荐值，尚未保存。");
    }

    private void save() {
        if (busy) return;
        final List<String> servers = parseInput();
        busy = true;
        setButtonsEnabled(false);
        dismissProgress();
        activeProgress = MaterialDialog.showProgress(this, "正在应用 DNS 上游…");
        NoadModule.setUpstreams(servers, (json, error) -> {
            if (isFinishing() || isDestroyed()) return;
            dismissProgress();
            if (error != null || json == null || !json.optBoolean("ok", false)) {
                busy = false;
                setButtonsEnabled(true);
                String message = error != null ? error
                        : (json != null ? json.optString("error", "保存 DNS 上游失败") : "保存 DNS 上游失败");
                MaterialDialog.showAlert(this, "保存失败", message, "好", null);
                return;
            }
            busy = false;
            loadStatus("请确认服务器在当前网络可达。若上游测试失败或出站 DNS 被拦截，"
                    + "后端会安全停用 DNS 过滤，您可以恢复推荐值后重试。");
        });
    }

    private void test() {
        if (busy) return;
        final List<String> servers = parseInput();
        busy = true;
        setButtonsEnabled(false);
        dismissProgress();
        activeProgress = MaterialDialog.showProgress(this, "正在测试 DNS 上游…");
        NoadModule.testUpstreams(servers, (json, error) -> {
            if (isFinishing() || isDestroyed()) return;
            dismissProgress();
            busy = false;
            setButtonsEnabled(true);
            if (error != null || json == null || !json.optBoolean("ok", false)) {
                String message = error != null ? error
                        : (json != null ? json.optString("error", "DNS 上游测试失败") : "DNS 上游测试失败");
                MaterialDialog.showAlert(this, "测试失败", message, "好", null);
                return;
            }
            JSONArray results = json.optJSONArray("results");
            int reachable = json.optInt("reachable", 0);
            StringBuilder report = new StringBuilder();
            if (results != null) {
                for (int i = 0; i < results.length(); i++) {
                    JSONObject item = results.optJSONObject(i);
                    if (item == null) continue;
                    if (report.length() > 0) report.append('\n');
                    if (item.optBoolean("reachable", false)) {
                        report.append("可用 · ").append(item.optString("server", ""))
                                .append(" · ").append(item.optLong("latency_ms", 0)).append(" ms");
                    } else {
                        report.append("不可用 · ").append(item.optString("server", ""));
                        String reason = item.optString("error", "");
                        if (!reason.isEmpty()) report.append(" · ").append(reason);
                    }
                }
            }
            String message = report.length() == 0 ? "没有返回测试结果。" : report.toString();
            if (reachable == 0 && (results == null || results.length() > 0)) {
                message += "\n\n没有服务器通过测试。仍可保存，但保存后可能无法启用 DNS 过滤。";
            } else if (reachable > 0) {
                message += "\n\n测试通过 " + reachable + " 个服务器。测试结果仅代表当前网络，保存后请查看首页状态。";
            }
            resultText.setText(message);
            MaterialDialog.showAlert(this, "上游测试结果", message, "好", null);
        });
    }
}
