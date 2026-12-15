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
    private static final int MAX_SUBSCRIPTIONS = 64;

    private LinearLayout content;
    private TextView addButton;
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
        back.setOnClickListener(v -> onBackPressed());
        topBar.addView(back, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT,
                Gravity.START | Gravity.CENTER_VERTICAL));

        TextView title = Ui.text(this, "规则集订阅", 17f, R.color.label, Ui.semibold(this));
        title.setGravity(Gravity.CENTER);
        topBar.addView(title, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT,
                Gravity.CENTER));

        addButton = Ui.text(this, "添加", 17f, R.color.blue, Ui.semibold(this));
        addButton.setGravity(Gravity.CENTER);
        addButton.setPadding(Ui.dp(this, 10), Ui.dp(this, 8), Ui.dp(this, 4), Ui.dp(this, 8));
        addButton.setClickable(true);
        addButton.setFocusable(true);
        addButton.setForeground(Ui.ripple(this, Ui.color(this, R.color.pressed)));
        addButton.setOnClickListener(v -> {
            if (!busy) openEditor(-1);
        });
        topBar.addView(addButton, new FrameLayout.LayoutParams(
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
        if (addButton != null) {
            addButton.setEnabled(!busy);
            addButton.setAlpha(busy ? 0.35f : 1f);
        }
    }

    private void loadSubscriptions() {
        if (busy) return;
        setBusy(true);
        dismissProgress();
        activeProgress = IosDialog.showProgress(this, "正在读取订阅…");
        NoadModule.fetchSubscriptions((json, error) -> {
            if (isFinishing() || isDestroyed()) return;
            dismissProgress();
            setBusy(false);
            if (error != null || json == null || !json.optBoolean("ok", false)) {
                String msg = error != null ? error
                        : (json != null ? json.optString("error", "读取订阅失败") : "读取订阅失败");
                if (!loaded) {
                    IosDialog.showAlert(this, "读取订阅失败", msg, "好", this::finish);
                } else {
                    IosDialog.showAlert(this, "刷新订阅失败", msg, "好", null);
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

        TextView note = Ui.text(this,
                "外部规则集会在更新 Hosts 规则时下载并合并。每个规则集可以填写多个镜像地址，任意一个地址可用即可。"
                        + "保存或启停规则集后，请点击下方按钮立即更新 Hosts；更新失败时会保留上次缓存的远程规则。"
                        + "「常用规则集」由第三方公开维护，可一键添加，添加后仍可点击编辑镜像地址。",
                12.5f, R.color.secondary, Ui.regular(this));
        note.setLineSpacing(Ui.dp(this, 2f), 1f);
        LinearLayout.LayoutParams nlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        nlp.topMargin = Ui.dp(this, 16);
        nlp.bottomMargin = Ui.dp(this, 2);
        content.addView(note, nlp);

        if (subscriptions.length() == 0) {
            LinearLayout empty = Ui.card(this);
            LinearLayout.LayoutParams elp = new LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
            elp.topMargin = Ui.dp(this, 16);
            empty.setLayoutParams(elp);
            TextView emptyText = Ui.text(this,
                    "还没有外部规则集\n\n点击右上角「添加」创建订阅规则集，或从下方「常用规则集」一键添加。"
                            + "启用后，在更新 Hosts 规则时会自动下载并合并。",
                    14f, R.color.secondary, Ui.regular(this));
            emptyText.setGravity(Gravity.CENTER);
            emptyText.setLineSpacing(Ui.dp(this, 3f), 1f);
            emptyText.setPadding(Ui.dp(this, 20), Ui.dp(this, 28), Ui.dp(this, 20), Ui.dp(this, 28));
            empty.addView(emptyText, new LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));
            content.addView(empty);
        } else {
            content.addView(Ui.sectionLabel(this, "已订阅"));
            LinearLayout card = Ui.card(this);
            boolean first = true;
            for (int i = 0; i < subscriptions.length(); i++) {
                final int index = i;
                JSONObject item = subscriptions.optJSONObject(i);
                if (item == null) continue;
                String name = item.optString("name", "").trim();
                if (name.isEmpty()) name = "未命名规则集";
                JSONArray urls = item.optJSONArray("urls");
                int count = urls == null ? 0 : urls.length();
                boolean enabled = item.optBoolean("enabled", true);
                String subtitle = count + " 个订阅地址" + (enabled ? " · 点击编辑" : " · 已停用 · 点击编辑");

                IosSwitch toggle = new IosSwitch(this);
                toggle.setChecked(enabled, false);
                toggle.setContentDescription(name + (enabled ? " 已启用" : " 已停用"));
                toggle.setOnCheckedChangeListener((view, checked) -> toggleSubscription(index, checked));

                View row = Ui.row(this, R.drawable.ic_globe, R.color.blue, name, subtitle,
                        toggle, false, !busy, v -> openEditor(index));
                Ui.addRow(card, row, first);
                first = false;
            }
            content.addView(card);
        }

        content.addView(Ui.sectionLabel(this, "常用规则集"));
        LinearLayout presetCard = Ui.card(this);
        boolean presetFirst = true;
        for (final RulesetPresets.Preset preset : RulesetPresets.ALL) {
            boolean added = isPresetAdded(preset);
            TextView action = Ui.text(this, added ? "已添加" : "添加", 14f,
                    added ? R.color.tertiary : R.color.blue,
                    added ? Ui.regular(this) : Ui.semibold(this));
            action.setGravity(Gravity.CENTER);
            action.setMinWidth(Ui.dp(this, 52));
            action.setMinHeight(Ui.dp(this, 40));
            action.setPadding(Ui.dp(this, 8), Ui.dp(this, 6), Ui.dp(this, 8), Ui.dp(this, 6));
            action.setContentDescription(added ? preset.name + " 已添加" : "添加 " + preset.name);
            if (!added) {
                action.setClickable(true);
                action.setFocusable(true);
                action.setForeground(Ui.ripple(this, Ui.color(this, R.color.pressed)));
                action.setOnClickListener(v -> addPreset(preset));
            }
            View.OnClickListener rowClick = added ? null : v -> addPreset(preset);
            View row = Ui.row(this, R.drawable.ic_download, R.color.green, preset.name,
                    preset.description, action, false, !busy, rowClick);
            Ui.addRow(presetCard, row, presetFirst);
            presetFirst = false;
        }
        content.addView(presetCard);

        TextView updateButton = Ui.filledButton(this, "立即更新 Hosts 规则", v -> updateHosts());
        updateButton.setEnabled(!busy);
        updateButton.setAlpha(busy ? 0.5f : 1f);
        LinearLayout.LayoutParams ulp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        ulp.topMargin = Ui.dp(this, 22);
        content.addView(updateButton, ulp);
    }

    private void openEditor(int index) {
        if (busy) return;
        Intent intent = new Intent(this, SubscriptionEditActivity.class);
        if (index >= 0) {
            JSONObject item = subscriptions.optJSONObject(index);
            if (item == null) return;
            intent.putExtra("index", index);
            intent.putExtra("item", item.toString());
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
        activeProgress = IosDialog.showProgress(this, "正在保存订阅…");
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
            IosDialog.showAlert(this, "保存订阅失败", msg, "好", null);
        });
    }

    private void addPreset(final RulesetPresets.Preset preset) {
        if (busy || preset == null) return;
        JSONArray payload = copySubscriptions();
        if (payload == null) return;
        if (isPresetAdded(payload, preset)) {
            renderList();
            return;
        }
        if (payload.length() >= MAX_SUBSCRIPTIONS) {
            IosDialog.showAlert(this, "无法添加规则集",
                    "最多只能保存 " + MAX_SUBSCRIPTIONS + " 个规则集，请先删除不用的规则集。",
                    "好", null);
            return;
        }
        try {
            JSONObject item = new JSONObject();
            item.put("name", preset.name);
            JSONArray urls = new JSONArray();
            for (String url : preset.urls) {
                urls.put(url);
            }
            item.put("urls", urls);
            item.put("enabled", true);
            payload.put(item);
        } catch (Exception e) {
            IosDialog.showAlert(this, "无法添加规则集", "规则集数据无效。", "好", null);
            return;
        }

        setBusy(true);
        dismissProgress();
        activeProgress = IosDialog.showProgress(this, "正在添加规则集…");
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
            IosDialog.showAlert(this, "添加规则集失败", msg, "好", null);
        });
    }

    private boolean isPresetAdded(RulesetPresets.Preset preset) {
        return isPresetAdded(subscriptions, preset);
    }

    private static boolean isPresetAdded(JSONArray list, RulesetPresets.Preset preset) {
        if (list == null || preset == null) return false;
        for (int i = 0; i < list.length(); i++) {
            JSONObject item = list.optJSONObject(i);
            if (item == null) continue;
            if (preset.name.equalsIgnoreCase(item.optString("name", "").trim())) return true;
            JSONArray urls = item.optJSONArray("urls");
            if (urls == null) continue;
            for (int j = 0; j < urls.length(); j++) {
                String url = urls.optString(j, "").trim();
                if (url.isEmpty()) continue;
                for (String presetUrl : preset.urls) {
                    if (presetUrl.equals(url)) return true;
                }
            }
        }
        return false;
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
        activeProgress = IosDialog.showProgress(this, "正在下载并合并规则…");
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
                msg = "共 " + domains + " 个域名。";
                if (failed > 0) {
                    msg += "\n有 " + failed + " 个规则源暂时不可用，已保留缓存中的旧规则。";
                    JSONArray failures = json.optJSONArray("failed_sources");
                    if (failures != null && failures.length() > 0) {
                        msg += "\n" + shorten(failures.optString(0, ""), 120);
                    }
                }
            }
            IosDialog.showAlert(this, title, msg, "好", null);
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
