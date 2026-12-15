package com.noad.app;

import android.app.Activity;
import android.app.Dialog;
import android.content.Context;
import android.graphics.Color;
import android.graphics.drawable.ColorDrawable;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.Window;
import android.view.WindowManager;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ProgressBar;
import android.widget.ScrollView;
import android.widget.TextView;

/** Small iOS-inspired alert/action-sheet helpers built from plain views. */
final class IosDialog {
    interface ChoiceListener {
        void onChoice(int index);
    }

    private IosDialog() {}

    /** Scroll view whose height is capped so long notes scroll inside the alert. */
    private static final class CappedScrollView extends ScrollView {
        private final int maxHeight;

        CappedScrollView(Context c, int maxHeight) {
            super(c);
            this.maxHeight = maxHeight;
            setVerticalScrollBarEnabled(true);
            setScrollbarFadingEnabled(false);
            setFillViewport(false);
        }

        @Override
        protected void onMeasure(int widthMeasureSpec, int heightMeasureSpec) {
            super.onMeasure(widthMeasureSpec,
                    View.MeasureSpec.makeMeasureSpec(maxHeight, View.MeasureSpec.AT_MOST));
        }
    }

    private static Dialog base(Activity activity) {
        Dialog dialog = new Dialog(activity);
        dialog.requestWindowFeature(Window.FEATURE_NO_TITLE);
        dialog.setCanceledOnTouchOutside(true);
        return dialog;
    }

    private static void transparentWindow(Dialog dialog, float dim) {
        Window window = dialog.getWindow();
        if (window == null) return;
        window.setBackgroundDrawable(new ColorDrawable(Color.TRANSPARENT));
        window.addFlags(WindowManager.LayoutParams.FLAG_DIM_BEHIND);
        WindowManager.LayoutParams lp = window.getAttributes();
        lp.dimAmount = dim;
        window.setAttributes(lp);
    }

    private static LinearLayout panel(Context c) {
        LinearLayout panel = new LinearLayout(c);
        panel.setOrientation(LinearLayout.VERTICAL);
        panel.setBackground(Ui.rounded(c, Ui.color(c, R.color.dialog_bg), 16));
        panel.setClipToOutline(true);
        return panel;
    }

    private static TextView button(Activity a, String label, boolean destructive, boolean bold,
                                   View.OnClickListener onClick) {
        TextView b = Ui.text(a, label, 17f, destructive ? R.color.red : R.color.blue,
                bold ? Ui.semibold(a) : Ui.regular(a));
        b.setGravity(Gravity.CENTER);
        b.setMinHeight(Ui.dp(a, 50));
        b.setPadding(Ui.dp(a, 10), 0, Ui.dp(a, 10), 0);
        b.setClickable(true);
        b.setFocusable(true);
        b.setForeground(Ui.ripple(a, Ui.color(a, R.color.pressed_dialog)));
        b.setOnClickListener(onClick);
        return b;
    }

    private static View hLine(Context c) {
        View v = new View(c);
        v.setBackgroundColor(Ui.color(c, R.color.dialog_separator));
        v.setLayoutParams(new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, Math.max(1, Ui.dp(c, 0.5f))));
        return v;
    }

    private static View vLine(Context c) {
        View v = new View(c);
        v.setBackgroundColor(Ui.color(c, R.color.dialog_separator));
        v.setLayoutParams(new LinearLayout.LayoutParams(
                Math.max(1, Ui.dp(c, 0.5f)), ViewGroup.LayoutParams.MATCH_PARENT));
        return v;
    }

    private static LinearLayout infoRow(Context c, String label, String value) {
        LinearLayout row = new LinearLayout(c);
        row.setOrientation(LinearLayout.HORIZONTAL);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setMinimumHeight(Ui.dp(c, 40));
        row.setPadding(0, Ui.dp(c, 4), 0, Ui.dp(c, 4));

        TextView labelView = Ui.text(c, label, 13f, R.color.secondary, Ui.regular(c));
        labelView.setLayoutParams(new LinearLayout.LayoutParams(0,
                ViewGroup.LayoutParams.WRAP_CONTENT, 0.36f));
        row.addView(labelView);

        String shown = value == null || value.trim().isEmpty() ? "未知" : value.trim();
        TextView valueView = Ui.text(c, shown, 13f, R.color.label, Ui.regular(c));
        valueView.setGravity(Gravity.END);
        valueView.setLineSpacing(Ui.dp(c, 2f), 1f);
        valueView.setLayoutParams(new LinearLayout.LayoutParams(0,
                ViewGroup.LayoutParams.WRAP_CONTENT, 0.64f));
        row.addView(valueView);
        return row;
    }

    private static LinearLayout header(Activity a, String title, String message, boolean center) {
        LinearLayout h = new LinearLayout(a);
        h.setOrientation(LinearLayout.VERTICAL);
        h.setPadding(Ui.dp(a, 20), Ui.dp(a, 20), Ui.dp(a, 20), Ui.dp(a, 16));
        if (title != null && !title.isEmpty()) {
            TextView t = Ui.text(a, title, 17f, R.color.label, Ui.semibold(a));
            t.setGravity(center ? Gravity.CENTER : Gravity.START);
            t.setLineSpacing(0, 1f);
            h.addView(t);
        }
        if (message != null && !message.isEmpty()) {
            TextView m = Ui.text(a, message, 13f, R.color.secondary, Ui.regular(a));
            m.setGravity(center ? Gravity.CENTER : Gravity.START);
            m.setLineSpacing(Ui.dp(a, 2), 1f);
            LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
            if (title != null && !title.isEmpty()) lp.topMargin = Ui.dp(a, 6);
            m.setLayoutParams(lp);
            h.addView(m);
        }
        return h;
    }

    private static void showFloating(Dialog dialog, int widthPx, int gravity) {
        dialog.show();
        Window window = dialog.getWindow();
        if (window == null) return;
        WindowManager.LayoutParams lp = window.getAttributes();
        lp.width = widthPx;
        lp.height = ViewGroup.LayoutParams.WRAP_CONTENT;
        lp.gravity = gravity;
        window.setAttributes(lp);
    }

    private static int alertWidth(Activity a) {
        int screen = a.getResources().getDisplayMetrics().widthPixels;
        return Math.min(Ui.dp(a, 292), screen - Ui.dp(a, 40));
    }

    static void showAlert(Activity a, String title, String message, String buttonLabel, Runnable onOk) {
        if (a.isFinishing()) return;
        final Dialog dialog = base(a);
        LinearLayout panel = panel(a);
        panel.addView(header(a, title, message, true));
        panel.addView(hLine(a));
        final boolean[] handled = new boolean[]{false};
        View.OnClickListener click = v -> {
            handled[0] = true;
            dialog.dismiss();
            if (onOk != null) onOk.run();
        };
        panel.addView(button(a, buttonLabel == null ? "好" : buttonLabel, false, false, click));
        // If the alert is dismissed with Back or an outside tap, still run its
        // follow-up (usually loading fresh state). iOS alerts behave as a
        // required acknowledgement, so no code path should silently skip it.
        dialog.setOnDismissListener(d -> {
            if (!handled[0]) {
                handled[0] = true;
                if (onOk != null) onOk.run();
            }
        });
        dialog.setContentView(panel);
        transparentWindow(dialog, 0.35f);
        showFloating(dialog, alertWidth(a), Gravity.CENTER);
    }

    static void showConfirm(Activity a, String title, String message, String positiveLabel,
                            String negativeLabel, boolean destructive, Runnable onConfirm) {
        if (a.isFinishing()) return;
        final Dialog dialog = base(a);
        LinearLayout panel = panel(a);
        panel.addView(header(a, title, message, true));
        panel.addView(hLine(a));

        LinearLayout buttons = new LinearLayout(a);
        buttons.setOrientation(LinearLayout.HORIZONTAL);

        TextView negative = button(a, negativeLabel == null ? "取消" : negativeLabel, false, true, v -> dialog.dismiss());
        negative.setLayoutParams(new LinearLayout.LayoutParams(0, Ui.dp(a, 50), 1f));
        buttons.addView(negative);
        buttons.addView(vLine(a));
        TextView positive = button(a, positiveLabel == null ? "继续" : positiveLabel, destructive, true, v -> {
            dialog.dismiss();
            if (onConfirm != null) onConfirm.run();
        });
        positive.setLayoutParams(new LinearLayout.LayoutParams(0, Ui.dp(a, 50), 1f));
        buttons.addView(positive);
        panel.addView(buttons);

        dialog.setContentView(panel);
        transparentWindow(dialog, 0.35f);
        showFloating(dialog, alertWidth(a), Gravity.CENTER);
    }

    /**
     * Update-available dialog. Shows only the current version, latest version,
     * installer name and the complete release notes in a scrollable area.
     */
    static void showUpdate(Activity a, String currentVersion, String latestVersion,
                           String installer, String notes, Runnable onDownload) {
        if (a.isFinishing()) return;
        final Dialog dialog = base(a);
        LinearLayout panel = panel(a);
        panel.addView(header(a, "发现新版本", null, true));
        panel.addView(hLine(a));

        LinearLayout info = new LinearLayout(a);
        info.setOrientation(LinearLayout.VERTICAL);
        info.setPadding(Ui.dp(a, 20), Ui.dp(a, 14), Ui.dp(a, 20), Ui.dp(a, 8));
        info.addView(infoRow(a, "当前版本", currentVersion));
        info.addView(infoRow(a, "最新版本", latestVersion));
        info.addView(infoRow(a, "更新包", installer));
        panel.addView(info);

        panel.addView(hLine(a));

        LinearLayout notesArea = new LinearLayout(a);
        notesArea.setOrientation(LinearLayout.VERTICAL);
        notesArea.setPadding(Ui.dp(a, 20), Ui.dp(a, 12), Ui.dp(a, 20), Ui.dp(a, 14));
        notesArea.addView(Ui.text(a, "更新说明", 13f, R.color.secondary, Ui.regular(a)));

        CappedScrollView scroll = new CappedScrollView(a, Ui.dp(a, 220));
        LinearLayout.LayoutParams slp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        slp.topMargin = Ui.dp(a, 8);
        scroll.setLayoutParams(slp);
        scroll.setBackground(Ui.rounded(a, Ui.color(a, R.color.fill), 9));
        scroll.setScrollBarStyle(View.SCROLLBARS_INSIDE_OVERLAY);

        String body = notes == null ? "" : notes.trim();
        if (body.isEmpty()) body = "暂无更新说明";
        TextView notesView = Ui.text(a, body, 13f, R.color.label, Ui.regular(a));
        notesView.setLineSpacing(Ui.dp(a, 2f), 1f);
        notesView.setPadding(Ui.dp(a, 12), Ui.dp(a, 10), Ui.dp(a, 12), Ui.dp(a, 10));
        scroll.addView(notesView, new ScrollView.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));
        notesArea.addView(scroll);
        panel.addView(notesArea);

        TextView manualHint = Ui.text(a,
                "下载后会保存到 Download/NoAd，请在 Magisk / KernelSU 中手动刷入；应用不会自动安装。",
                12f, R.color.secondary, Ui.regular(a));
        manualHint.setLineSpacing(Ui.dp(a, 1.5f), 1f);
        manualHint.setPadding(Ui.dp(a, 20), Ui.dp(a, 2), Ui.dp(a, 20), Ui.dp(a, 12));
        panel.addView(manualHint);

        panel.addView(hLine(a));

        LinearLayout buttons = new LinearLayout(a);
        buttons.setOrientation(LinearLayout.HORIZONTAL);
        TextView later = button(a, "稍后", false, true, v -> dialog.dismiss());
        later.setLayoutParams(new LinearLayout.LayoutParams(0, Ui.dp(a, 50), 1f));
        buttons.addView(later);
        buttons.addView(vLine(a));
        TextView download = button(a, "下载更新包", false, true, v -> {
            dialog.dismiss();
            if (onDownload != null) onDownload.run();
        });
        download.setLayoutParams(new LinearLayout.LayoutParams(0, Ui.dp(a, 50), 1f));
        buttons.addView(download);
        panel.addView(buttons);

        dialog.setContentView(panel);
        transparentWindow(dialog, 0.35f);
        showFloating(dialog, alertWidth(a), Gravity.CENTER);
    }

    /**
     * Bottom action sheet. selectedIndex < 0 means no check mark. Listener gets
     * -1 when the user taps Cancel.
     */
    static void showActionSheet(Activity a, String title, String message, String[] options,
                                int selectedIndex, ChoiceListener listener) {
        if (a.isFinishing()) return;
        final Dialog dialog = base(a);
        dialog.setCanceledOnTouchOutside(true);

        LinearLayout root = new LinearLayout(a);
        root.setOrientation(LinearLayout.VERTICAL);
        root.setPadding(Ui.dp(a, 8), Ui.dp(a, 8), Ui.dp(a, 8), Ui.dp(a, 8));

        LinearLayout sheet = panel(a);
        if ((title != null && !title.isEmpty()) || (message != null && !message.isEmpty())) {
            LinearLayout h = new LinearLayout(a);
            h.setOrientation(LinearLayout.VERTICAL);
            h.setGravity(Gravity.CENTER);
            h.setPadding(Ui.dp(a, 18), Ui.dp(a, 15), Ui.dp(a, 18), Ui.dp(a, 11));
            if (title != null && !title.isEmpty()) {
                TextView t = Ui.text(a, title, 13f, R.color.secondary, Ui.semibold(a));
                t.setGravity(Gravity.CENTER);
                h.addView(t);
            }
            if (message != null && !message.isEmpty()) {
                TextView m = Ui.text(a, message, 12.5f, R.color.secondary, Ui.regular(a));
                m.setGravity(Gravity.CENTER);
                m.setLineSpacing(Ui.dp(a, 2), 1f);
                LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                        ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
                if (title != null && !title.isEmpty()) lp.topMargin = Ui.dp(a, 4);
                m.setLayoutParams(lp);
                h.addView(m);
            }
            sheet.addView(h);
        }
        if (options != null) {
            for (int i = 0; i < options.length; i++) {
                final int index = i;
                if (sheet.getChildCount() > 0) sheet.addView(hLine(a));
                FrameLayout row = new FrameLayout(a);
                row.setClickable(true);
                row.setFocusable(true);
                row.setForeground(Ui.ripple(a, Ui.color(a, R.color.pressed_dialog)));
                TextView label = Ui.text(a, options[i], 18f, R.color.blue, Ui.regular(a));
                label.setGravity(Gravity.CENTER);
                row.addView(label, new FrameLayout.LayoutParams(
                        ViewGroup.LayoutParams.MATCH_PARENT, Ui.dp(a, 56)));
                if (i == selectedIndex) {
                    ImageView check = Ui.iconView(a, R.drawable.ic_check, Ui.color(a, R.color.blue), 18);
                    FrameLayout.LayoutParams clp = new FrameLayout.LayoutParams(
                            Ui.dp(a, 18), Ui.dp(a, 18), Gravity.END | Gravity.CENTER_VERTICAL);
                    clp.rightMargin = Ui.dp(a, 18);
                    row.addView(check, clp);
                }
                row.setOnClickListener(v -> {
                    dialog.dismiss();
                    if (listener != null) listener.onChoice(index);
                });
                sheet.addView(row, new LinearLayout.LayoutParams(
                        ViewGroup.LayoutParams.MATCH_PARENT, Ui.dp(a, 56)));
            }
        }
        root.addView(sheet);

        View spacer = new View(a);
        root.addView(spacer, new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, Ui.dp(a, 8)));

        LinearLayout cancelPanel = panel(a);
        TextView cancel = button(a, "取消", false, true, v -> {
            dialog.dismiss();
            if (listener != null) listener.onChoice(-1);
        });
        cancelPanel.addView(cancel, new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, Ui.dp(a, 56)));
        root.addView(cancelPanel);

        dialog.setContentView(root);
        transparentWindow(dialog, 0.35f);
        showFloating(dialog, ViewGroup.LayoutParams.MATCH_PARENT, Gravity.BOTTOM);
    }

    static Dialog showProgress(Activity a, String message) {
        if (a.isFinishing()) {
            return new Dialog(a);
        }
        Dialog dialog = base(a);
        dialog.setCancelable(false);
        dialog.setCanceledOnTouchOutside(false);
        LinearLayout panel = panel(a);
        panel.setPadding(Ui.dp(a, 26), Ui.dp(a, 24), Ui.dp(a, 26), Ui.dp(a, 22));
        panel.setGravity(Gravity.CENTER);

        ProgressBar bar = new ProgressBar(a, null, android.R.attr.progressBarStyle);
        bar.setIndeterminate(true);
        bar.setIndeterminateTintList(android.content.res.ColorStateList.valueOf(Ui.color(a, R.color.blue)));
        LinearLayout.LayoutParams blp = new LinearLayout.LayoutParams(Ui.dp(a, 32), Ui.dp(a, 32));
        blp.gravity = Gravity.CENTER_HORIZONTAL;
        panel.addView(bar, blp);

        TextView tv = Ui.text(a, message == null ? "请稍候…" : message, 14f, R.color.label, Ui.regular(a));
        tv.setGravity(Gravity.CENTER);
        LinearLayout.LayoutParams tlp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        tlp.gravity = Gravity.CENTER_HORIZONTAL;
        tlp.topMargin = Ui.dp(a, 14);
        panel.addView(tv, tlp);

        dialog.setContentView(panel);
        transparentWindow(dialog, 0.35f);
        showFloating(dialog, Math.min(Ui.dp(a, 240), a.getResources().getDisplayMetrics().widthPixels - Ui.dp(a, 48)), Gravity.CENTER);
        return dialog;
    }
}
