package com.noad.app;

import android.app.Activity;
import android.content.Intent;
import android.os.Bundle;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import org.json.JSONObject;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.text.SimpleDateFormat;
import java.util.Date;
import java.util.Locale;

/** Local, consent-based NoAd diagnostic page. It never includes API keys or rule logs. */
public final class DiagnosticsActivity extends Activity {
    private LinearLayout content;
    private JSONObject last;
    private StatusModel model;

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        Ui.applySystemBars(this);
        LinearLayout outer = new LinearLayout(this);
        outer.setOrientation(LinearLayout.VERTICAL);
        outer.setBackgroundColor(Ui.color(this, R.color.bg));

        outer.addView(Ui.topBar(this, "运行状态与诊断", true));

        ScrollView scroll = new ScrollView(this);
        scroll.setFillViewport(true);
        scroll.setClipToPadding(false);
        scroll.setOverScrollMode(View.OVER_SCROLL_NEVER);
        scroll.setLayoutParams(new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f));
        content = new LinearLayout(this);
        content.setOrientation(LinearLayout.VERTICAL);
        content.setPadding(Ui.dp(this, 16), Ui.dp(this, 4), Ui.dp(this, 16), Ui.dp(this, 24));
        scroll.addView(content, new ScrollView.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));
        outer.addView(scroll);

        // Bottom action bar
        LinearLayout actions = new LinearLayout(this);
        actions.setGravity(Gravity.CENTER);
        actions.setPadding(Ui.dp(this, 16), Ui.dp(this, 8), Ui.dp(this, 16), Ui.dp(this, 12));
        TextView refresh = Ui.filledButton(this, "重新检查", v -> load());
        TextView export = Ui.textButton(this, "导出脱敏报告", v -> exportReport());
        LinearLayout.LayoutParams rlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        rlp.rightMargin = Ui.dp(this, 8);
        refresh.setLayoutParams(rlp);
        actions.addView(refresh);
        actions.addView(export);
        outer.addView(actions);

        setContentView(outer);
        load();
    }

    private void load() {
        renderLoading();
        NoadModule.fetchStatus((json, error) -> {
            if (isFinishing() || isDestroyed()) return;
            if (json == null) {
                renderError(error == null ? "未知错误" : error);
                return;
            }
            last = json;
            model = StatusModel.parse(json);
            renderStatus();
        });
    }

    // ------------------------------------------------------------- rendering

    private void clear() { content.removeAllViews(); }

    private LinearLayout card() {
        LinearLayout card = Ui.card(this);
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        lp.topMargin = content.getChildCount() == 0 ? 0 : Ui.dp(this, 12);
        card.setLayoutParams(lp);
        return card;
    }

    /** One status row: title left, coloured value right. */
    private void statusRow(LinearLayout card, String title, String value, boolean ok, boolean first) {
        if (!first) card.addView(Ui.hairline(this));
        LinearLayout row = new LinearLayout(this);
        row.setOrientation(LinearLayout.HORIZONTAL);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setMinimumHeight(Ui.dp(this, 48));
        row.setPadding(Ui.dp(this, 16), Ui.dp(this, 10), Ui.dp(this, 16), Ui.dp(this, 10));
        TextView label = Ui.text(this, title, 15f, R.color.label, Ui.regular(this));
        row.addView(label, new LinearLayout.LayoutParams(0, -2, 1f));
        TextView val = Ui.text(this, value, 14f,
                ok ? R.color.green : R.color.red, Ui.medium(this));
        val.setGravity(Gravity.END);
        row.addView(val);
        card.addView(row);
    }

    /** One plain stat row inside a card. */
    private void statRow(LinearLayout card, String title, String value, boolean first) {
        if (!first) card.addView(Ui.hairline(this));
        LinearLayout row = new LinearLayout(this);
        row.setOrientation(LinearLayout.HORIZONTAL);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setMinimumHeight(Ui.dp(this, 48));
        row.setPadding(Ui.dp(this, 16), Ui.dp(this, 10), Ui.dp(this, 16), Ui.dp(this, 10));
        row.addView(Ui.text(this, title, 15f, R.color.label, Ui.regular(this)),
                new LinearLayout.LayoutParams(0, -2, 1f));
        row.addView(Ui.text(this, value, 15f, R.color.label, Ui.semibold(this)));
        card.addView(row);
    }

    private void renderLoading() {
        clear();
        TextView note = Ui.text(this, "正在读取运行状态…", 14f, R.color.secondary, Ui.regular(this));
        note.setPadding(Ui.dp(this, 4), Ui.dp(this, 8), Ui.dp(this, 4), Ui.dp(this, 8));
        content.addView(note);
    }

    private void renderError(String error) {
        clear();
        LinearLayout card = card();
        card.addView(Ui.emptyState(this, R.drawable.ic_warning, R.color.orange,
                "无法连接到 NoAd", error, null, null));
        content.addView(card);
    }

    private void renderStatus() {
        clear();
        StatusModel.RuntimeInfo rt = model.runtime;
        StatusModel.Hosts hi = model.hosts;
        StatusModel.Stats st = model.stats;
        StatusModel.Cleanup cl = model.cleanup;

        // ---- overview card ----
        LinearLayout overview = card();
        overview.addView(Ui.sectionLabel(this, "服务状态"));
        // sectionLabel inside card needs horizontal padding
        overview.getChildAt(0).setPadding(Ui.dp(this, 16), Ui.dp(this, 14), Ui.dp(this, 16), Ui.dp(this, 2));

        boolean daemonOk = model.daemonRunning;
        statusRow(overview, "模块", model.moduleFound
                ? "已安装 " + (model.moduleVersion.isEmpty() ? "" : model.moduleVersion)
                : "未找到", model.moduleFound, true);
        statusRow(overview, "后台服务", daemonOk ? "运行中" : "未运行", daemonOk, false);
        statusRow(overview, "Hosts 挂载", rt.hostsError.isEmpty() ? "正常" : shorten(rt.hostsError, 60),
                rt.hostsError.isEmpty(), false);
        statusRow(overview, "DNS 过滤", rt.dnsActive ? "已启用" : (rt.dnsError.isEmpty() ? "未启用" : "异常"),
                rt.dnsActive || rt.dnsError.isEmpty(), false);
        statusRow(overview, "VPN 兼容", rt.vpnPaused ? "已暂停" : (rt.vpnActive ? "检测中" : "正常"),
                !rt.vpnPaused, false);
        statusRow(overview, "防火墙重定向", rt.firewallOk ? "正常" : (rt.firewallError.isEmpty() ? "未启用" : "异常"),
                rt.firewallOk || rt.firewallError.isEmpty(), false);
        content.addView(overview);

        // ---- stats card ----
        LinearLayout statsCard = card();
        statsCard.addView(Ui.sectionLabel(this, "今日统计"));
        statsCard.getChildAt(statsCard.getChildCount() - 1)
                .setPadding(Ui.dp(this, 16), Ui.dp(this, 14), Ui.dp(this, 16), Ui.dp(this, 2));
        statRow(statsCard, "DNS 查询", fmt(st.dnsQueries), true);
        statRow(statsCard, "DNS 拦截", fmt(st.dnsBlocked), false);
        statRow(statsCard, "累计释放缓存", bytes(cl.totalFreedBytes), false);
        statRow(statsCard, "后端内存", st.rssKB > 0 ? String.format(Locale.US, "%.1f MiB", st.rssKB / 1024.0) : "—", false);
        statRow(statsCard, "Hosts 规则", hi.count > 0 ? fmt(hi.count) + " 条" : "未加载", false);
        content.addView(statsCard);

        // ---- errors card (only when present) ----
        String errors = model.runtimeErrors();
        if (!errors.isEmpty()) {
            LinearLayout errCard = card();
            errCard.addView(Ui.sectionLabel(this, "异常信息"));
            errCard.getChildAt(errCard.getChildCount() - 1)
                    .setPadding(Ui.dp(this, 16), Ui.dp(this, 14), Ui.dp(this, 16), Ui.dp(this, 2));
            TextView body = Ui.text(this, errors, 13f, R.color.secondary, Ui.regular(this));
            body.setLineSpacing(Ui.dp(this, 2f), 1f);
            LinearLayout.LayoutParams blp = new LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
            blp.setMargins(Ui.dp(this, 16), Ui.dp(this, 8), Ui.dp(this, 16), Ui.dp(this, 14));
            body.setLayoutParams(blp);
            errCard.addView(body);
            content.addView(errCard);
        }

        // ---- note ----
        TextView note = Ui.text(this,
                "诊断报告仅包含运行状态与统计，不含 API Key、规则日志和域名访问记录。"
                        + "导出前可在上方查看全部内容。", 12f, R.color.tertiary, Ui.regular(this));
        note.setGravity(Gravity.CENTER);
        LinearLayout.LayoutParams nlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        nlp.topMargin = Ui.dp(this, 16);
        nlp.leftMargin = Ui.dp(this, 12);
        nlp.rightMargin = Ui.dp(this, 12);
        content.addView(note, nlp);
    }

    // ------------------------------------------------------------- helpers

    private static String shorten(String s, int max) {
        if (s == null) return "";
        return s.length() <= max ? s : s.substring(0, max - 1) + "…";
    }
    private static String fmt(long v) {
        return String.format(Locale.US, "%,d", v);
    }
    private static String bytes(long v) {
        if (v <= 0) return "0 B";
        final String[] u = {"B", "KB", "MB", "GB"};
        int i = 0; double d = v;
        while (d >= 1024 && i < u.length - 1) { d /= 1024; i++; }
        return String.format(Locale.US, i == 0 ? "%.0f %s" : "%.1f %s", d, u[i]);
    }

    // ------------------------------------------------------------- export

    private void exportReport() {
        if (last == null) return;
        Intent i = new Intent(Intent.ACTION_CREATE_DOCUMENT);
        i.setType("text/plain");
        i.putExtra(Intent.EXTRA_TITLE, "NoAd-diagnostic-"
                + new SimpleDateFormat("yyyyMMdd-HHmmss", Locale.US).format(new Date()) + ".txt");
        startActivityForResult(i, 7);
    }

    @Override protected void onActivityResult(int r, int c, Intent d) {
        super.onActivityResult(r, c, d);
        if (r == 7 && c == RESULT_OK && d != null) {
            try (OutputStream out = getContentResolver().openOutputStream(d.getData())) {
                out.write(format(last).getBytes(StandardCharsets.UTF_8));
            } catch (Exception e) {
                android.widget.Toast.makeText(this, "导出失败：" + e.getMessage(),
                        android.widget.Toast.LENGTH_LONG).show();
            }
        }
    }

    /** Plain-text report body; kept identical in shape to the previous version. */
    private String format(JSONObject o) {
        JSONObject r = o.optJSONObject("runtime"), h = o.optJSONObject("hosts"), s = o.optJSONObject("stats");
        StringBuilder b = new StringBuilder();
        b.append("模块版本：").append(o.optString("module_version", "未知"));
        b.append("\n模块：").append(o.optBoolean("module_found", false) ? "已找到" : "未找到");
        b.append("\n后台服务：").append(o.optBoolean("daemon_running", false) ? "运行中" : "未运行");
        b.append("\nHosts 挂载：").append(value(r, "hosts_error").isEmpty() ? "未报告异常" : value(r, "hosts_error"));
        b.append("\nDNS：").append(bool(r, "dns_active")).append("\n防火墙重定向：").append(bool(r, "firewall_ok"));
        b.append("\nHosts 规则：").append(h == null ? 0 : h.optInt("count", 0));
        if (s != null) {
            JSONObject t = s.optJSONObject("today");
            if (t != null) b.append("\n今日查询/拦截：").append(t.optLong("dns_queries", 0))
                    .append(" / ").append(t.optLong("dns_blocked", 0));
        }
        b.append("\n\n原始错误（不含日志）：");
        String[] keys = {"hosts_error", "dns_error", "firewall_error", "app_exclude_error"};
        for (String k : keys) {
            String x = value(r, k);
            if (!x.isEmpty()) b.append("\n• ").append(x);
        }
        return b.toString();
    }
    private static String value(JSONObject o, String k) { return o == null ? "" : o.optString(k, ""); }
    private static boolean bool(JSONObject o, String k) { return o != null && o.optBoolean(k, false); }
}
