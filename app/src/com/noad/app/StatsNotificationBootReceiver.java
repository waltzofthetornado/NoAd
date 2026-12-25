package com.noad.app;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;

/**
 * Restores only the user-opted-in statistics notification after a reboot or
 * app update. It never starts anything unless both the saved preference and
 * notification permission allow it.
 */
public class StatsNotificationBootReceiver extends BroadcastReceiver {
    @Override
    public void onReceive(Context context, Intent intent) {
        if (context == null || intent == null) return;
        String action = intent.getAction();
        if (!Intent.ACTION_BOOT_COMPLETED.equals(action)
                && !Intent.ACTION_MY_PACKAGE_REPLACED.equals(action)) {
            return;
        }
        if (!StatsNotificationService.isEnabled(context)) return;
        if (!StatsNotificationService.hasNotificationPermission(context)) return;
        StatsNotificationService.start(context);
    }
}
