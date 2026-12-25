package com.noad.app;

import android.app.Activity;
import android.app.Dialog;
import android.content.Intent;
import android.os.Bundle;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import org.json.JSONArray;
import org.json.JSONObject;

/** Lists external hosts rule-set subscriptions and opens their editor. */
public class SubscriptionsActivity extends Activity {
    private LinearLayout content;
    private TextView blockImportButton;
    private TextView allowImportButton;
    private TextView updateRulesButton;
    private Dialog activeProgress;

    private JSONArray subscriptions = new JSONArray();
    private boolean busy;
    private boolean loaded;
    private boolean hasResumed;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        Ui.applySystemBars(this);
        buildUi();
        loadSubscriptions();
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (hasResumed && !busy) {
            loadSubscriptions();
        }
        hasResumed = true;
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

        LinearLayout topBar = Ui.topBar(this, "规则集订阅", true);
        outer.addView(topBar);

        ScrollView scroll = new ScrollView(this);
        scroll.setFillViewport(true);
        scroll.setClipToPadding(false);
        scroll.setOverScrollMode(View.OVER_SCROLL_NEVER);
        scroll.setLayoutParams(new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f));
        content = new LinearLayout(this);
        content.setOrientation(LinearLayout.VERTICAL);
        content.setPadding(Ui.dp(this, 16), 0, Ui.dp(this, 16), Ui.dp(this, 34));
        scroll.addView(content, new ScrollView.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));
        outer.addView(scroll);
        setContentView(outer);
    }

    private void setBusy(boolean value) {
        busy = value;
        setButtonEnabled(blockImportButton, !busy);
        setButtonEnabled(allowImportButton, !busy);
        setButtonEnabled(updateRulesButton, !busy);
    }

    private static void setButtonEnabled(TextView button, boolean enabled) {
        if (button == null) return;
        button.setEnabled(enabled);
        button.setAlpha(enabled ? 1f : 0.38f);
    }

    private void loadSubscriptions() {
        if (busy) return;
        setBusy(true);
        dismissProgress();
        activeProgress = MaterialDialog.showProgress(this, "正在读取订阅…");
        NoadModule.fetchSubscriptions((json, error) -> {
            if (isFinishing() || isDestroyed()) return;
            dismissProgress();
            setBusy(false);
            if (error != null || json == null || !json.optBoolean("ok", false)) {
                String msg = error != null ? error
                        : (json != null ? json.optString("error", "读取订阅失败") : "读取订阅失败");
                if (!loaded) {
                    MaterialDialog.showAlert(this, "读取订阅失败", msg, "好", this::finish);
                } else {
                    MaterialDialog.showAlert(this, "刷新订阅失败", msg, "好", null);
                }
                return;
            }
            JSONArray list = json.optJSONArray("subscriptions");
            subscriptions = list == null ? new JSONArray() : list;
            loaded = true;
            renderList();
        });
    }

    private void renderList() {
        content.removeAllViews();

        LinearLayout noteCard = new LinearLayout(this);
        noteCard.setOrientation(LinearLayout.VERTICAL);
        noteCard.setBackground(Ui.rounded(this, Ui.color(this, R.color.surface_container), 20));
        noteCard.setPadding(Ui.dp(this, 16), Ui.dp(this, 14), Ui.dp(this, 16), Ui.dp(this, 14));
        TextView note = Ui.text(this,
                "外部规则集分为「拦截规则」（黑名单）和「放行规则」（白名单）两类，分别缓存、分别导入。"
                        + "放行规则优先级更高，可用于解除误拦截。增删、停用或更换订阅地址后，请点击下方按钮立即更新全部规则；"
                        + "更新失败时会保留上次缓存的旧规则。"
                        + "常用推荐规则集已移至「导入」页面，可在其中展开推荐菜单填充。",
                13f, R.color.secondary, Ui.regular(this));
        note.setLineSpacing(Ui.dp(this, 2f), 1f);
        noteCard.addView(note);
        LinearLayout.LayoutParams nlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        nlp.topMargin = Ui.dp(this, 6);
        content.addView(noteCard, nlp);

        blockImportButton = null;
        allowImportButton = null;
        updateRulesButton = null;
        renderCategory(SubscriptionCategories.BLOCK);
        renderCategory(SubscriptionCategories.ALLOW);

        updateRulesButton = Ui.filledButton(this, "立即更新全部规则", v -> updateHosts());
        updateRulesButton.setEnabled(!busy);
        updateRulesButton.setAlpha(busy ? 0.5f : 1f);
        LinearLayout.LayoutParams ulp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        ulp.topMargin = Ui.dp(this, 22);
        content.addView(updateRulesButton, ulp);
    }

    private void renderCategory(String category) {
        String label = SubscriptionCategories.label(category);
        LinearLayout header = sectionHeader(label, v -> {
            if (!busy) openEditor(-1, category);
        });
        content.addView(header);
        TextView importButton = (TextView) header.getTag();
        if (SubscriptionCategories.ALLOW.equals(category)) {
            allowImportButton = importButton;
        } else {
            blockImportButton = importButton;
        }
        setButtonEnabled(importButton, !busy);

        LinearLayout card = Ui.card(this);
        boolean first = true;
        for (int i = 0; i < subscriptions.length(); i++) {
            final int index = i;
            JSONObject item = subscriptions.optJSONObject(i);
            if (item == null) continue;
            if (!category.equals(itemCategory(item))) continue;
            String name = item.optString("name", "").trim();
            if (name.isEmpty()) name = "未命名规则集";
            JSONArray urls = item.optJSONArray("urls");
            int count = urls == null ? 0 : urls.length();
            boolean enabled = item.optBoolean("enabled", true);
            String subtitle = count + " 个订阅地址" + (enabled ? " · 点击编辑" : " · 已停用 · 点击编辑");

            MaterialSwitch toggle = new MaterialSwitch(this);
            toggle.setChecked(enabled, false);
            toggle.setContentDescription(name + (enabled ? " 已启用" : " 已停用"));
            toggle.setOnCheckedChangeListener((view, checked) -> toggleSubscription(index, checked));

            View row = Ui.row(this, R.drawable.ic_globe, R.color.blue, name, subtitle,
                    toggle, false, !busy, v -> openEditor(index, category));
            Ui.addRow(card, row, first);
            first = false;
        }
        if (first) {
            LinearLayout empty = Ui.card(this);
            TextView emptyText = Ui.text(this,
                    SubscriptionCategories.ALLOW.equals(category)
                            ? "还没有放行规则集\n\n点击本节右上角「导入」添加白名单规则集。"
                            : "还没有拦截规则集\n\n点击本节右上角「导入」添加黑名单规则集。",
                    13.5f, R.color.secondary, Ui.regular(this));
            emptyText.setTextSize(14f);
            emptyText.setGravity(Gravity.CENTER);
            emptyText.setLineSpacing(Ui.dp(this, 3f), 1f);
            emptyText.setPadding(Ui.dp(this, 24), Ui.dp(this, 28), Ui.dp(this, 24), Ui.dp(this, 28));
            empty.addView(emptyText, new LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));
            content.addView(empty);
        } else {
            content.addView(card);
        }
    }

    private LinearLayout sectionHeader(String title, View.OnClickListener importClick) {
        LinearLayout row = new LinearLayout(this);
        row.setOrientation(LinearLayout.HORIZONTAL);
        row.setGravity(Gravity.CENTER_VERTICAL);
        LinearLayout.LayoutParams hlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        hlp.topMargin = Ui.dp(this, 22);
        hlp.bottomMargin = Ui.dp(this, 8);
        row.setLayoutParams(hlp);
        row.setPadding(Ui.dp(this, 8), 0, 0, 0);

        TextView titleView = Ui.text(this, title, 14f, R.color.secondary, Ui.semibold(this));
        titleView.setLetterSpacing(0.01f);
        row.addView(titleView, new LinearLayout.LayoutParams(
                0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f));

        TextView action = Ui.chip(this, "导入", false, importClick);
        action.setMinHeight(Ui.dp(this, 36));
        action.setMinWidth(Ui.dp(this, 56));
        action.setContentDescription("导入" + title);
        row.addView(action);
        row.setTag(action);
        return row;
    }

    private void openEditor(int index, String category) {
        if (busy) return;
        Intent intent = new Intent(this, SubscriptionEditActivity.class);
        if (index >= 0) {
            JSONObject item = subscriptions.optJSONObject(index);
            if (item == null) return;
            intent.putExtra("index", index);
            intent.putExtra("item", item.toString());
        } else if (category != null) {
            intent.putExtra("category", SubscriptionCategories.normalize(category));
        }
        startActivity(intent);
    }

    private void toggleSubscription(final int index, final boolean checked) {
        if (busy) return;
        JSONArray payload = copySubscriptions();
        if (payload == null) return;
        JSONObject item = payload.optJSONObject(index);
        if (item == null) return;
        try {
            item.put("enabled", checked);
        } catch (Exception e) {
            return;
        }

        setBusy(true);
        dismissProgress();
        activeProgress = MaterialDialog.showProgress(this, "正在应用订阅更改…");
        NoadModule.saveSubscriptions(this, payload, (json, error) -> {
            if (isFinishing() || isDestroyed()) return;
            dismissProgress();
            setBusy(false);
            if (error == null && json != null && json.optBoolean("ok", false)) {
                JSONArray saved = json.optJSONArray("subscriptions");
                subscriptions = saved == null ? payload : saved;
                renderList();
                return;
            }
            String msg = error != null ? error
                    : (json != null ? json.optString("error", "保存订阅失败") : "保存订阅失败");
            renderList();
            MaterialDialog.showAlert(this, "保存订阅失败", msg, "好", null);
        });
    }

    private static String itemCategory(JSONObject item) {
        return SubscriptionCategories.normalize(item.optString("category", ""));
    }

    private JSONArray copySubscriptions() {
        try {
            return new JSONArray(subscriptions.toString());
        } catch (Exception e) {
            return null;
        }
    }

    private void updateHosts() {
        if (busy) return;
        setBusy(true);
        dismissProgress();
        activeProgress = MaterialDialog.showProgress(this, "正在下载并合并规则…");
        NoadModule.updateHosts((json, error) -> {
            if (isFinishing() || isDestroyed()) return;
            dismissProgress();
            setBusy(false);
            String title;
            String msg;
            if (error != null || json == null || !json.optBoolean("ok", false)) {
                title = "规则更新失败";
                msg = error != null ? error
                        : (json != null ? json.optString("error", "未知错误") : "未知错误");
            } else {
                title = "规则更新完成";
                int domains = json.optInt("domains", 0);
                int failed = json.optInt("sources_failed", 0);
                msg = "共 " + domains + " 个已生效拦截域名。";
                if (failed > 0) {
                    msg += "\n有 " + failed + " 个规则源暂时不可用，已保留缓存中的旧规则。";
                    JSONArray failures = json.optJSONArray("failed_sources");
                    if (failures != null && failures.length() > 0) {
                        msg += "\n" + shorten(failures.optString(0, ""), 120);
                    }
                }
            }
            MaterialDialog.showAlert(this, title, msg, "好", null);
        });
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
        if (busy) return;
        super.onBackPressed();
    }
}
