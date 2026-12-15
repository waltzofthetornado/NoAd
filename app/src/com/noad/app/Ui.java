package com.noad.app;

import android.app.Activity;
import android.content.Context;
import android.content.res.ColorStateList;
import android.content.res.Configuration;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.Drawable;
import android.graphics.drawable.GradientDrawable;
import android.graphics.drawable.RippleDrawable;
import android.os.Build;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.Window;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

/** Shared drawing and layout helpers for the iOS-style NoAd interface. */
final class Ui {
    private Ui() {}

    static int dp(Context c, float v) {
        return Math.round(v * c.getResources().getDisplayMetrics().density);
    }

    static int color(Context c, int res) {
        return c.getColor(res);
    }

    static Typeface regular(Context c) {
        return Typeface.create("sans-serif", Typeface.NORMAL);
    }

    static Typeface medium(Context c) {
        return Typeface.create("sans-serif-medium", Typeface.NORMAL);
    }

    static Typeface bold(Context c) {
        return Typeface.create("sans-serif", Typeface.BOLD);
    }

    static Typeface semibold(Context c) {
        return Typeface.create("sans-serif-medium", Typeface.NORMAL);
    }

    static GradientDrawable rounded(Context c, int color, float radiusDp) {
        GradientDrawable g = new GradientDrawable();
        g.setShape(GradientDrawable.RECTANGLE);
        g.setColor(color);
        g.setCornerRadius(dp(c, radiusDp));
        return g;
    }

    static GradientDrawable gradient(Context c, int start, int end, float radiusDp) {
        GradientDrawable g = new GradientDrawable(GradientDrawable.Orientation.TL_BR,
                new int[]{start, end});
        g.setShape(GradientDrawable.RECTANGLE);
        g.setCornerRadius(dp(c, radiusDp));
        return g;
    }

    static Drawable ripple(Context c, int color) {
        return new RippleDrawable(ColorStateList.valueOf(color), null, null);
    }

    static LinearLayout card(Context c) {
        LinearLayout card = new LinearLayout(c);
        card.setOrientation(LinearLayout.VERTICAL);
        card.setBackground(rounded(c, color(c, R.color.card), 16));
        card.setClipToOutline(true);
        return card;
    }

    static TextView text(Context c, String value, float sizeSp, int colorRes, Typeface tf) {
        TextView tv = new TextView(c);
        tv.setText(value);
        tv.setTextSize(sizeSp);
        tv.setTextColor(color(c, colorRes));
        tv.setTypeface(tf);
        tv.setLineSpacing(dp(c, 1.5f), 1f);
        tv.setIncludeFontPadding(false);
        return tv;
    }

    static TextView sectionLabel(Context c, String title) {
        TextView tv = text(c, title, 13f, R.color.secondary, medium(c));
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        lp.leftMargin = dp(c, 4);
        lp.topMargin = dp(c, 22);
        lp.bottomMargin = dp(c, 8);
        tv.setLayoutParams(lp);
        return tv;
    }

    static View hairline(Context c) {
        View line = new View(c);
        line.setBackgroundColor(color(c, R.color.separator));
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, Math.max(1, dp(c, 0.5f)));
        lp.leftMargin = dp(c, 62);
        line.setLayoutParams(lp);
        return line;
    }

    static void addRow(LinearLayout card, View row, boolean first) {
        if (!first) {
            card.addView(hairline(card.getContext()));
        }
        card.addView(row);
    }

    static ImageView iconView(Context c, int iconRes, int tint, int sizeDp) {
        ImageView iv = new ImageView(c);
        iv.setImageResource(iconRes);
        iv.setImageTintList(ColorStateList.valueOf(tint));
        iv.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
        return iv;
    }

    static View iconTile(Context c, int iconRes, int bgColorRes) {
        FrameLayout tile = new FrameLayout(c);
        int size = dp(c, 30);
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(size, size);
        tile.setLayoutParams(lp);
        tile.setBackground(rounded(c, color(c, bgColorRes), 7.5f));
        ImageView icon = iconView(c, iconRes, Color.WHITE, 30);
        int pad = dp(c, 6);
        icon.setPadding(pad, pad, pad, pad);
        tile.addView(icon, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        return tile;
    }

    /**
     * Builds one settings row. Pass iconRes=0 for an icon-less row, trailing=null
     * for none. The row is vertical-centered and gets a pressed ripple when
     * clickable.
     */
    static LinearLayout row(Context c, int iconRes, int iconColorRes,
                            String title, String subtitle, View trailing,
                            boolean chevron, boolean enabled, View.OnClickListener onClick) {
        LinearLayout row = new LinearLayout(c);
        row.setOrientation(LinearLayout.HORIZONTAL);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setMinimumHeight(dp(c, 58));
        row.setPadding(dp(c, 16), dp(c, 10), dp(c, 14), dp(c, 10));
        if (iconRes != 0) {
            View tile = iconTile(c, iconRes, iconColorRes);
            LinearLayout.LayoutParams ilp = (LinearLayout.LayoutParams) tile.getLayoutParams();
            ilp.rightMargin = dp(c, 12);
            tile.setLayoutParams(ilp);
            row.addView(tile);
        }

        LinearLayout texts = new LinearLayout(c);
        texts.setOrientation(LinearLayout.VERTICAL);
        LinearLayout.LayoutParams tlp = new LinearLayout.LayoutParams(0,
                ViewGroup.LayoutParams.WRAP_CONTENT, 1f);
        texts.setLayoutParams(tlp);

        TextView titleView = text(c, title, 16f, R.color.label, regular(c));
        titleView.setMaxLines(2);
        texts.addView(titleView);

        if (subtitle != null && !subtitle.isEmpty()) {
            TextView sub = text(c, subtitle, 12.5f, R.color.secondary, regular(c));
            LinearLayout.LayoutParams slp = new LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
            slp.topMargin = dp(c, 3);
            sub.setLayoutParams(slp);
            sub.setMaxLines(2);
            sub.setEllipsize(android.text.TextUtils.TruncateAt.END);
            texts.addView(sub);
        }
        row.addView(texts);

        if (trailing != null) {
            LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
            lp.leftMargin = dp(c, 8);
            trailing.setLayoutParams(lp);
            row.addView(trailing);
        }
        if (chevron) {
            ImageView chev = iconView(c, R.drawable.ic_chevron_right, color(c, R.color.tertiary), 16);
            LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(dp(c, 16), dp(c, 16));
            lp.leftMargin = dp(c, trailing == null ? 4 : 2);
            chev.setLayoutParams(lp);
            row.addView(chev);
        }
        if (onClick != null) {
            row.setClickable(true);
            row.setFocusable(true);
            row.setForeground(ripple(c, color(c, R.color.pressed)));
            row.setOnClickListener(onClick);
        }
        row.setEnabled(enabled);
        if (!enabled) {
            row.setAlpha(0.45f);
            if (trailing != null) {
                trailing.setEnabled(false);
            }
        } else if (trailing != null) {
            trailing.setEnabled(true);
        }
        return row;
    }

    static LinearLayout statRow(Context c, String title, String value) {
        LinearLayout row = new LinearLayout(c);
        row.setOrientation(LinearLayout.HORIZONTAL);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setMinimumHeight(dp(c, 46));
        row.setPadding(dp(c, 16), dp(c, 11), dp(c, 16), dp(c, 11));

        TextView left = text(c, title, 15.5f, R.color.label, regular(c));
        left.setLayoutParams(new LinearLayout.LayoutParams(0,
                ViewGroup.LayoutParams.WRAP_CONTENT, 1f));
        row.addView(left);
        TextView right = text(c, value, 15.5f, R.color.secondary, semibold(c));
        row.addView(right);
        return row;
    }

    static TextView filledButton(Context c, String label, View.OnClickListener onClick) {
        TextView b = text(c, label, 15f, R.color.white, semibold(c));
        b.setGravity(Gravity.CENTER);
        b.setPadding(dp(c, 18), dp(c, 11), dp(c, 18), dp(c, 11));
        b.setBackground(rounded(c, color(c, R.color.blue), 12));
        b.setOnClickListener(onClick);
        b.setClickable(true);
        b.setFocusable(true);
        return b;
    }

    static void applySystemBars(Activity activity) {
        Window window = activity.getWindow();
        int bg = color(activity, R.color.bg);
        window.addFlags(android.view.WindowManager.LayoutParams.FLAG_DRAWS_SYSTEM_BAR_BACKGROUNDS);
        window.setStatusBarColor(bg);
        window.setNavigationBarColor(bg);
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            window.setNavigationBarDividerColor(bg);
        }
        boolean night = (activity.getResources().getConfiguration().uiMode
                & Configuration.UI_MODE_NIGHT_MASK) == Configuration.UI_MODE_NIGHT_YES;
        int flags = View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR | View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR;
        window.getDecorView().setSystemUiVisibility(night ? 0 : flags);
    }

    static boolean isNight(Context c) {
        return (c.getResources().getConfiguration().uiMode
                & Configuration.UI_MODE_NIGHT_MASK) == Configuration.UI_MODE_NIGHT_YES;
    }
}
