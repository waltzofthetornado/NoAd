package com.noad.app;

import android.content.Context;
import android.content.res.ColorStateList;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

/**
 * HyperOS / Miuix style bottom navigation: a floating pill-shaped capsule with a tonal pill
 * behind the selected destination. The public surface (constructor, setSelectedIndex,
 * OnTabSelectedListener) is unchanged from the previous Material 3 implementation.
 */
final class MaterialNavigationBar extends LinearLayout {
    interface OnTabSelectedListener {
        void onTabSelected(int index);
    }

    private final ImageView[] icons;
    private final TextView[] labels;
    private final View[] indicators;
    private final LinearLayout[] items;
    private final OnTabSelectedListener listener;
    private int selectedIndex;

    MaterialNavigationBar(Context context, String[] titles, int[] iconRes,
                          int selectedIndex, OnTabSelectedListener listener) {
        super(context);
        if (titles == null || iconRes == null || titles.length != iconRes.length) {
            throw new IllegalArgumentException("titles and icons must have the same length");
        }
        this.listener = listener;
        this.selectedIndex = clamp(selectedIndex, titles.length);
        this.icons = new ImageView[titles.length];
        this.labels = new TextView[titles.length];
        this.indicators = new View[titles.length];
        this.items = new LinearLayout[titles.length];

        setOrientation(VERTICAL);
        setBackgroundColor(Ui.color(context, R.color.bg));
        // The capsule has side + bottom breathing room; its soft elevation shadow may extend
        // into that padding, so children are not clipped to the outer bounds.
        setClipChildren(false);
        setClipToPadding(false);
        int side = Ui.dp(context, 16);
        setPadding(side, Ui.dp(context, 4), side, Ui.dp(context, 10));

        // Floating capsule surface: card colour + hairline outline + gentle elevation.
        LinearLayout bar = new LinearLayout(context);
        bar.setOrientation(HORIZONTAL);
        bar.setGravity(Gravity.CENTER);
        bar.setBackground(Ui.outlined(context, R.color.card, R.color.outline_variant, 1f, 32f));
        bar.setClipToOutline(true);
        bar.setElevation(Ui.dp(context, 4));
        bar.setPadding(Ui.dp(context, 6), Ui.dp(context, 5),
                Ui.dp(context, 6), Ui.dp(context, 5));
        addView(bar, new LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));

        for (int i = 0; i < titles.length; i++) {
            final int index = i;
            LinearLayout item = new LinearLayout(context);
            item.setOrientation(VERTICAL);
            item.setGravity(Gravity.CENTER);
            item.setLayoutParams(new LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f));
            item.setMinimumHeight(Ui.dp(context, 55));
            item.setPadding(Ui.dp(context, 2), Ui.dp(context, 4),
                    Ui.dp(context, 2), Ui.dp(context, 6));
            item.setClickable(true);
            item.setFocusable(true);
            item.setContentDescription(titles[i]);
            item.setForeground(Ui.ripple(context, Ui.color(context, R.color.pressed)));

            FrameLayout indicator = new FrameLayout(context);
            indicator.setLayoutParams(new LayoutParams(Ui.dp(context, 58), Ui.dp(context, 30)));
            ImageView icon = Ui.iconView(context, iconRes[i],
                    Ui.color(context, R.color.secondary), 22);
            icon.setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_NO);
            indicator.addView(icon, new FrameLayout.LayoutParams(
                    Ui.dp(context, 22), Ui.dp(context, 22), Gravity.CENTER));

            TextView label = Ui.text(context, titles[i], 11.5f, R.color.tertiary, Ui.regular(context));
            label.setGravity(Gravity.CENTER);
            label.setSingleLine(true);
            label.setMaxLines(1);
            label.setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_NO);
            LinearLayout.LayoutParams labelLp = new LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
            labelLp.topMargin = Ui.dp(context, 2);

            item.addView(indicator);
            item.addView(label, labelLp);
            item.setOnClickListener(v -> {
                if (this.listener != null) {
                    this.listener.onTabSelected(index);
                }
            });
            bar.addView(item);
            this.items[index] = item;
            this.icons[index] = icon;
            this.labels[index] = label;
            this.indicators[index] = indicator;
        }
        updateSelection();
    }

    private static int clamp(int index, int count) {
        if (index < 0 || index >= count) return 0;
        return index;
    }

    void setSelectedIndex(int index) {
        if (index < 0 || index >= items.length || index == selectedIndex) return;
        selectedIndex = index;
        updateSelection();
    }

    private void updateSelection() {
        Context c = getContext();
        // Per-update lookup keeps the bar correct for any palette even if the parent activity
        // is reused without recreation.
        int selectedColor = Ui.color(c, R.color.blue);
        int unselectedIcon = Ui.color(c, R.color.secondary);
        int unselectedLabel = Ui.color(c, R.color.tertiary);
        for (int i = 0; i < items.length; i++) {
            boolean selected = i == selectedIndex;
            items[i].setSelected(selected);
            icons[i].setImageTintList(ColorStateList.valueOf(selected ? selectedColor : unselectedIcon));
            labels[i].setTextColor(selected ? selectedColor : unselectedLabel);
            labels[i].setTypeface(selected ? Ui.medium(c) : Ui.regular(c));
            indicators[i].setBackground(selected
                    ? Ui.rounded(c, Ui.color(c, R.color.secondary_container), 15f)
                    : null);
        }
    }
}
