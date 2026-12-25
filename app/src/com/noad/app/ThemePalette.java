package com.noad.app;

import android.graphics.Color;
import android.util.SparseIntArray;

/**
 * Fully resolved colour roles for one (source, light/dark) pair.
 *
 * <p>Instances are created by {@link ThemeManager} and cached there; views must not mutate the
 * fields. Image resource ids (R.color.*) are mapped to role values once per palette so that all
 * existing Ui.color(context, R.color.x) call sites keep working after a runtime palette change.</p>
 */
final class ThemePalette {
    /** Xiaomi HyperOS default blue used as the fallback / first preset seed. */
    static final int HYPEROS_BLUE = 0xFF3482FF;

    int window;
    int surface;
    int surfaceContainerHigh;
    int surfaceHigh;
    int surfaceHighest;
    int onSurface;
    int onSurfaceVariant;
    int outline;
    int outlineVariant;
    int separator;

    int primary;
    int onPrimary;
    int primaryContainer;
    int onPrimaryContainer;
    int secondaryContainer;
    int onSecondaryContainer;

    int error;
    int onError;
    int errorContainer;
    int onErrorContainer;

    int pressed;
    int pressedDialog;
    int scrim;
    int dialogBg;
    int dialogSeparator;

    int heroOn;
    int heroSub;
    int heroBadge;
    int heroIcon;
    int heroStart;
    int heroEnd;
    int heroOffBg;
    int heroOffOn;
    int heroOffSub;
    int heroOffBadge;
    int heroOffIcon;
    int heroOffStart;
    int heroOffEnd;

    int switchTrackOn;
    int switchTrackOff;
    int switchThumbOn;
    int switchThumbOff;
    int switchOutline;
    int switchCheck;

    int success;
    int warning;
    int teal;
    int purple;
    int pink;
    int indigo;
    int yellow;

    /** Identity of the source + scheme, compared on resume to detect wallpaper/theme changes. */
    long fingerprint;

    private final SparseIntArray colorMap = new SparseIntArray();

    private ThemePalette() {
    }

    static ThemePalette fallback(boolean night) {
        return fromSeed(HYPEROS_BLUE, night);
    }

    /**
     * Builds a complete role set from one seed accent. Tones are selected by target relative
     * luminance (a compact approximation of HCT tonal palettes) so light/dark contrast stays
     * predictable for every hue, including yellow or low-chroma graphite seeds.
     */
    static ThemePalette fromSeed(int seed, boolean night) {
        float[] hsv = new float[3];
        Color.colorToHSV(seed | 0xFF000000, hsv);
        float hue = hsv[0];
        float sat = clamp(hsv[1], 0.02f, 1f);
        float accentSat = Math.min(sat, 0.82f);

        int primary;
        int onPrimary;
        int primaryContainer;
        int onPrimaryContainer;
        int secondaryContainer;
        int onSecondaryContainer;
        int window;
        int surface;
        int surfaceContainerHigh;
        int surfaceHigh;
        int surfaceHighest;
        int onSurface;
        int onSurfaceVariant;
        int outline;
        int outlineVariant;
        int separator;

        if (night) {
            primary = tone(hue, Math.min(sat * 0.72f, 0.62f), 0.52f);
            onPrimary = tone(hue, Math.min(sat * 0.50f, 0.50f), 0.035f);
            primaryContainer = tone(hue, Math.min(sat * 0.45f, 0.50f), 0.065f);
            onPrimaryContainer = tone(hue, Math.min(sat * 0.40f, 0.45f), 0.74f);
            secondaryContainer = tone(hue, Math.min(sat * 0.32f, 0.40f), 0.075f);
            onSecondaryContainer = tone(hue, Math.min(sat * 0.35f, 0.40f), 0.70f);
            window = tone(hue, Math.min(sat * 0.10f, 0.10f), 0.006f);
            surface = tone(hue, Math.min(sat * 0.08f, 0.08f), 0.014f);
            surfaceContainerHigh = tone(hue, Math.min(sat * 0.10f, 0.10f), 0.024f);
            surfaceHigh = tone(hue, Math.min(sat * 0.12f, 0.14f), 0.038f);
            surfaceHighest = tone(hue, Math.min(sat * 0.14f, 0.16f), 0.065f);
            onSurface = tone(hue, Math.min(sat * 0.08f, 0.08f), 0.84f);
            onSurfaceVariant = tone(hue, Math.min(sat * 0.12f, 0.16f), 0.52f);
            outline = tone(hue, Math.min(sat * 0.08f, 0.10f), 0.34f);
            outlineVariant = tone(hue, Math.min(sat * 0.10f, 0.12f), 0.085f);
            separator = tone(hue, Math.min(sat * 0.08f, 0.10f), 0.045f);
        } else {
            primary = tone(hue, accentSat, 0.16f);
            onPrimary = 0xFFFFFFFF;
            primaryContainer = tone(hue, Math.min(sat * 0.52f, 0.58f), 0.80f);
            onPrimaryContainer = tone(hue, Math.min(sat * 0.65f, 0.70f), 0.02f);
            secondaryContainer = tone(hue, Math.min(sat * 0.38f, 0.45f), 0.83f);
            onSecondaryContainer = tone(hue, Math.min(sat * 0.65f, 0.70f), 0.03f);
            window = tone(hue, Math.min(sat * 0.10f, 0.12f), 0.925f);
            surface = tone(hue, Math.min(sat * 0.06f, 0.08f), 0.985f);
            surfaceContainerHigh = tone(hue, Math.min(sat * 0.10f, 0.12f), 0.945f);
            surfaceHigh = tone(hue, Math.min(sat * 0.14f, 0.16f), 0.89f);
            surfaceHighest = tone(hue, Math.min(sat * 0.18f, 0.20f), 0.80f);
            onSurface = tone(hue, Math.min(sat * 0.10f, 0.12f), 0.015f);
            onSurfaceVariant = tone(hue, Math.min(sat * 0.14f, 0.18f), 0.12f);
            outline = tone(hue, Math.min(sat * 0.08f, 0.10f), 0.27f);
            outlineVariant = tone(hue, Math.min(sat * 0.10f, 0.12f), 0.78f);
            separator = tone(hue, Math.min(sat * 0.08f, 0.10f), 0.89f);
        }
        return assemble(night, primary, onPrimary, primaryContainer, onPrimaryContainer,
                secondaryContainer, onSecondaryContainer, window, surface,
                surfaceContainerHigh, surfaceHigh, surfaceHighest, onSurface, onSurfaceVariant,
                outline, outlineVariant, separator);
    }

    /** Builds all derived roles from the supplied core tones and binds R.color ids. */
    static ThemePalette assemble(boolean night, int primary, int onPrimary, int primaryContainer,
                                 int onPrimaryContainer, int secondaryContainer,
                                 int onSecondaryContainer, int window, int surface,
                                 int surfaceContainerHigh, int surfaceHigh, int surfaceHighest,
                                 int onSurface, int onSurfaceVariant, int outline,
                                 int outlineVariant, int separator) {
        ThemePalette p = new ThemePalette();
        p.window = window;
        p.surface = surface;
        p.surfaceContainerHigh = surfaceContainerHigh;
        p.surfaceHigh = surfaceHigh;
        p.surfaceHighest = surfaceHighest;
        p.onSurface = onSurface;
        p.onSurfaceVariant = onSurfaceVariant;
        p.outline = outline;
        p.outlineVariant = outlineVariant;
        p.separator = separator;

        p.primary = primary;
        p.onPrimary = onPrimary;
        p.primaryContainer = primaryContainer;
        p.onPrimaryContainer = onPrimaryContainer;
        p.secondaryContainer = secondaryContainer;
        p.onSecondaryContainer = onSecondaryContainer;

        if (night) {
            p.error = 0xFFF2B8B5;
            p.onError = 0xFF601410;
            p.errorContainer = 0xFF8C1D18;
            p.onErrorContainer = 0xFFF9DEDC;
            p.success = 0xFF5BD6A7;
            p.warning = 0xFFFFB35C;
            p.teal = 0xFF5AD6CF;
            p.purple = 0xFFB5A2FF;
            p.pink = 0xFFFF9AC4;
            p.indigo = 0xFF9BB2FF;
            p.yellow = 0xFFF2C14E;
        } else {
            p.error = 0xFFB3261E;
            p.onError = 0xFFFFFFFF;
            p.errorContainer = 0xFFF9DEDC;
            p.onErrorContainer = 0xFF410E0B;
            p.success = 0xFF1A9C6C;
            p.warning = 0xFFE07B00;
            p.teal = 0xFF12A8A0;
            p.purple = 0xFF7C5CFF;
            p.pink = 0xFFD9558F;
            p.indigo = 0xFF4B6BFF;
            p.yellow = 0xFFD9A100;
        }

        p.pressed = withAlpha(primary, night ? 0x33 : 0x24);
        p.pressedDialog = withAlpha(onSurface, night ? 0x24 : 0x1A);
        p.scrim = night ? 0x99000000 : 0x66000000;
        p.dialogBg = surface;
        p.dialogSeparator = outlineVariant;

        p.heroOn = onPrimaryContainer;
        p.heroSub = mix(onPrimaryContainer, primaryContainer, 0.88f);
        p.heroBadge = primary;
        p.heroIcon = onPrimary;
        p.heroStart = primaryContainer;
        p.heroEnd = mix(primary, primaryContainer, night ? 0.08f : 0.14f);
        p.heroOffBg = surfaceContainerHigh;
        p.heroOffOn = onSurface;
        p.heroOffSub = onSurfaceVariant;
        p.heroOffBadge = surfaceHighest;
        p.heroOffIcon = onSurfaceVariant;
        p.heroOffStart = surfaceContainerHigh;
        p.heroOffEnd = surfaceHigh;

        p.switchTrackOn = primary;
        p.switchTrackOff = mix(onSurfaceVariant, surface, night ? 0.12f : 0.22f);
        p.switchThumbOn = onPrimary;
        p.switchThumbOff = night ? 0xFFF5F6F8 : 0xFFFFFFFF;
        p.switchOutline = outlineVariant;
        p.switchCheck = primary;

        p.bindColors();
        return p;
    }

    /** Resolves an R.color.* id to this palette's value, or 0 when the id is not a role. */
    int argbForColorRes(int resId) {
        return colorMap.get(resId, 0);
    }

    private void bindColors() {
        put(R.color.bg, window);
        put(R.color.card, surface);
        put(R.color.surface_container, surfaceContainerHigh);
        put(R.color.fill, surfaceHigh);
        put(R.color.fill_strong, surfaceHighest);
        put(R.color.separator, separator);
        put(R.color.separator_opaque, outlineVariant);
        put(R.color.label, onSurface);
        put(R.color.secondary, onSurfaceVariant);
        put(R.color.tertiary, outline);
        put(R.color.outline, outline);
        put(R.color.outline_variant, outlineVariant);

        put(R.color.blue, primary);
        put(R.color.on_primary, onPrimary);
        put(R.color.primary_container, primaryContainer);
        put(R.color.on_primary_container, onPrimaryContainer);
        put(R.color.secondary_container, secondaryContainer);
        put(R.color.on_secondary_container, onSecondaryContainer);

        put(R.color.red, error);
        put(R.color.error_container, errorContainer);
        put(R.color.on_error_container, onErrorContainer);
        put(R.color.error_card, errorContainer);

        put(R.color.dialog_bg, dialogBg);
        put(R.color.dialog_separator, dialogSeparator);
        put(R.color.pressed, pressed);
        put(R.color.pressed_dialog, pressedDialog);
        put(R.color.scrim, scrim);

        put(R.color.hero_bg, primaryContainer);
        put(R.color.hero_on, heroOn);
        put(R.color.hero_sub, heroSub);
        put(R.color.hero_badge, heroBadge);
        put(R.color.hero_icon, heroIcon);
        put(R.color.hero_start, heroStart);
        put(R.color.hero_end, heroEnd);
        put(R.color.hero_tile, primary);
        put(R.color.hero_subtitle, heroSub);
        put(R.color.hero_off_bg, heroOffBg);
        put(R.color.hero_off_on, heroOffOn);
        put(R.color.hero_off_sub, heroOffSub);
        put(R.color.hero_off_badge, heroOffBadge);
        put(R.color.hero_off_icon, heroOffIcon);
        put(R.color.hero_off_start, heroOffStart);
        put(R.color.hero_off_end, heroOffEnd);

        put(R.color.switch_track_on, switchTrackOn);
        put(R.color.switch_track_off, switchTrackOff);
        put(R.color.switch_outline, switchOutline);
        put(R.color.switch_thumb_on, switchThumbOn);
        put(R.color.switch_thumb_off, switchThumbOff);
        put(R.color.switch_thumb, switchThumbOn);
        put(R.color.switch_on, primary);
        put(R.color.switch_off, switchTrackOff);
        put(R.color.switch_check, switchCheck);

        put(R.color.green, success);
        put(R.color.orange, warning);
        put(R.color.teal, teal);
        put(R.color.purple, purple);
        put(R.color.pink, pink);
        put(R.color.indigo, indigo);
        put(R.color.yellow, yellow);

        put(R.color.white, 0xFFFFFFFF);
        put(R.color.black, 0xFF000000);
        put(R.color.white_70, 0xB3FFFFFF);
        put(R.color.white_30, 0x4DFFFFFF);
        put(R.color.black_70, 0xB3000000);
    }

    private void put(int key, int value) {
        colorMap.put(key, value);
    }

    /** Opaque linear blend: weight is the share of {@code a}. */
    static int mix(int a, int b, float weight) {
        float inv = 1f - weight;
        int r = Math.round(Color.red(a) * weight + Color.red(b) * inv);
        int g = Math.round(Color.green(a) * weight + Color.green(b) * inv);
        int bl = Math.round(Color.blue(a) * weight + Color.blue(b) * inv);
        return Color.rgb(clampInt(r, 0, 255), clampInt(g, 0, 255), clampInt(bl, 0, 255));
    }

    static int withAlpha(int color, int alpha) {
        int a = clampInt(alpha, 0, 255);
        return (color & 0x00FFFFFF) | (a << 24);
    }

    static float clamp(float v, float lo, float hi) {
        return v < lo ? lo : (v > hi ? hi : v);
    }

    private static int clampInt(int v, int lo, int hi) {
        return v < lo ? lo : (v > hi ? hi : v);
    }

    /**
     * Returns the colour of the given hue/saturation whose relative luminance is closest to
     * {@code targetLuminance}. A monotonic binary search over HSL lightness finds it in 18 steps.
     */
    private static int tone(float hue, float sat, float targetLuminance) {
        float lo = 0f;
        float hi = 1f;
        int best = 0xFF000000;
        float bestDiff = Float.MAX_VALUE;
        for (int i = 0; i < 20; i++) {
            float mid = (lo + hi) * 0.5f;
            int rgb = hslToRgb(hue, sat, mid);
            float lum = Color.luminance(rgb);
            float diff = Math.abs(lum - targetLuminance);
            if (diff < bestDiff) {
                bestDiff = diff;
                best = rgb;
            }
            if (lum < targetLuminance) {
                lo = mid;
            } else {
                hi = mid;
            }
        }
        return best;
    }

    private static int hslToRgb(float hueDegrees, float sat, float light) {
        float h = ((hueDegrees % 360f) + 360f) % 360f / 360f;
        float q = light < 0.5f ? light * (1f + sat) : light + sat - light * sat;
        float p = 2f * light - q;
        float r = hueToRgb(p, q, h + 1f / 3f);
        float g = hueToRgb(p, q, h);
        float b = hueToRgb(p, q, h - 1f / 3f);
        return Color.rgb(clampInt(Math.round(r * 255f), 0, 255),
                clampInt(Math.round(g * 255f), 0, 255),
                clampInt(Math.round(b * 255f), 0, 255));
    }

    private static float hueToRgb(float p, float q, float t) {
        float x = t;
        if (x < 0f) x += 1f;
        if (x > 1f) x -= 1f;
        if (x < 1f / 6f) return p + (q - p) * 6f * x;
        if (x < 1f / 2f) return q;
        if (x < 2f / 3f) return p + (q - p) * (2f / 3f - x) * 6f;
        return p;
    }
}
