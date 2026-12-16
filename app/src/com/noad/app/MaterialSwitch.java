package com.noad.app;

import android.animation.ArgbEvaluator;
import android.animation.ValueAnimator;
import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Path;
import android.graphics.Rect;
import android.graphics.RectF;
import android.os.Bundle;
import android.view.View;
import android.view.accessibility.AccessibilityEvent;
import android.view.accessibility.AccessibilityNodeInfo;
import android.view.animation.PathInterpolator;
import android.widget.Switch;

/** Material 3 style switch drawn by NoAd (no platform theme differences). */
final class MaterialSwitch extends View {
    interface OnCheckedChangeListener {
        void onCheckedChanged(MaterialSwitch view, boolean isChecked);
    }

    private boolean checked;
    private float fraction;
    private OnCheckedChangeListener listener;
    private ValueAnimator animator;

    private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final RectF rect = new RectF();
    private final Path checkPath = new Path();
    private final ArgbEvaluator evaluator = new ArgbEvaluator();
    private final int trackOn;
    private final int trackOff;
    private final int outline;
    private final int thumbOn;
    private final int thumbOff;
    private final int checkColor;

    MaterialSwitch(Context context) {
        super(context);
        trackOn = context.getColor(R.color.switch_track_on);
        trackOff = context.getColor(R.color.switch_track_off);
        outline = context.getColor(R.color.switch_outline);
        thumbOn = context.getColor(R.color.switch_thumb_on);
        thumbOff = context.getColor(R.color.switch_thumb_off);
        checkColor = context.getColor(R.color.switch_check);
        paint.setStrokeCap(Paint.Cap.ROUND);
        paint.setStrokeJoin(Paint.Join.ROUND);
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
        animator.setDuration(210);
        animator.setInterpolator(new PathInterpolator(0.4f, 0f, 0.2f, 1f));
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
        int w = resolveSize(Ui.dp(getContext(), 52), widthMeasureSpec);
        int h = resolveSize(Ui.dp(getContext(), 32), heightMeasureSpec);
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
        int dh = Ui.dp(getContext(), 6);
        int dw = Ui.dp(getContext(), 4);
        outRect.set(getLeft() - dw, getTop() - dh, getRight() + dw, getBottom() + dh);
    }

    @Override
    protected void onDraw(Canvas canvas) {
        super.onDraw(canvas);
        Context c = getContext();
        float w = getWidth();
        float h = getHeight();
        float radius = h / 2f;
        rect.set(0, 0, w, h);

        // Track fill.
        int track = (int) evaluator.evaluate(fraction, trackOff, trackOn);
        paint.setStyle(Paint.Style.FILL);
        paint.setColor(track);
        canvas.drawRoundRect(rect, radius, radius, paint);

        // Track outline fades out as the switch turns on.
        float outlineAlpha = 1f - fraction;
        if (outlineAlpha > 0.01f) {
            paint.setStyle(Paint.Style.STROKE);
            paint.setStrokeWidth(Math.max(1f, Ui.dp(c, 2f)));
            paint.setColor(withAlpha(outline, Math.round(outlineAlpha * 255f)));
            float inset = Ui.dp(c, 1f);
            rect.set(inset, inset, w - inset, h - inset);
            canvas.drawRoundRect(rect, radius - inset, radius - inset, paint);
        }

        // Thumb grows from 16dp to 24dp and travels to the end.
        float thumbRadius = Ui.dp(c, 8f) + Ui.dp(c, 4f) * fraction;
        float start = h / 2f;
        float end = w - h / 2f;
        float cx = start + (end - start) * fraction;
        float cy = h / 2f;
        paint.setStyle(Paint.Style.FILL);
        paint.setColor((int) evaluator.evaluate(fraction, thumbOff, thumbOn));
        canvas.drawCircle(cx, cy, thumbRadius, paint);

        // Material 3 check mark in the checked thumb.
        if (fraction > 0.45f) {
            float iconAlpha = Math.min(1f, (fraction - 0.45f) / 0.35f);
            float unit = Ui.dp(c, 1f);
            checkPath.reset();
            checkPath.moveTo(cx - 4.4f * unit, cy + 0.4f * unit);
            checkPath.lineTo(cx - 1.3f * unit, cy + 3.4f * unit);
            checkPath.lineTo(cx + 4.6f * unit, cy - 3.1f * unit);
            paint.setStyle(Paint.Style.STROKE);
            paint.setStrokeWidth(Ui.dp(c, 1.8f));
            paint.setColor(withAlpha(checkColor, Math.round(iconAlpha * 255f)));
            canvas.drawPath(checkPath, paint);
        }
    }

    private static int withAlpha(int color, int alpha) {
        return (color & 0x00FFFFFF) | ((Math.max(0, Math.min(255, alpha))) << 24);
    }
}
