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
import android.graphics.drawable.StateListDrawable;
import android.os.Build;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.Window;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

/** Shared drawing and layout helpers for the Material 3 inspired NoAd interface. */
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

    static GradientDrawable roundedTop(Context c, int color, float radiusDp) {
        GradientDrawable g = new GradientDrawable();
        g.setShape(GradientDrawable.RECTANGLE);
        g.setColor(color);
        float r = dp(c, radiusDp);
        g.setCornerRadii(new float[]{r, r, r, r, 0, 0, 0, 0});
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

    static Drawable outlined(Context c, int fillColorRes, int strokeColorRes,
                             float strokeDp, float radiusDp) {
        GradientDrawable g = rounded(c, color(c, fillColorRes), radiusDp);
        g.setStroke(Math.max(1, dp(c, strokeDp)), color(c, strokeColorRes));
        return g;
    }

    static Drawable fieldBackground(Context c) {
        StateListDrawable states = new StateListDrawable();
        states.addState(new int[]{android.R.attr.state_focused},
                outlined(c, R.color.card, R.color.blue, 2f, 12f));
        states.addState(new int[]{}, outlined(c, R.color.card, R.color.outline_variant, 1f, 12f));
        return states;
    }

    static LinearLayout card(Context c) {
        LinearLayout card = new LinearLayout(c);
        card.setOrientation(LinearLayout.VERTICAL);
        card.setBackground(rounded(c, color(c, R.color.card), 20));
        card.setClipToOutline(true);
        return card;
    }

    static LinearLayout actionGroup(Context c) {
        LinearLayout group = new LinearLayout(c);
        group.setOrientation(LinearLayout.VERTICAL);
        group.setBackground(rounded(c, color(c, R.color.surface_container), 16));
        group.setClipToOutline(true);
        return group;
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
        TextView tv = text(c, title, 13f, R.color.blue, medium(c));
        tv.setLetterSpacing(0.05f);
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
        lp.leftMargin = dp(c, 16);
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

    private static int withAlpha(int color, int alpha) {
        return (color & 0x00FFFFFF) | ((Math.max(0, Math.min(255, alpha))) << 24);
    }

    private static int blend(int foreground, int background) {
        int a = Color.alpha(foreground);
        int inv = 255 - a;
        int r = (Color.red(foreground) * a + Color.red(background) * inv) / 255;
        int g = (Color.green(foreground) * a + Color.green(background) * inv) / 255;
        int b = (Color.blue(foreground) * a + Color.blue(background) * inv) / 255;
        return Color.rgb(r, g, b);
    }

    static View iconTile(Context c, int iconRes, int bgColorRes) {
        FrameLayout tile = new FrameLayout(c);
        int size = dp(c, 40);
        tile.setLayoutParams(new LinearLayout.LayoutParams(size, size));
        int base = color(c, bgColorRes);
        float alpha = isNight(c) ? 0.24f : 0.12f;
        int container = blend(withAlpha(base, Math.round(alpha * 255f)), color(c, R.color.card));
        tile.setBackground(rounded(c, container, 12));
        ImageView icon = iconView(c, iconRes, base, 40);
        int pad = dp(c, 8);
        icon.setPadding(pad, pad, pad, pad);
        tile.addView(icon, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        return tile;
    }

    /**
     * Builds one Material list row. Pass iconRes=0 for an icon-less row,
     * trailing=null for none. A clickable row gets a ripple.
     */
    static LinearLayout row(Context c, int iconRes, int iconColorRes,
                            String title, String subtitle, View trailing,
                            boolean chevron, boolean enabled, View.OnClickListener onClick) {
        LinearLayout row = new LinearLayout(c);
        row.setOrientation(LinearLayout.HORIZONTAL);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setMinimumHeight(dp(c, 64));
        row.setPadding(dp(c, 16), dp(c, 10), dp(c, 12), dp(c, 10));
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

        TextView titleView = text(c, title, 16f, R.color.label, medium(c));
        titleView.setMaxLines(2);
        texts.addView(titleView);

        if (subtitle != null && !subtitle.isEmpty()) {
            TextView sub = text(c, subtitle, 13f, R.color.secondary, regular(c));
            LinearLayout.LayoutParams slp = new LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
            slp.topMargin = dp(c, 2);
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
            ImageView chev = iconView(c, R.drawable.ic_chevron_right, color(c, R.color.tertiary), 18);
            LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(dp(c, 18), dp(c, 18));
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
            row.setAlpha(0.38f);
            if (trailing != null) {
                trailing.setEnabled(false);
            }
        } else if (trailing != null) {
            trailing.setEnabled(true);
        }
        return row;
    }

    /**
     * Compact secondary row used inside an expanded protection option's action
     * group. The icon is tinted directly instead of using a large tonal tile.
     */
    static LinearLayout actionRow(Context c, int iconRes, String title, String subtitle,
                                  boolean chevron, boolean enabled, View.OnClickListener onClick) {
        LinearLayout row = new LinearLayout(c);
        row.setOrientation(LinearLayout.HORIZONTAL);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setMinimumHeight(dp(c, 52));
        row.setPadding(dp(c, 16), dp(c, 8), dp(c, 12), dp(c, 8));
        if (iconRes != 0) {
            ImageView icon = iconView(c, iconRes, color(c, R.color.blue), 20);
            LinearLayout.LayoutParams ilp = new LinearLayout.LayoutParams(dp(c, 20), dp(c, 20));
            ilp.rightMargin = dp(c, 12);
            row.addView(icon, ilp);
        }
        LinearLayout texts = new LinearLayout(c);
        texts.setOrientation(LinearLayout.VERTICAL);
        texts.setLayoutParams(new LinearLayout.LayoutParams(0,
                ViewGroup.LayoutParams.WRAP_CONTENT, 1f));
        TextView titleView = text(c, title, 14.5f, R.color.label, medium(c));
        texts.addView(titleView);
        if (subtitle != null && !subtitle.isEmpty()) {
            TextView sub = text(c, subtitle, 12.5f, R.color.secondary, regular(c));
            LinearLayout.LayoutParams slp = new LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
            slp.topMargin = dp(c, 1.5f);
            sub.setLayoutParams(slp);
            sub.setMaxLines(2);
            sub.setEllipsize(android.text.TextUtils.TruncateAt.END);
            texts.addView(sub);
        }
        row.addView(texts);
        if (chevron) {
            ImageView chev = iconView(c, R.drawable.ic_chevron_right, color(c, R.color.tertiary), 18);
            LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(dp(c, 18), dp(c, 18));
            lp.leftMargin = dp(c, 6);
            row.addView(chev, lp);
        }
        if (onClick != null) {
            row.setClickable(true);
            row.setFocusable(true);
            row.setForeground(ripple(c, color(c, R.color.pressed)));
            row.setOnClickListener(onClick);
        }
        row.setEnabled(enabled);
        if (!enabled) row.setAlpha(0.38f);
        return row;
    }

    static LinearLayout statRow(Context c, String title, String value) {
        LinearLayout row = new LinearLayout(c);
        row.setOrientation(LinearLayout.HORIZONTAL);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setMinimumHeight(dp(c, 48));
        row.setPadding(dp(c, 16), dp(c, 12), dp(c, 16), dp(c, 12));

        TextView left = text(c, title, 14.5f, R.color.secondary, regular(c));
        left.setLayoutParams(new LinearLayout.LayoutParams(0,
                ViewGroup.LayoutParams.WRAP_CONTENT, 1f));
        row.addView(left);
        TextView right = text(c, value, 17f, R.color.label, semibold(c));
        row.addView(right);
        return row;
    }

    static TextView filledButton(Context c, String label, View.OnClickListener onClick) {
        TextView b = text(c, label, 15f, R.color.on_primary, medium(c));
        b.setGravity(Gravity.CENTER);
        b.setMinHeight(dp(c, 44));
        b.setPadding(dp(c, 20), dp(c, 11), dp(c, 20), dp(c, 11));
        b.setBackground(rounded(c, color(c, R.color.blue), 22));
        b.setOnClickListener(onClick);
        b.setClickable(true);
        b.setFocusable(true);
        b.setForeground(ripple(c, color(c, R.color.pressed)));
        return b;
    }

    static TextView textButton(Context c, String label, View.OnClickListener onClick) {
        TextView b = text(c, label, 14f, R.color.blue, medium(c));
        b.setGravity(Gravity.CENTER);
        b.setMinHeight(dp(c, 40));
        b.setMinWidth(dp(c, 56));
        b.setPadding(dp(c, 12), dp(c, 8), dp(c, 12), dp(c, 8));
        b.setClickable(true);
        b.setFocusable(true);
        b.setForeground(ripple(c, color(c, R.color.pressed)));
        if (onClick != null) b.setOnClickListener(onClick);
        return b;
    }

    static ImageView iconButton(Context c, int iconRes, int tintRes, String description,
                                View.OnClickListener onClick) {
        ImageView iv = new ImageView(c);
        iv.setImageResource(iconRes);
        iv.setImageTintList(ColorStateList.valueOf(color(c, tintRes)));
        iv.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
        iv.setPadding(dp(c, 12), dp(c, 12), dp(c, 12), dp(c, 12));
        iv.setLayoutParams(new LinearLayout.LayoutParams(dp(c, 48), dp(c, 48)));
        iv.setContentDescription(description);
        iv.setClickable(true);
        iv.setFocusable(true);
        iv.setBackground(ripple(c, color(c, R.color.pressed)));
        iv.setOnClickListener(onClick);
        return iv;
    }

    /** Material top app bar without a centered title. The caller may append actions. */
    static LinearLayout topBar(Activity a, String title, boolean showBack) {
        LinearLayout bar = new LinearLayout(a);
        bar.setOrientation(LinearLayout.HORIZONTAL);
        bar.setGravity(Gravity.CENTER_VERTICAL);
        bar.setMinimumHeight(dp(a, 56));
        bar.setBackgroundColor(color(a, R.color.bg));
        bar.setPadding(dp(a, showBack ? 4 : 16), 0, dp(a, 8), 0);
        if (showBack) {
            ImageView back = iconButton(a, R.drawable.ic_arrow_back, R.color.label, "返回",
                    v -> a.onBackPressed());
            bar.addView(back);
        }
        TextView titleView = text(a, title, 22f, R.color.label, medium(a));
        titleView.setSingleLine(true);
        titleView.setEllipsize(android.text.TextUtils.TruncateAt.END);
        LinearLayout.LayoutParams tlp = new LinearLayout.LayoutParams(0,
                ViewGroup.LayoutParams.WRAP_CONTENT, 1f);
        if (showBack) tlp.leftMargin = dp(a, 0);
        titleView.setLayoutParams(tlp);
        bar.addView(titleView);
        return bar;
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
