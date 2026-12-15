package com.noad.app;

import android.app.Activity;
import android.app.Dialog;
import android.content.pm.ApplicationInfo;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.graphics.Color;
import android.graphics.drawable.ColorDrawable;
import android.graphics.drawable.Drawable;
import android.os.Bundle;
import android.text.Editable;
import android.text.InputType;
import android.text.TextUtils;
import android.text.TextWatcher;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.inputmethod.EditorInfo;
import android.widget.AbsListView;
import android.widget.BaseAdapter;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ListView;
import android.widget.TextView;

import org.json.JSONArray;
import org.json.JSONObject;

import java.text.Collator;
import java.util.ArrayList;
import java.util.Collections;
import java.util.HashSet;
import java.util.List;
import java.util.Locale;
import java.util.Set;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/** Selects applications whose traffic bypasses NoAd's DNS and HTTPS filtering. */
public class AppExcludeActivity extends Activity {
    private static final int MAX_APPS = 4096;

    private static final class AppEntry {
        final String label;
        final String packageName;
        final Drawable icon;

        AppEntry(String label, String packageName, Drawable icon) {
            this.label = label;
            this.packageName = packageName;
            this.icon = icon;
        }
    }

    private static final class RowHolder {
        LinearLayout root;
        ImageView icon;
        TextView label;
        TextView packageName;
        IosSwitch toggle;
        View divider;
    }

    private final List<AppEntry> allApps = new ArrayList<>();
    private final List<AppEntry> visibleApps = new ArrayList<>();
    private final Set<String> selected = new HashSet<>();
    private final Set<String> initialSelected = new HashSet<>();

    private EditText searchEdit;
    private TextView emptyView;
    private TextView saveButton;
    private ListView listView;
    private AppListAdapter adapter;
    private ExecutorService appExecutor;
    private Dialog activeProgress;

    private boolean loading;
    private boolean saving;
    private boolean loaded;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        Ui.applySystemBars(this);
        appExecutor = Executors.newSingleThreadExecutor();
        buildUi();
        loadExcludedApps();
    }

    @Override
    protected void onDestroy() {
        dismissProgress();
        if (appExecutor != null) {
            appExecutor.shutdownNow();
            appExecutor = null;
        }
        super.onDestroy();
    }

    @Override
    public void onBackPressed() {
        if (saving) return;
        if (loaded && !selected.equals(initialSelected)) {
            IosDialog.showConfirm(this, "放弃更改？", "本次修改的排除应用还没有保存。",
                    "放弃", "继续编辑", true, this::finish);
            return;
        }
        super.onBackPressed();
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

        TextView title = Ui.text(this, "排除应用", 17f, R.color.label, Ui.semibold(this));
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
        saveButton.setOnClickListener(v -> save());
        saveButton.setEnabled(false);
        saveButton.setAlpha(0.35f);
        topBar.addView(saveButton, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT,
                Gravity.END | Gravity.CENTER_VERTICAL));

        outer.addView(topBar);

        View topLine = new View(this);
        topLine.setBackgroundColor(Ui.color(this, R.color.separator));
        outer.addView(topLine, new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, Math.max(1, Ui.dp(this, 0.5f))));

        TextView note = Ui.text(this,
                "所选应用不会经过 NoAd 的 DNS 与 HTTPS 透明过滤；系统级 Hosts 规则仍然生效。保存后立即应用。",
                12.5f, R.color.secondary, Ui.regular(this));
        note.setLineSpacing(Ui.dp(this, 2f), 1f);
        LinearLayout.LayoutParams noteLp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        noteLp.leftMargin = Ui.dp(this, 16);
        noteLp.rightMargin = Ui.dp(this, 16);
        noteLp.topMargin = Ui.dp(this, 12);
        noteLp.bottomMargin = Ui.dp(this, 10);
        outer.addView(note, noteLp);

        searchEdit = new EditText(this);
        searchEdit.setHint("搜索应用名称或包名");
        searchEdit.setSingleLine(true);
        searchEdit.setInputType(InputType.TYPE_CLASS_TEXT);
        searchEdit.setImeOptions(EditorInfo.IME_ACTION_SEARCH);
        searchEdit.setTextSize(15f);
        searchEdit.setTextColor(Ui.color(this, R.color.label));
        searchEdit.setHintTextColor(Ui.color(this, R.color.tertiary));
        searchEdit.setTypeface(Ui.regular(this));
        searchEdit.setGravity(Gravity.CENTER_VERTICAL);
        searchEdit.setBackground(Ui.rounded(this, Ui.color(this, R.color.card), 10));
        searchEdit.setPadding(Ui.dp(this, 14), Ui.dp(this, 11), Ui.dp(this, 14), Ui.dp(this, 11));
        LinearLayout.LayoutParams searchLp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        searchLp.leftMargin = Ui.dp(this, 16);
        searchLp.rightMargin = Ui.dp(this, 16);
        searchLp.bottomMargin = Ui.dp(this, 10);
        outer.addView(searchEdit, searchLp);
        searchEdit.addTextChangedListener(new TextWatcher() {
            @Override
            public void beforeTextChanged(CharSequence s, int start, int count, int after) {
            }

            @Override
            public void onTextChanged(CharSequence s, int start, int before, int count) {
            }

            @Override
            public void afterTextChanged(Editable s) {
                applyFilter();
            }
        });

        LinearLayout listCard = Ui.card(this);
        LinearLayout.LayoutParams cardLp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f);
        cardLp.leftMargin = Ui.dp(this, 16);
        cardLp.rightMargin = Ui.dp(this, 16);
        cardLp.bottomMargin = Ui.dp(this, 16);

        FrameLayout listHolder = new FrameLayout(this);
        listView = new ListView(this);
        listView.setBackground(null);
        listView.setDivider(null);
        listView.setClipToPadding(false);
        listView.setPadding(0, 0, 0, Ui.dp(this, 8));
        listView.setOverScrollMode(View.OVER_SCROLL_NEVER);
        listView.setSelector(new ColorDrawable(Color.TRANSPARENT));
        listHolder.addView(listView, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));

        emptyView = Ui.text(this, "没有可选择的已安装应用", 14f, R.color.secondary, Ui.regular(this));
        emptyView.setGravity(Gravity.CENTER);
        listHolder.addView(emptyView, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT,
                Gravity.CENTER));

        listCard.addView(listHolder, new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        outer.addView(listCard, cardLp);

        adapter = new AppListAdapter();
        listView.setAdapter(adapter);
        listView.setEmptyView(emptyView);

        setContentView(outer);
        updateSaveState();
    }

    private void loadExcludedApps() {
        if (loading || saving) return;
        loading = true;
        loaded = false;
        updateSaveState();
        dismissProgress();
        activeProgress = IosDialog.showProgress(this, "正在读取排除列表…");
        NoadModule.fetchExcludedApps((json, error) -> {
            if (isFinishing() || isDestroyed()) return;
            dismissProgress();
            if (error != null || json == null || !json.optBoolean("ok", false)) {
                loading = false;
                updateSaveState();
                String message = error != null ? error
                        : (json != null ? json.optString("error", "读取排除列表失败") : "读取排除列表失败");
                IosDialog.showAlert(this, "读取排除列表失败", message, "好", this::finish);
                return;
            }
            selected.clear();
            initialSelected.clear();
            JSONArray packages = json.optJSONArray("packages");
            if (packages != null) {
                for (int i = 0; i < packages.length(); i++) {
                    String pkg = packages.optString(i, "").trim();
                    if (!pkg.isEmpty()) {
                        selected.add(pkg);
                        initialSelected.add(pkg);
                    }
                }
            }
            loadInstalledApps();
        });
    }

    private void loadInstalledApps() {
        loading = true;
        updateSaveState();
        dismissProgress();
        activeProgress = IosDialog.showProgress(this, "正在读取应用列表…");
        final PackageManager pm = getPackageManager();
        final String selfPackage = getPackageName();
        if (appExecutor == null) appExecutor = Executors.newSingleThreadExecutor();
        appExecutor.execute(() -> {
            final List<AppEntry> found = new ArrayList<>();
            String scanError = null;
            try {
                List<PackageInfo> packages = pm.getInstalledPackages(0);
                if (packages != null) {
                    for (PackageInfo info : packages) {
                        if (info == null || info.packageName == null) continue;
                        String pkg = info.packageName;
                        if (pkg.equals(selfPackage)) continue;
                        ApplicationInfo app = info.applicationInfo;
                        String label = pkg;
                        Drawable icon = null;
                        if (app != null) {
                            try {
                                CharSequence loadedLabel = app.loadLabel(pm);
                                if (loadedLabel != null) label = loadedLabel.toString().trim();
                            } catch (Exception ignored) {
                            }
                            if (label.isEmpty()) label = pkg;
                            try {
                                icon = app.loadIcon(pm);
                            } catch (Exception ignored) {
                            }
                        }
                        found.add(new AppEntry(label, pkg, icon));
                        if (found.size() >= MAX_APPS) break;
                    }
                }
                final Collator collator = Collator.getInstance(Locale.getDefault());
                Collections.sort(found, (a, b) -> {
                    int compared = collator.compare(a.label, b.label);
                    if (compared != 0) return compared;
                    return a.packageName.compareTo(b.packageName);
                });
            } catch (Exception e) {
                scanError = "读取应用列表失败：" + e.getMessage();
            }
            final String errorText = scanError;
            runOnUiThread(() -> {
                if (isFinishing() || isDestroyed()) return;
                dismissProgress();
                loading = false;
                loaded = true;
                allApps.clear();
                allApps.addAll(found);
                Set<String> installed = new HashSet<>();
                for (AppEntry entry : allApps) installed.add(entry.packageName);
                selected.retainAll(installed);
                initialSelected.retainAll(installed);
                applyFilter();
                updateSaveState();
                if (errorText != null) {
                    IosDialog.showAlert(this, "读取应用列表失败", errorText, "好", null);
                }
            });
        });
    }

    private void applyFilter() {
        if (searchEdit == null || adapter == null) return;
        String query = searchEdit.getText().toString().trim().toLowerCase(Locale.ROOT);
        visibleApps.clear();
        for (AppEntry entry : allApps) {
            if (query.isEmpty()
                    || entry.label.toLowerCase(Locale.ROOT).contains(query)
                    || entry.packageName.toLowerCase(Locale.ROOT).contains(query)) {
                visibleApps.add(entry);
            }
        }
        adapter.notifyDataSetChanged();
        if (emptyView != null) {
            emptyView.setText(query.isEmpty() ? "没有可选择的已安装应用" : "没有找到匹配的应用");
        }
    }

    private void updateSaveState() {
        if (saveButton == null) return;
        boolean canSave = loaded && !loading && !saving && !selected.equals(initialSelected);
        saveButton.setEnabled(canSave);
        saveButton.setAlpha(canSave ? 1f : 0.35f);
    }

    private void save() {
        if (loading || saving || !loaded) return;
        saving = true;
        updateSaveState();
        dismissProgress();
        activeProgress = IosDialog.showProgress(this, "正在保存…");
        JSONArray packages = new JSONArray();
        for (AppEntry entry : allApps) {
            if (selected.contains(entry.packageName)) packages.put(entry.packageName);
        }
        NoadModule.saveExcludedApps(this, packages, (json, error) -> {
            if (isFinishing() || isDestroyed()) return;
            dismissProgress();
            saving = false;
            if (error != null || json == null || !json.optBoolean("ok", false)) {
                String message = error != null ? error
                        : (json != null ? json.optString("error", "保存排除列表失败") : "保存排除列表失败");
                updateSaveState();
                IosDialog.showAlert(this, "保存失败", message, "好", null);
                return;
            }
            initialSelected.clear();
            initialSelected.addAll(selected);
            updateSaveState();
            setResult(RESULT_OK);
            finish();
        });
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

    private final class AppListAdapter extends BaseAdapter {
        @Override
        public int getCount() {
            return visibleApps.size();
        }

        @Override
        public Object getItem(int position) {
            return visibleApps.get(position);
        }

        @Override
        public long getItemId(int position) {
            return position;
        }

        @Override
        public View getView(int position, View convertView, ViewGroup parent) {
            AppEntry entry = visibleApps.get(position);
            RowHolder holder;
            if (convertView == null) {
                LinearLayout root = new LinearLayout(AppExcludeActivity.this);
                root.setOrientation(LinearLayout.VERTICAL);
                root.setLayoutParams(new AbsListView.LayoutParams(
                        ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));

                LinearLayout line = new LinearLayout(AppExcludeActivity.this);
                line.setOrientation(LinearLayout.HORIZONTAL);
                line.setGravity(Gravity.CENTER_VERTICAL);
                line.setMinimumHeight(Ui.dp(AppExcludeActivity.this, 64));
                line.setPadding(Ui.dp(AppExcludeActivity.this, 14),
                        Ui.dp(AppExcludeActivity.this, 8),
                        Ui.dp(AppExcludeActivity.this, 14),
                        Ui.dp(AppExcludeActivity.this, 8));

                ImageView icon = new ImageView(AppExcludeActivity.this);
                icon.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
                LinearLayout.LayoutParams iconLp = new LinearLayout.LayoutParams(
                        Ui.dp(AppExcludeActivity.this, 40), Ui.dp(AppExcludeActivity.this, 40));
                iconLp.rightMargin = Ui.dp(AppExcludeActivity.this, 12);
                line.addView(icon, iconLp);

                LinearLayout texts = new LinearLayout(AppExcludeActivity.this);
                texts.setOrientation(LinearLayout.VERTICAL);
                texts.setLayoutParams(new LinearLayout.LayoutParams(
                        0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f));

                TextView label = Ui.text(AppExcludeActivity.this, "", 15.5f,
                        R.color.label, Ui.regular(AppExcludeActivity.this));
                label.setMaxLines(1);
                label.setEllipsize(TextUtils.TruncateAt.END);
                texts.addView(label);

                TextView packageName = Ui.text(AppExcludeActivity.this, "", 12.5f,
                        R.color.secondary, Ui.regular(AppExcludeActivity.this));
                packageName.setMaxLines(1);
                packageName.setEllipsize(TextUtils.TruncateAt.END);
                LinearLayout.LayoutParams packageLp = new LinearLayout.LayoutParams(
                        ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
                packageLp.topMargin = Ui.dp(AppExcludeActivity.this, 3);
                texts.addView(packageName, packageLp);
                line.addView(texts);

                IosSwitch toggle = new IosSwitch(AppExcludeActivity.this);
                LinearLayout.LayoutParams toggleLp = new LinearLayout.LayoutParams(
                        ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
                toggleLp.leftMargin = Ui.dp(AppExcludeActivity.this, 8);
                line.addView(toggle, toggleLp);

                root.addView(line, new LinearLayout.LayoutParams(
                        ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));

                View divider = new View(AppExcludeActivity.this);
                divider.setBackgroundColor(Ui.color(AppExcludeActivity.this, R.color.separator));
                LinearLayout.LayoutParams dividerLp = new LinearLayout.LayoutParams(
                        ViewGroup.LayoutParams.MATCH_PARENT, Math.max(1, Ui.dp(AppExcludeActivity.this, 0.5f)));
                dividerLp.leftMargin = Ui.dp(AppExcludeActivity.this, 64);
                root.addView(divider, dividerLp);

                holder = new RowHolder();
                holder.root = root;
                holder.icon = icon;
                holder.label = label;
                holder.packageName = packageName;
                holder.toggle = toggle;
                holder.divider = divider;
                root.setTag(holder);
                convertView = root;
            } else {
                holder = (RowHolder) convertView.getTag();
            }

            holder.label.setText(entry.label);
            holder.packageName.setText(entry.packageName);
            Drawable icon = entry.icon;
            if (icon == null) {
                try {
                    icon = getPackageManager().getDefaultActivityIcon();
                } catch (Exception ignored) {
                }
            }
            holder.icon.setImageDrawable(icon);
            holder.toggle.setOnCheckedChangeListener(null);
            holder.toggle.setChecked(selected.contains(entry.packageName));
            holder.toggle.setContentDescription("排除 " + entry.label);
            holder.toggle.setOnCheckedChangeListener((view, isChecked) -> {
                if (isChecked) {
                    selected.add(entry.packageName);
                } else {
                    selected.remove(entry.packageName);
                }
                updateSaveState();
            });
            holder.divider.setVisibility(position == visibleApps.size() - 1
                    ? View.GONE : View.VISIBLE);
            holder.root.setOnClickListener(v -> holder.toggle.performClick());
            holder.root.setClickable(true);
            holder.root.setFocusable(true);
            holder.root.setForeground(Ui.ripple(AppExcludeActivity.this,
                    Ui.color(AppExcludeActivity.this, R.color.pressed)));
            return convertView;
        }
    }
}
