package com.noad.app;

import android.app.Application;
import android.content.pm.PackageInfo;

/** Initializes the in-app logger before any activity starts. */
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
    }
}
