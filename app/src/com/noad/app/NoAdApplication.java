package com.noad.app;

import android.app.Activity;
import android.app.Application;
import android.content.pm.PackageInfo;
import android.os.Bundle;

/** Initializes the in-app logger and keeps the runtime Monet palette fresh per activity. */
public class NoAdApplication extends Application {
    @Override
    public void onCreate() {
        super.onCreate();
        AppLog.init(this);
        String version = "";
        try {
            PackageInfo info = getPackageManager().getPackageInfo(getPackageName(), 0);
            version = info.versionName == null ? "" : info.versionName;
        } catch (Exception ignored) {
        }
        AppLog.i("app", "NoAd " + (version.isEmpty() ? "" : version + " ") + "启动");
        registerActivityLifecycleCallbacks(new ActivityLifecycleCallbacks() {
            @Override
            public void onActivityCreated(Activity activity, Bundle savedInstanceState) {
            }

            @Override
            public void onActivityStarted(Activity activity) {
            }

            @Override
            public void onActivityResumed(Activity activity) {
                // First resume only records the fingerprint. If the wallpaper, system accent or
                // preset changed while the activity was in the background, it is recreated with
                // the new ThemePalette (state saved by the normal Activity lifecycle).
                ThemeManager.ensureFresh(activity);
            }

            @Override
            public void onActivityPaused(Activity activity) {
            }

            @Override
            public void onActivityStopped(Activity activity) {
            }

            @Override
            public void onActivitySaveInstanceState(Activity activity, Bundle outState) {
            }

            @Override
            public void onActivityDestroyed(Activity activity) {
            }
        });
    }
}
