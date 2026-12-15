package com.noad.app;

import android.animation.ArgbEvaluator;
import android.animation.ValueAnimator;
import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Rect;
import android.graphics.RectF;
import android.os.Bundle;
import android.view.View;
import android.view.accessibility.AccessibilityEvent;
import android.view.accessibility.AccessibilityNodeInfo;
import android.view.animation.AccelerateDecelerateInterpolator;
import android.widget.Switch;

/** A compact iOS-style switch drawn by NoAd (no platform theme differences). */
final class IosSwitch extends View {
    interface OnCheckedChangeListener {
        void onCheckedChanged(IosSwitch view, boolean isChecked);
    }

    private boolean checked;
    private float fraction;
    private OnCheckedChangeListener listener;
    private ValueAnimator animator;

    private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final RectF rect = new RectF();
    private final ArgbEvaluator evaluator = new ArgbEvaluator();
    private final int trackOn;
    private final int trackOff;
    private final int thumbColor;
    private final float thumbInset;

    IosSwitch(Context context) {
        super(context);
        trackOn = context.getColor(R.color.switch_on);
        trackOff = context.getColor(R.color.switch_off);
        thumbColor = context.getColor(R.color.switch_thumb);
        thumbInset = Ui.dp(context, 2f);
        setClickable(true);
        setFocusable(true);
        setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_YES);
    }

    void setOnCheckedChangeListener(OnCheckedChangeListener listener) {
        this.listener = listener;
    }

    boolean isChecked() {
        return checked;
    }

    void setChecked(boolean checked) {
        setChecked(checked, false);
    }

    void setChecked(boolean checked, boolean animate) {
        if (this.checked == checked) {
            if (!animate) {
                cancelAnimator();
                fraction = checked ? 1f : 0f;
                invalidate();
            }
            return;
        }
        this.checked = checked;
        animateTo(checked ? 1f : 0f, animate && isAttachedToWindow());
    }

    private void animateTo(float target, boolean animate) {
        cancelAnimator();
        if (!animate) {
            fraction = target;
            invalidate();
            return;
        }
        animator = ValueAnimator.ofFloat(fraction, target);
        animator.setDuration(190);
        animator.setInterpolator(new AccelerateDecelerateInterpolator());
        animator.addUpdateListener(a -> {
            fraction = (float) a.getAnimatedValue();
            invalidate();
        });
        animator.start();
    }

    private void cancelAnimator() {
        if (animator != null) {
            animator.cancel();
            animator = null;
        }
    }

    private void toggleFromUser() {
        if (!isEnabled()) return;
        checked = !checked;
        animateTo(checked ? 1f : 0f, true);
        if (listener != null) {
            listener.onCheckedChanged(this, checked);
        }
        sendAccessibilityEvent(AccessibilityEvent.TYPE_VIEW_CLICKED);
    }

    @Override
    public boolean performClick() {
        super.performClick();
        toggleFromUser();
        return true;
    }

    @Override
    public boolean performAccessibilityAction(int action, Bundle arguments) {
        if (action == AccessibilityNodeInfo.ACTION_CLICK) {
            toggleFromUser();
            return true;
        }
        return super.performAccessibilityAction(action, arguments);
    }

    @Override
    public void onInitializeAccessibilityNodeInfo(AccessibilityNodeInfo info) {
        super.onInitializeAccessibilityNodeInfo(info);
        info.setClassName(Switch.class.getName());
        info.setCheckable(true);
        info.setChecked(checked);
    }

    @Override
    public void onInitializeAccessibilityEvent(AccessibilityEvent event) {
        super.onInitializeAccessibilityEvent(event);
        event.setClassName(Switch.class.getName());
        event.setChecked(checked);
    }

    @Override
    public CharSequence getAccessibilityClassName() {
        return Switch.class.getName();
    }

    @Override
    protected void onMeasure(int widthMeasureSpec, int heightMeasureSpec) {
        int w = resolveSize(Ui.dp(getContext(), 51), widthMeasureSpec);
        int h = resolveSize(Ui.dp(getContext(), 31), heightMeasureSpec);
        setMeasuredDimension(w, h);
    }

    @Override
    protected void onDetachedFromWindow() {
        super.onDetachedFromWindow();
        if (animator != null) {
            animator.cancel();
            animator = null;
            fraction = checked ? 1f : 0f;
        }
    }

    @Override
    public void getHitRect(Rect outRect) {
        // Expand the 31dp-high visual to a more forgiving touch target.
        int dh = Ui.dp(getContext(), 7);
        int dw = Ui.dp(getContext(), 4);
        outRect.set(getLeft() - dw, getTop() - dh, getRight() + dw, getBottom() + dh);
    }

    @Override
    protected void onDraw(Canvas canvas) {
        super.onDraw(canvas);
        float w = getWidth();
        float h = getHeight();
        float radius = h / 2f;
        rect.set(0, 0, w, h);

        int blended = (int) evaluator.evaluate(fraction, trackOff, trackOn);
        paint.setColor(blended);
        paint.setStyle(Paint.Style.FILL);
        canvas.drawRoundRect(rect, radius, radius, paint);

        float thumbRadius = h / 2f - thumbInset;
        float travel = w - 2f * thumbInset - 2f * thumbRadius;
        if (travel < 0) travel = 0;
        float cx = thumbInset + thumbRadius + travel * fraction;
        float cy = h / 2f;

        // Soft one-pixel-like shadow under the thumb.
        paint.setColor(0x26000000);
        canvas.drawCircle(cx, cy + Ui.dp(getContext(), 0.5f), thumbRadius + Ui.dp(getContext(), 0.35f), paint);
        paint.setColor(thumbColor);
        canvas.drawCircle(cx, cy, thumbRadius, paint);
    }
}
