package com.noad.app;

import android.Manifest;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.content.pm.ServiceInfo;
import android.os.Build;
import android.os.Handler;
import android.os.IBinder;
import android.os.Looper;
import android.os.PowerManager;
import android.os.SystemClock;

import org.json.JSONObject;

import java.text.NumberFormat;
import java.text.SimpleDateFormat;
import java.util.Date;
import java.util.Locale;

/**
 * Opt-in foreground service that mirrors the read-only {@code noad status}
 * snapshot in a persistent notification. It never writes backend settings or
 * talks to the daemon; polling exists only while the screen is interactive.
 */
public class StatsNotificationService extends Service {
    static final String ACTION_START = "com.noad.app.action.START_STATS_NOTIFICATION";
    static final String PREFS_NAME = "stats_notification";
    static final String PREF_ENABLED = "enabled";

    private static final String CHANNEL_ID = "noad_statistics";
    private static final String CHANNEL_NAME = "NoAd 防护统计";
    private static final int NOTIFICATION_ID = 1301;
    private static final long REFRESH_INTERVAL_MS = 15_000L;
    private static final long FAILURE_BASE_DELAY_MS = 30_000L;
    private static final long MAX_BACKOFF_MS = 300_000L;

    /*
     * RootShell has a process-wide single-thread executor. A destroyed service
     * cannot cancel its su process, so this guard also covers a quick off/on
     * that creates a new service instance while the old callback is pending.
     * The result is delivered to the currently active instance, if any. All
     * reads and writes happen on the main thread.
     */
    private static boolean statusRequestInFlight;
    private static StatsNotificationService activeInstance;

    private final Handler handler = new Handler(Looper.getMainLooper());
    private NotificationManager notificationManager;
    private PowerManager powerManager;
    private boolean foregroundStarted;
    private boolean destroyed;
    private boolean stopping;
    private boolean screenReceiverRegistered;

    private StatusModel lastStatus;
    private String lastError;
    private long lastSuccessWallTime;
    private int consecutiveFailures;
    private long nextRefreshAtElapsed;

    private final Runnable refreshTask = new Runnable() {
        @Override
        public void run() {
            maybeRefresh();
        }
    };

    private final BroadcastReceiver screenReceiver = new BroadcastReceiver() {
        @Override
        public void onReceive(Context context, Intent intent) {
            if (destroyed || intent == null) return;
            String action = intent.getAction();
            if (Intent.ACTION_SCREEN_OFF.equals(action)) {
                handler.removeCallbacks(refreshTask);
            } else if (Intent.ACTION_SCREEN_ON.equals(action)) {
                if (!isEnabled(StatsNotificationService.this)
                        || !hasNotificationPermission(StatsNotificationService.this)) {
                    stopCleanly();
                    return;
                }
                scheduleIfInteractive();
            }
        }
    };

    /** Returns whether the user opted in. The default is off. */
    public static boolean isEnabled(Context context) {
        if (context == null) return false;
        return preferences(context).getBoolean(PREF_ENABLED, false);
    }

    /**
     * Persists the opt-in only. After enabling, the caller must have the
     * notification permission and call {@link #start(Context)}. After
     * disabling, call {@link #stop(Context)}.
     */
    public static void setEnabled(Context context, boolean enabled) {
        if (context == null) return;
        preferences(context).edit().putBoolean(PREF_ENABLED, enabled).apply();
    }

    /**
     * Checks the Android 13+ POST_NOTIFICATIONS runtime permission and the
     * app/channel notification switches. A missing channel is not an error:
     * it is created when the service first starts.
     */
    public static boolean hasNotificationPermission(Context context) {
        if (context == null) return false;
        if (Build.VERSION.SDK_INT >= 33
                && context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS)
                        != PackageManager.PERMISSION_GRANTED) {
            return false;
        }
        NotificationManager nm = context.getSystemService(NotificationManager.class);
        if (nm == null || !nm.areNotificationsEnabled()) return false;
        if (Build.VERSION.SDK_INT >= 26) {
            NotificationChannel channel = nm.getNotificationChannel(CHANNEL_ID);
            if (channel != null
                    && channel.getImportance() == NotificationManager.IMPORTANCE_NONE) {
                return false;
            }
        }
        return true;
    }

    /** Starts or refreshes the foreground service when opt-in and permitted. */
    public static void start(Context context) {
        if (context == null) return;
        Context app = context.getApplicationContext();
        if (!isEnabled(app) || !hasNotificationPermission(app)) return;
        Intent intent = new Intent(app, StatsNotificationService.class);
        intent.setAction(ACTION_START);
        try {
            // minSdk is 26, so startForegroundService is always available.
            app.startForegroundService(intent);
        } catch (RuntimeException e) {
            AppLog.w("stats-notify", "无法启动统计通知服务: " + e.getMessage());
        }
    }

    /**
     * Stops the service and removes its notification. Call after disabling the
     * preference. A RootShell callback already in flight is ignored.
     */
    public static void stop(Context context) {
        if (context == null) return;
        Context app = context.getApplicationContext();
        try {
            app.stopService(new Intent(app, StatsNotificationService.class));
        } catch (RuntimeException e) {
            AppLog.w("stats-notify", "无法停止统计通知服务: " + e.getMessage());
        }
    }

    private static SharedPreferences preferences(Context context) {
        return context.getApplicationContext()
                .getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE);
    }

    @Override
    public void onCreate() {
        super.onCreate();
        activeInstance = this;
        notificationManager = getSystemService(NotificationManager.class);
        powerManager = getSystemService(PowerManager.class);
        ensureChannel(this);
        registerScreenReceiver();
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        if (destroyed) return START_NOT_STICKY;
        stopping = false;
        boolean explicitStart = intent != null && ACTION_START.equals(intent.getAction());

        // A startForegroundService() caller always requires startForeground(),
        // even if the preference or permission changed after start() checked it.
        if (explicitStart && !foregroundStarted) {
            if (!enterForeground(buildNotification())) {
                stopCleanly();
                return START_NOT_STICKY;
            }
        }

        if (!isEnabled(this) || !hasNotificationPermission(this)) {
            stopCleanly();
            return START_NOT_STICKY;
        }

        // Covers a null-intent START_STICKY restart and a repeated start.
        if (!updateNotification()) {
            stopCleanly();
            return START_NOT_STICKY;
        }

        if (isInteractive()) {
            scheduleIfInteractive();
        } else {
            handler.removeCallbacks(refreshTask);
        }
        return START_STICKY;
    }

    @Override
    public IBinder onBind(Intent intent) {
        return null;
    }

    @Override
    public void onDestroy() {
        destroyed = true;
        stopping = true;
        if (activeInstance == this) activeInstance = null;
        handler.removeCallbacksAndMessages(null);
        if (screenReceiverRegistered) {
            screenReceiverRegistered = false;
            try {
                unregisterReceiver(screenReceiver);
            } catch (IllegalArgumentException ignored) {
            }
        }
        removeForegroundNotification();
        super.onDestroy();
    }

    private void registerScreenReceiver() {
        IntentFilter filter = new IntentFilter();
        filter.addAction(Intent.ACTION_SCREEN_ON);
        filter.addAction(Intent.ACTION_SCREEN_OFF);
        try {
            if (Build.VERSION.SDK_INT >= 33) {
                // These are protected system broadcasts, not app-controlled.
                registerReceiver(screenReceiver, filter, Context.RECEIVER_EXPORTED);
            } else {
                registerReceiver(screenReceiver, filter);
            }
            screenReceiverRegistered = true;
        } catch (RuntimeException e) {
            AppLog.w("stats-notify", "无法监听屏幕状态: " + e.getMessage());
        }
    }

    private static void ensureChannel(Context context) {
        NotificationManager nm = context.getSystemService(NotificationManager.class);
        if (nm == null || Build.VERSION.SDK_INT < 26) return;
        NotificationChannel channel = new NotificationChannel(
                CHANNEL_ID, CHANNEL_NAME, NotificationManager.IMPORTANCE_LOW);
        channel.setDescription("常驻显示 NoAd 的 DNS 拦截统计、Hosts 域名数量和防护状态");
        channel.setShowBadge(false);
        channel.setSound(null, null);
        channel.enableVibration(false);
        channel.enableLights(false);
        // Re-creating a channel does not overwrite the user's channel settings.
        nm.createNotificationChannel(channel);
    }

    private boolean isInteractive() {
        return powerManager != null && powerManager.isInteractive();
    }

    private void maybeRefresh() {
        if (destroyed || stopping || !foregroundStarted) return;
        if (!isEnabled(this) || !hasNotificationPermission(this)) {
            stopCleanly();
            return;
        }
        if (!isInteractive()) return;
        if (statusRequestInFlight) return;

        long now = SystemClock.elapsedRealtime();
        if (now < nextRefreshAtElapsed) {
            handler.postDelayed(refreshTask, nextRefreshAtElapsed - now);
            return;
        }
        requestStatus();
    }

    private void requestStatus() {
        statusRequestInFlight = true;
        try {
            NoadModule.fetchStatus((json, error) -> {
                statusRequestInFlight = false;
                StatsNotificationService target = activeInstance;
                if (target != null) target.onStatusResult(json, error);
            });
        } catch (RuntimeException e) {
            statusRequestInFlight = false;
            StatsNotificationService target = activeInstance;
            if (target != null) {
                target.onStatusResult(null, e.getMessage() == null ? e.toString() : e.getMessage());
            }
        }
    }

    private void onStatusResult(JSONObject json, String error) {
        // A stopped or opted-out service must not publish a late result. The
        // static in-flight flag was already cleared so a new instance can poll.
        if (destroyed || stopping) return;
        if (!isEnabled(this) || !hasNotificationPermission(this)) {
            stopCleanly();
            return;
        }

        boolean wasFailing = lastError != null;
        StatusModel parsed = null;
        if (json != null) {
            try {
                parsed = StatusModel.parse(json);
            } catch (RuntimeException e) {
                error = "无法解析状态数据: " + e.getMessage();
            }
        }

        long now = SystemClock.elapsedRealtime();
        if (parsed != null) {
            lastStatus = parsed;
            lastError = null;
            lastSuccessWallTime = System.currentTimeMillis();
            consecutiveFailures = 0;
            nextRefreshAtElapsed = now + REFRESH_INTERVAL_MS;
            if (wasFailing) {
                AppLog.i("stats-notify", "状态通知已恢复更新");
            }
        } else {
            String reason = error == null ? "" : error.trim();
            if (reason.isEmpty()) reason = "未知错误";
            lastError = reason;
            consecutiveFailures++;
            nextRefreshAtElapsed = now + failureDelayMs(consecutiveFailures);
            if (!wasFailing) {
                AppLog.w("stats-notify", "状态通知读取失败，将自动重试: " + reason);
            }
        }

        if (!updateNotification()) {
            stopCleanly();
            return;
        }
        scheduleIfInteractive();
    }

    private static long failureDelayMs(int failures) {
        long delay = FAILURE_BASE_DELAY_MS;
        for (int i = 1; i < failures && delay < MAX_BACKOFF_MS; i++) {
            delay = Math.min(MAX_BACKOFF_MS, delay * 2L);
        }
        return delay;
    }

    /** Schedules only when the screen is on; an empty handler queue when off. */
    private void scheduleIfInteractive() {
        if (destroyed) return;
        handler.removeCallbacks(refreshTask);
        if (!foregroundStarted || !isInteractive()) return;
        long delay = Math.max(0L, nextRefreshAtElapsed - SystemClock.elapsedRealtime());
        handler.postDelayed(refreshTask, delay);
    }

    private boolean enterForeground(Notification notification) {
        try {
            if (Build.VERSION.SDK_INT >= 34) {
                startForeground(NOTIFICATION_ID, notification,
                        ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE);
            } else {
                startForeground(NOTIFICATION_ID, notification);
            }
            foregroundStarted = true;
            return true;
        } catch (RuntimeException e) {
            AppLog.w("stats-notify", "无法进入统计通知前台: " + e.getMessage());
            return false;
        }
    }

    private boolean updateNotification() {
        if (destroyed || stopping) return false;
        Notification notification = buildNotification();
        if (!foregroundStarted) return enterForeground(notification);
        try {
            notificationManager.notify(NOTIFICATION_ID, notification);
            return true;
        } catch (RuntimeException e) {
            AppLog.w("stats-notify", "无法更新统计通知: " + e.getMessage());
            return false;
        }
    }

    /** Stops the service and immediately removes its foreground notification. */
    private void stopCleanly() {
        stopping = true;
        handler.removeCallbacks(refreshTask);
        removeForegroundNotification();
        stopSelf();
    }

    private void removeForegroundNotification() {
        try {
            stopForeground(STOP_FOREGROUND_REMOVE);
        } catch (RuntimeException ignored) {
        }
        foregroundStarted = false;
        try {
            if (notificationManager != null) notificationManager.cancel(NOTIFICATION_ID);
        } catch (RuntimeException ignored) {
        }
    }

    private Notification buildNotification() {
        boolean hasStatus = lastStatus != null;
        boolean failed = lastError != null;
        String state;
        if (hasStatus) {
            state = protectionState(lastStatus);
        } else {
            state = failed ? "状态获取失败" : "正在读取状态";
        }
        String title = "NoAd · " + state;
        if (hasStatus && failed) title += "（更新失败）";

        String blocked = hasStatus ? formatNumber(lastStatus.stats.dnsBlocked) : "--";
        String queries = hasStatus ? formatNumber(lastStatus.stats.dnsQueries) : "--";
        String totalBlocked = hasStatus ? formatNumber(lastStatus.stats.totalDnsBlocked) : "--";
        String hosts = hasStatus ? formatNumber(lastStatus.hosts.count) : "--";

        String summary;
        String detail;
        if (hasStatus) {
            summary = "今日拦截 " + blocked + " / 查询 " + queries
                    + " · 累计拦截 " + totalBlocked + " · Hosts 域名 " + hosts + " 个";
            detail = "今日 DNS：拦截 " + blocked + " / 查询 " + queries
                    + "\n累计 DNS 拦截：" + totalBlocked
                    + "\nHosts 域名：" + hosts + " 个";
            if (failed) {
                detail += "\n状态更新失败，显示上次数据；将自动重试";
            } else {
                detail += "\n更新于 " + formatTime(lastSuccessWallTime);
            }
        } else {
            summary = failed ? "暂时无法读取状态，将自动重试" : "正在读取 NoAd 统计数据…";
            detail = "今日 DNS：拦截 " + blocked + " / 查询 " + queries
                    + "\n累计 DNS 拦截：" + totalBlocked
                    + "\nHosts 域名：" + hosts + " 个"
                    + "\n" + summary;
        }

        Intent open = new Intent(this, MainActivity.class);
        open.setAction(Intent.ACTION_MAIN);
        open.addCategory(Intent.CATEGORY_LAUNCHER);
        open.putExtra(MainActivity.EXTRA_SELECTED_TAB, MainActivity.TAB_MORE);
        open.setFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP | Intent.FLAG_ACTIVITY_SINGLE_TOP);
        PendingIntent contentIntent = PendingIntent.getActivity(this, NOTIFICATION_ID, open,
                PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);

        Notification.Builder builder = new Notification.Builder(this, CHANNEL_ID)
                .setSmallIcon(R.drawable.ic_shield)
                .setContentTitle(title)
                .setContentText(summary)
                .setStyle(new Notification.BigTextStyle()
                        .setBigContentTitle(title)
                        .bigText(detail))
                .setContentIntent(contentIntent)
                .setCategory(Notification.CATEGORY_STATUS)
                .setVisibility(Notification.VISIBILITY_PRIVATE)
                .setOngoing(true)
                .setAutoCancel(false)
                .setOnlyAlertOnce(true)
                .setShowWhen(false);
        return builder.build();
    }

    /**
     * Mirrors the protection facts shown by MainActivity without assuming that
     * enabled=true means traffic is actually being filtered. Hosts rule count
     * is not a count of blocked requests.
     */
    static String protectionState(StatusModel status) {
        if (status == null) return "正在读取状态";
        if (!status.ok || !status.moduleFound) return "模块不可用";
        if (!status.daemonRunning) return "后台服务未运行";
        if (!status.config.enabled) return "保护已暂停";
        if (!status.config.hostsEnabled && !status.config.dnsEnabled) return "过滤规则未启用";
        if (status.runtime.vpnPaused) return "VPN 暂停过滤";
        if (!status.runtimeErrors().isEmpty()) return "部分防护异常";
        return "防护中";
    }

    private static String formatNumber(long value) {
        return NumberFormat.getIntegerInstance(Locale.getDefault()).format(value);
    }

    private static String formatTime(long wallTimeMillis) {
        return new SimpleDateFormat("HH:mm:ss", Locale.getDefault()).format(new Date(wallTimeMillis));
    }
}
