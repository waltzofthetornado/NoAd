package com.noad.app;

import android.content.Context;
import android.util.Log;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileOutputStream;
import java.io.RandomAccessFile;
import java.nio.charset.StandardCharsets;
import java.text.SimpleDateFormat;
import java.util.Date;
import java.util.Locale;

/**
 * Small, dependency-free application log stored under the app's private files
 * directory. It backs the "应用" tab in LogsActivity and mirrors every entry to
 * logcat for development. Messages must not contain credentials.
 */
final class AppLog {
    private static final String TAG = "NoAd";
    private static final String FILE_NAME = "app.log";
    private static final long MAX_FILE_BYTES = 512L * 1024L;
    private static final int MAX_TAIL_BYTES = 128 * 1024;

    private static Context appContext;

    private AppLog() {}

    static synchronized void init(Context context) {
        if (context != null) {
            appContext = context.getApplicationContext();
        }
    }

    static void d(String tag, String message) {
        write(Log.DEBUG, "D", tag, message);
    }

    static void i(String tag, String message) {
        write(Log.INFO, "I", tag, message);
    }

    static void w(String tag, String message) {
        write(Log.WARN, "W", tag, message);
    }

    static void e(String tag, String message) {
        write(Log.ERROR, "E", tag, message);
    }

    static File file() {
        Context context = appContext;
        if (context == null) return null;
        return new File(new File(context.getFilesDir(), "logs"), FILE_NAME);
    }

    private static synchronized void write(int priority, String level, String tag, String message) {
        String safeTag = tag == null ? "app" : tag;
        String safeMessage = message == null ? "" : message.replace('\r', ' ').replace('\n', ' ');
        Log.println(priority, TAG, "[" + safeTag + "] " + safeMessage);
        Context context = appContext;
        if (context == null) return;
        try {
            File dir = new File(context.getFilesDir(), "logs");
            if (!dir.exists() && !dir.mkdirs()) return;
            File target = new File(dir, FILE_NAME);
            if (target.length() > MAX_FILE_BYTES) {
                // Keep the log bounded. The viewer reads the most recent lines,
                // so resetting a very old file is preferable to unbounded growth.
                try (FileOutputStream reset = new FileOutputStream(target, false)) {
                    // truncate
                }
            }
            String stamp = new SimpleDateFormat("yyyy-MM-dd HH:mm:ss", Locale.US).format(new Date());
            String line = stamp + " " + level + " [" + safeTag + "] " + safeMessage + "\n";
            try (FileOutputStream out = new FileOutputStream(target, true)) {
                out.write(line.getBytes(StandardCharsets.UTF_8));
            }
        } catch (Exception ignored) {
            // Diagnostics must never impact the UI or module operations.
        }
    }

    static synchronized String readTail(int maxLines) {
        int wanted = maxLines <= 0 ? 300 : maxLines;
        File target = file();
        if (target == null || !target.isFile()) return "";
        try (RandomAccessFile raf = new RandomAccessFile(target, "r")) {
            long length = raf.length();
            int size = (int) Math.min(length, (long) MAX_TAIL_BYTES);
            long start = length - size;
            raf.seek(start);
            byte[] bytes = new byte[size];
            int read = 0;
            while (read < size) {
                int n = raf.read(bytes, read, size - read);
                if (n < 0) break;
                read += n;
            }
            if (start > 0) {
                int newline = -1;
                for (int i = 0; i < read; i++) {
                    if (bytes[i] == '\n') {
                        newline = i;
                        break;
                    }
                }
                if (newline >= 0) {
                    byte[] trimmed = new byte[read - newline - 1];
                    System.arraycopy(bytes, newline + 1, trimmed, 0, trimmed.length);
                    bytes = trimmed;
                    read = trimmed.length;
                } else {
                    bytes = new byte[0];
                    read = 0;
                }
            }
            String text = new String(bytes, 0, read, StandardCharsets.UTF_8);
            text = text.replace("\r", "");
            String[] lines = text.isEmpty() ? new String[0] : text.split("\n", -1);
            int startLine = Math.max(0, lines.length - wanted);
            StringBuilder out = new StringBuilder();
            for (int i = startLine; i < lines.length; i++) {
                if (i > startLine) out.append('\n');
                out.append(lines[i]);
            }
            return out.toString();
        } catch (Exception e) {
            return "";
        }
    }

    static String diagnosticsSummary() {
        File target = file();
        return target == null ? "日志文件不可用" : target.getAbsolutePath();
    }
}
