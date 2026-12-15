package com.noad.app;

import android.os.Handler;
import android.os.Looper;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.TimeUnit;

/**
 * Runs a small set of fixed root commands. NoAd never opens a long-lived root
 * shell; every operation is a single su invocation with a timeout.
 */
final class RootShell {
    interface Callback {
        void onResult(String output, int exitCode, String error);
    }

    private static final ExecutorService EXECUTOR = Executors.newSingleThreadExecutor();
    private static final Handler MAIN = new Handler(Looper.getMainLooper());

    private RootShell() {}

    static void runAsync(String command, int timeoutSeconds, Callback callback) {
        EXECUTOR.execute(() -> {
            String output = "";
            String error = null;
            int exitCode = -1;
            Process process = null;
            try {
                process = startSu(command);
                process.getOutputStream().close();
                final InputStream in = process.getInputStream();
                final ByteArrayOutputStream buf = new ByteArrayOutputStream(4096);
                Thread reader = new Thread(() -> {
                    byte[] b = new byte[8192];
                    int n;
                    try {
                        while ((n = in.read(b)) > 0) {
                            if (buf.size() < 4 * 1024 * 1024) {
                                buf.write(b, 0, n);
                            }
                        }
                    } catch (IOException ignored) {
                    }
                }, "noad-su-reader");
                reader.setDaemon(true);
                reader.start();
                boolean finished = process.waitFor(timeoutSeconds, TimeUnit.SECONDS);
                if (!finished) {
                    process.destroy();
                    if (!process.waitFor(1500, TimeUnit.MILLISECONDS)) {
                        process.destroyForcibly();
                    }
                    error = "执行超时，请重试";
                }
                reader.join(1500);
                output = new String(buf.toByteArray(), StandardCharsets.UTF_8);
                if (finished) {
                    exitCode = process.exitValue();
                }
            } catch (IOException e) {
                error = "无法启动 Root Shell：" + (e.getMessage() == null ? e.toString() : e.getMessage());
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
                error = "操作被中断";
                if (process != null) {
                    process.destroy();
                }
            } catch (RuntimeException e) {
                error = "执行 Root 命令失败：" + e.toString();
            } finally {
                if (process != null) {
                    try {
                        process.destroy();
                    } catch (RuntimeException ignored) {
                    }
                }
            }
            final String fOutput = output;
            final String fError = error;
            final int fCode = exitCode;
            MAIN.post(() -> callback.onResult(fOutput, fCode, fError));
        });
    }

    private static Process startSu(String command) throws IOException {
        String[] candidates = new String[]{"su", "/system/bin/su", "/debug_ramdisk/su"};
        IOException last = null;
        for (String su : candidates) {
            try {
                ProcessBuilder pb = new ProcessBuilder(su, "-c", command);
                pb.redirectErrorStream(true);
                return pb.start();
            } catch (IOException e) {
                last = e;
            }
        }
        throw last == null ? new IOException("su not found") : last;
    }
}
