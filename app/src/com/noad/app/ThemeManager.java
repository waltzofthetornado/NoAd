package com.noad.app;

import android.app.Activity;
import android.app.WallpaperColors;
import android.app.WallpaperManager;
import android.content.Context;
import android.content.SharedPreferences;
import android.content.res.Resources;
import android.graphics.Bitmap;
import android.graphics.Canvas;
import android.graphics.Color;
import android.graphics.drawable.Drawable;
import android.os.Build;

import java.util.Arrays;
import java.util.HashMap;
import java.util.Map;
import java.util.WeakHashMap;

/**
 * Resolves and caches the runtime colour palette.
 *
 * <p>Sources, in order of preference:</p>
 * <ul>
 *   <li>a user preset seed,</li>
 *   <li>Android 12+ Monet tones ({@code android:color/system_accent1_*}, {@code system_neutral1_*})
 *       looked up by resource name so older platform jars still compile,</li>
 *   <li>wallpaper colours ({@link WallpaperColors} on API 27+, a small quantiser on API 26),</li>
 *   <li>the HyperOS blue fallback palette.</li>
 * </ul>
 *
 * <p>No permission is requested: wallpaper access is wrapped in defensive try/catch blocks and
 * simply falls back to presets when the platform refuses it.</p>
 */
final class ThemeManager {
    private static final String PREFS = "appearance";
    private static final String KEY_MODE = "color_mode";

    static final int MODE_AUTO = 0;
    static final int MODE_WALLPAPER = 1;
    static final int PRESET_OFFSET = 2;

    static final int[] PRESET_SEEDS = {
            0xFF3482FF, // HyperOS blue
            0xFF00A88F, // mint
            0xFF7C5CFF, // purple
            0xFFFF7A3D, // orange
            0xFFE85D9A, // pink
            0xFF6B7280  // graphite
    };

    static final String[] OPTIONS = {
            "跟随系统动态取色",
            "从壁纸提取",
            "HyperOS 蓝",
            "薄荷绿",
            "暮光紫",
            "落日橙",
            "樱粉",
            "石墨灰"
    };

    private static final Object LOCK = new Object();
    private static ThemePalette cachedPalette;
    private static final WeakHashMap<Activity, Long> APPLIED = new WeakHashMap<>();

    private static final String[] TONE_SUFFIXES = {
            "0", "10", "50", "100", "200", "300", "400", "500", "600", "700", "800", "900", "1000"
    };
    private static final Map<String, int[]> TOKEN_IDS = new HashMap<>();
    private static final String[] NEUTRAL_FAMILY = {"system_neutral1"};

    private static int lastWallpaperId = Integer.MIN_VALUE;
    private static boolean lastWallpaperResolved = false;
    private static int lastWallpaperSeed = 0;

    private ThemeManager() {
    }

    // ---------------------------------------------------------------------
    // Public (package-private) API used by Ui / MainActivity / NoAdApplication
    // ---------------------------------------------------------------------

    static ThemePalette palette(Context c) {
        synchronized (LOCK) {
            if (cachedPalette == null) {
                buildPalette(c);
            }
            return cachedPalette;
        }
    }

    /** Colour for an R.color.* id: the runtime palette role, or the static resource fallback. */
    static int color(Context c, int colorRes) {
        ThemePalette p = palette(c);
        int value = p.argbForColorRes(colorRes);
        return value != 0 ? value : c.getColor(colorRes);
    }

    static int getMode(Context c) {
        int mode = c.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getInt(KEY_MODE, MODE_AUTO);
        int count = PRESET_OFFSET + PRESET_SEEDS.length;
        if (mode < 0 || mode >= count) return MODE_AUTO;
        return mode;
    }

    static void setMode(Context c, int mode) {
        int count = PRESET_OFFSET + PRESET_SEEDS.length;
        if (mode < 0 || mode >= count) mode = MODE_AUTO;
        SharedPreferences prefs = c.getApplicationContext()
                .getSharedPreferences(PREFS, Context.MODE_PRIVATE);
        prefs.edit().putInt(KEY_MODE, mode).apply();
        synchronized (LOCK) {
            cachedPalette = null;
            APPLIED.clear();
        }
    }

    /** Human readable label for the currently selected colour mode. */
    static String modeLabel(Context c) {
        int mode = getMode(c);
        if (mode == MODE_AUTO) {
            return Build.VERSION.SDK_INT >= Build.VERSION_CODES.S ? OPTIONS[0] : "自动（壁纸取色）";
        }
        if (mode == MODE_WALLPAPER) return OPTIONS[1];
        return OPTIONS[mode];
    }

    /** Index of the currently selected option in {@link #OPTIONS}. */
    static int selectedOption(Context c) {
        return getMode(c);
    }

    /**
     * Called for every resumed activity (via NoAdApplication's ActivityLifecycleCallbacks).
     * Rebuilds the palette and recreates the activity when the source changed, so wallpaper,
     * system accent and preset changes apply without restarting the process. The first resume
     * after creation only records the fingerprint; it never recreates needlessly.
     */
    static void ensureFresh(Activity a) {
        if (a == null || a.isFinishing()) return;
        long fp;
        synchronized (LOCK) {
            fp = buildPalette(a).fingerprint;
            Long prev = APPLIED.get(a);
            if (prev != null && prev.longValue() != fp) {
                APPLIED.put(a, Long.valueOf(fp));
                if (!a.isFinishing()) {
                    a.recreate();
                }
                return;
            }
            APPLIED.put(a, Long.valueOf(fp));
        }
    }

    static void clearCache() {
        synchronized (LOCK) {
            cachedPalette = null;
        }
    }

    // ---------------------------------------------------------------------
    // Resolution
    // ---------------------------------------------------------------------

    private static ThemePalette buildPalette(Context c) {
        int mode = getMode(c);
        boolean night = Ui.isNight(c);
        ThemePalette p = null;

        if (mode >= PRESET_OFFSET) {
            int index = Math.min(mode - PRESET_OFFSET, PRESET_SEEDS.length - 1);
            p = ThemePalette.fromSeed(PRESET_SEEDS[index], night);
        } else {
            if (mode == MODE_AUTO && Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                p = resolveSystem(c, night);
            }
            if (p == null) {
                Integer seed = wallpaperSeed(c);
                if (seed != null) {
                    p = ThemePalette.fromSeed(seed.intValue(), night);
                }
            }
            if (p == null) {
                p = ThemePalette.fallback(night);
            }
        }

        long wp = 0L;
        if (mode == MODE_AUTO || mode == MODE_WALLPAPER) {
            wp = wallpaperTag(c);
        }
        p.fingerprint = (((long) mode << 40) ^ ((night ? 1L : 0L) << 39)
                ^ ((long) (p.primary & 0x00FFFFFF) << 12)
                ^ ((long) (p.primaryContainer & 0x00FFFFFF) << 4)
                ^ (p.secondaryContainer & 0xFF)) ^ (wp * 0x9E3779B97F4A7C15L);
        cachedPalette = p;
        return p;
    }

    // ---------------------------------------------------------------------
    // Android 12+ system Monet tones (looked up by name)
    // ---------------------------------------------------------------------

    private static ThemePalette resolveSystem(Context c, boolean night) {
        int[] accent = tokens(c, "system_accent1");
        if (accent.length < 2) return null;
        int[] neutral = tokens(c, NEUTRAL_FAMILY[0]);
        if (neutral.length < 3) return null;

        int primary = pick(accent, night ? 0.52f : 0.16f);
        int primaryContainer = pick(accent, night ? 0.065f : 0.80f);
        int secondaryContainer = pick(accent, night ? 0.075f : 0.83f);
        int surface = pick(neutral, night ? 0.014f : 0.985f);
        int onSurface = pick(neutral, night ? 0.84f : 0.015f);
        int onSurfaceVariant = pick(neutral, night ? 0.52f : 0.12f);
        if (primary == 0 || primaryContainer == 0 || secondaryContainer == 0
                || surface == 0 || onSurface == 0 || onSurfaceVariant == 0) {
            return null;
        }
        // A monochrome / broken OEM ramp produces a dead grey UI: use the seeded fallback instead.
        if (chroma(primary) < 22) return null;

        // Guarantee readable links/buttons even when the coarse system tone nearest the target
        // is a little too light (or too dark in dark mode).
        int window;
        int surfaceContainerHigh;
        int surfaceHigh;
        int surfaceHighest;
        int outline;
        int outlineVariant;
        int separator;
        if (night) {
            primary = ensureAgainst(primary, surface, false);
            window = ThemePalette.mix(0xFF000000, surface, 0.72f);
            surfaceContainerHigh = ThemePalette.mix(onSurface, surface, 0.02f);
            surfaceHigh = ThemePalette.mix(onSurface, surface, 0.035f);
            surfaceHighest = ThemePalette.mix(onSurface, surface, 0.07f);
            outline = ThemePalette.mix(onSurfaceVariant, surface, 0.65f);
            outlineVariant = ThemePalette.mix(onSurfaceVariant, surface, 0.12f);
            separator = ThemePalette.mix(onSurface, surface, 0.035f);
        } else {
            primary = ensureAgainst(primary, surface, true);
            window = ThemePalette.mix(onSurface, surface, 0.05f);
            surfaceContainerHigh = ThemePalette.mix(onSurface, surface, 0.075f);
            surfaceHigh = ThemePalette.mix(onSurface, surface, 0.14f);
            surfaceHighest = ThemePalette.mix(onSurface, surface, 0.24f);
            outline = ThemePalette.mix(onSurfaceVariant, surface, 0.85f);
            outlineVariant = ThemePalette.mix(onSurfaceVariant, surface, 0.30f);
            separator = ThemePalette.mix(onSurface, surface, 0.06f);
        }

        int onPrimary = readableOn(primary, pick(accent, night ? 0.035f : 0.98f),
                night ? 0xFF111111 : 0xFFFFFFFF);
        int onPrimaryContainer = readableOn(primaryContainer,
                pick(accent, night ? 0.74f : 0.02f), night ? 0xFFFFFFFF : 0xFF111111);
        int onSecondaryContainer = readableOn(secondaryContainer,
                pick(accent, night ? 0.70f : 0.03f), night ? 0xFFFFFFFF : 0xFF111111);

        return ThemePalette.assemble(night, primary, onPrimary, primaryContainer,
                onPrimaryContainer, secondaryContainer, onSecondaryContainer, window, surface,
                surfaceContainerHigh, surfaceHigh, surfaceHighest, onSurface, onSurfaceVariant,
                outline, outlineVariant, separator);
    }

    private static int[] tokens(Context c, String family) {
        int[] ids = TOKEN_IDS.get(family);
        if (ids == null) {
            Resources r = c.getResources();
            ids = new int[TONE_SUFFIXES.length];
            for (int i = 0; i < TONE_SUFFIXES.length; i++) {
                int id = 0;
                try {
                    id = r.getIdentifier(family + "_" + TONE_SUFFIXES[i], "color", "android");
                } catch (Throwable ignored) {
                }
                ids[i] = id;
            }
            TOKEN_IDS.put(family, ids);
        }
        int[] found = new int[ids.length];
        int n = 0;
        Resources r = c.getResources();
        for (int id : ids) {
            if (id == 0) continue;
            try {
                int color = r.getColor(id);
                if (Color.alpha(color) > 0) {
                    found[n++] = color | 0xFF000000;
                }
            } catch (Throwable ignored) {
            }
        }
        return Arrays.copyOf(found, n);
    }

    /** Picks the token whose relative luminance is nearest to the target. */
    private static int pick(int[] colors, float targetLuminance) {
        int best = 0;
        float bestDiff = Float.MAX_VALUE;
        for (int color : colors) {
            float diff = Math.abs(Color.luminance(color) - targetLuminance);
            if (diff < bestDiff) {
                bestDiff = diff;
                best = color;
            }
        }
        return best;
    }

    private static int chroma(int color) {
        int max = Math.max(Color.red(color), Math.max(Color.green(color), Color.blue(color)));
        int min = Math.min(Color.red(color), Math.min(Color.green(color), Color.blue(color)));
        return max - min;
    }

    private static float contrast(int fg, int bg) {
        float l1 = Color.luminance(fg);
        float l2 = Color.luminance(bg);
        float hi = Math.max(l1, l2);
        float lo = Math.min(l1, l2);
        return (hi + 0.05f) / (lo + 0.05f);
    }

    /** Moves fg towards black (darken) or white until it reaches 4.5:1 against bg. */
    private static int ensureAgainst(int fg, int bg, boolean darken) {
        int out = fg;
        int extreme = darken ? 0xFF000000 : 0xFFFFFFFF;
        for (int i = 0; i < 24 && contrast(out, bg) < 4.5f; i++) {
            out = ThemePalette.mix(extreme, out, 0.08f);
        }
        return out;
    }

    /** Returns preferred when it is readable on bg, otherwise whichever of white/black is better. */
    private static int readableOn(int bg, int preferred, int fallbackHint) {
        if (preferred != 0 && contrast(preferred, bg) >= 4.5f) return preferred;
        if (contrast(0xFFFFFFFF, bg) >= contrast(0xFF000000, bg)) {
            return 0xFFFFFFFF;
        }
        return 0xFF000000;
    }

    // ---------------------------------------------------------------------
    // Wallpaper seed extraction
    // ---------------------------------------------------------------------

    private static long wallpaperTag(Context c) {
        try {
            WallpaperManager wm = WallpaperManager.getInstance(c.getApplicationContext());
            if (wm == null) return 0L;
            return wm.getWallpaperId(WallpaperManager.FLAG_SYSTEM);
        } catch (Throwable ignored) {
            return 0L;
        }
    }

    private static Integer wallpaperSeed(Context c) {
        try {
            WallpaperManager wm = WallpaperManager.getInstance(c.getApplicationContext());
            if (wm == null) return null;
            int id = -1;
            try {
                id = wm.getWallpaperId(WallpaperManager.FLAG_SYSTEM);
            } catch (Throwable ignored) {
            }
            if (id >= 0 && lastWallpaperResolved && id == lastWallpaperId) {
                return lastWallpaperSeed == 0 ? null : Integer.valueOf(lastWallpaperSeed);
            }

            Integer seed = null;
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O_MR1) {
                seed = Api27.pickSeed(wm);
            }
            if (seed == null) {
                seed = quantizeWallpaper(wm);
            }
            if (id >= 0) {
                lastWallpaperId = id;
                lastWallpaperResolved = true;
                lastWallpaperSeed = seed == null ? 0 : seed.intValue();
            }
            return seed;
        } catch (Throwable t) {
            return null;
        }
    }

    /** API 27+: the system already clusters the wallpaper's dominant colours for us. */
    private static final class Api27 {
        private Api27() {
        }

        static Integer pickSeed(WallpaperManager wm) {
            try {
                WallpaperColors colors = wm.getWallpaperColors(WallpaperManager.FLAG_SYSTEM);
                if (colors == null) return null;
                // WallpaperColors hands out android.graphics.Color objects (API 27+);
                // the rest of this class works with plain ARGB ints.
                Color primary = colors.getPrimaryColor();
                Color secondary = colors.getSecondaryColor();
                Color tertiary = colors.getTertiaryColor();
                int[] candidates = {
                        primary == null ? 0 : primary.toArgb(),
                        secondary == null ? 0 : secondary.toArgb(),
                        tertiary == null ? 0 : tertiary.toArgb()
                };
                int best = 0;
                float bestScore = -1f;
                float[] hsv = new float[3];
                for (int color : candidates) {
                    if (Color.alpha(color) == 0) continue;
                    int chroma = chroma(color);
                    if (chroma < 24) continue;
                    Color.colorToHSV(color | 0xFF000000, hsv);
                    if (hsv[1] < 0.10f) continue;
                    float score = hsv[1] * (0.45f + 0.55f * hsv[2]);
                    if (score > bestScore) {
                        bestScore = score;
                        best = color | 0xFF000000;
                    }
                }
                return best == 0 ? null : Integer.valueOf(best);
            } catch (Throwable t) {
                return null;
            }
        }
    }

    /**
     * API 26 (and fallback when WallpaperColors is unavailable): draw the wallpaper into a tiny
     * bitmap and pick the dominant chromatic hue bucket. No permission is requested; any refusal
     * or failure simply returns null.
     */
    private static Integer quantizeWallpaper(WallpaperManager wm) {
        Drawable drawable;
        try {
            drawable = wm.getDrawable();
        } catch (Throwable t) {
            return null;
        }
        if (drawable == null) return null;
        final int size = 48;
        Bitmap bitmap = null;
        try {
            bitmap = Bitmap.createBitmap(size, size, Bitmap.Config.ARGB_8888);
            Canvas canvas = new Canvas(bitmap);
            drawable.setBounds(0, 0, size, size);
            drawable.draw(canvas);

            float[] weights = new float[12];
            float[] sumR = new float[12];
            float[] sumG = new float[12];
            float[] sumB = new float[12];
            float[] hsv = new float[3];
            for (int y = 0; y < size; y += 2) {
                for (int x = 0; x < size; x += 2) {
                    int pixel = bitmap.getPixel(x, y);
                    if (Color.alpha(pixel) < 128) continue;
                    Color.colorToHSV(pixel | 0xFF000000, hsv);
                    float value = hsv[2];
                    float sat = hsv[1];
                    // Ignore near-black, near-white and neutral pixels: they make poor accents.
                    if (value < 0.12f || value > 0.96f || sat < 0.12f) continue;
                    int bucket = ((int) (hsv[0] / 30.0f)) % 12;
                    if (bucket < 0) bucket = 0;
                    float weight = sat * (0.35f + 0.65f * value);
                    weights[bucket] += weight;
                    sumR[bucket] += Color.red(pixel) * weight;
                    sumG[bucket] += Color.green(pixel) * weight;
                    sumB[bucket] += Color.blue(pixel) * weight;
                }
            }
            int best = -1;
            float bestWeight = 0f;
            for (int i = 0; i < weights.length; i++) {
                if (weights[i] > bestWeight) {
                    bestWeight = weights[i];
                    best = i;
                }
            }
            if (best < 0 || bestWeight <= 0f) return null;
            int r = Math.round(sumR[best] / bestWeight);
            int g = Math.round(sumG[best] / bestWeight);
            int b = Math.round(sumB[best] / bestWeight);
            return Integer.valueOf(Color.rgb(clampInt(r), clampInt(g), clampInt(b)) | 0xFF000000);
        } catch (Throwable t) {
            return null;
        } finally {
            if (bitmap != null) {
                try {
                    bitmap.recycle();
                } catch (Throwable ignored) {
                }
            }
        }
    }

    private static int clampInt(int v) {
        return v < 0 ? 0 : (v > 255 ? 255 : v);
    }
}
