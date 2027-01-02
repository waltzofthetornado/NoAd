package com.noad.app;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.view.MotionEvent;
import android.view.View;
import android.widget.TextView;
import java.util.Calendar;
import java.util.Locale;

/** Hourly counts only. Wide bars show all queries, narrow bars show the blocked subset. */
final class HourlyChart extends View {
    private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final StatusModel.Stats stats;
    private final TextView readout;
    private final int first, last;
    private int selected = -1;
    private long peak = 1;
    private final float unit;

    HourlyChart(Context context, StatusModel.Stats stats, TextView readout) {
        super(context);
        this.stats = stats;
        this.readout = readout;
        unit = getResources().getDisplayMetrics().density;
        Calendar clock = Calendar.getInstance();
        last = clock.get(Calendar.HOUR_OF_DAY);
        clock.setTimeInMillis(stats.since * 1000L);
        first = stats.since > 0 ? clock.get(Calendar.HOUR_OF_DAY) : 24;
        for (long value : stats.queries) peak = Math.max(peak, value);
        setClickable(true);
        setFocusable(true);
        setContentDescription("今日 DNS 趋势，点击查看每小时查询和拦截次数");
    }
    private void select(int h) {
        selected = h;
        String label = String.format(Locale.getDefault(), "%02d 时", h);
        readout.setText(h < first || h > last ? label + "  ·  暂无采样" :
                label + "  ·  查询 " + stats.queries[h] + "  ·  拦截 " + stats.blocks[h]);
        invalidate();
    }
    @Override public boolean onTouchEvent(MotionEvent e) {
        if (e.getActionMasked() == MotionEvent.ACTION_UP) {
            selected = Math.max(0, Math.min(23, (int)(24 * e.getX() / Math.max(1, getWidth()))));
            performClick();
        }
        return true;
    }
    @Override public boolean performClick() {
        super.performClick();
        select(selected < 0 ? last : selected);
        return true;
    }
    @Override protected void onDraw(Canvas canvas) {
        float w = getWidth(), step = w / 24f, base = getHeight() - 20 * unit;
        paint.setTextSize(11 * unit);
        paint.setColor(Ui.color(getContext(), R.color.separator));
        paint.setStrokeWidth(unit);
        for (int j = 0; j <= 2; j++) {
            float y = 5 * unit + (base - 5 * unit) * j / 2;
            canvas.drawLine(0, y, w, y, paint);
        }
        for (int i = first; i <= last; i++) {
            float x = (i + .5f) * step;
            for (int k = 0; k < 2; k++) {
                long v = k == 0 ? stats.queries[i] : stats.blocks[i];
                if (v == 0) continue;
                float top = base - Math.max(2 * unit, (base - 5 * unit) * v / peak);
                float r = step * (k == 0 ? .34f : .19f);
                paint.setColor(Ui.color(getContext(), k == 0 ? R.color.blue : R.color.orange));
                paint.setAlpha(i == selected || k == 1 ? 255 : 145);
                canvas.drawRoundRect(x-r,top,x+r,base,r,r,paint);
            }
        }
        paint.setColor(Ui.color(getContext(), R.color.secondary));
        for (int j = 0; j <= 4; j++) {
            paint.setTextAlign(j == 0 ? Paint.Align.LEFT : j == 4 ? Paint.Align.RIGHT : Paint.Align.CENTER);
            canvas.drawText(new String[]{"00", "06", "12", "18", "24"}[j], w*j/4, getHeight()-3*unit, paint);
        }
    }
}
