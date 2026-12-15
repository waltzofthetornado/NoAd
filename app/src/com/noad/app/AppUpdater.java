package com.noad.app;

import android.content.Context;
import android.os.Handler;
import android.os.Looper;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.ArrayList;
import java.util.Locale;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * Checks GitHub Releases and installs the latest complete module zip through
 * KernelSU (ksud) or Magisk. The repository must be public for the app to read
 * the unauthenticated Releases API.
 */
final class AppUpdater {
    private static final String RELEASE_API =
            "https://api.github.com/repos/waltzofthetornado/NoAd/releases/latest";
    private static final int CONNECT_TIMEOUT_MS = 15000;
    private static final int READ_TIMEOUT_MS = 60000;
    private static final long MAX_DOWNLOAD_BYTES = 128L * 1024L * 1024L;

    private static final ExecutorService EXECUTOR = Executors.newSingleThreadExecutor();
    private static final Handler MAIN = new Handler(Looper.getMainLooper());

    static final class Release {
        String tagName = "";
        String name = "";
        String body = "";
        String htmlUrl = "";
        String assetName = "";
        String downloadUrl = "";
        String digest = "";
        long size = 0;
        String sumsName = "";
        String sumsUrl = "";
        String sumsDigest = "";
    }

    interface ReleaseCallback {
        void onResult(Release release, String error);
    }

    interface FileCallback {
        void onResult(File file, String error);
    }

    interface InstallCallback {
        void onResult(String output, String error);
    }

    private AppUpdater() {}

    static void checkLatest(final ReleaseCallback callback) {
        EXECUTOR.execute(() -> {
            Release release = null;
            String error = null;
            HttpURLConnection conn = null;
            try {
                conn = open(RELEASE_API, "application/vnd.github+json");
                int code = conn.getResponseCode();
                if (code == 200) {
                    String body = readText(conn.getInputStream(), 1024 * 1024);
                    release = parseRelease(new JSONObject(body));
                    if (release == null) {
                        error = "Release 中没有找到可用的模块安装包。";
                    }
                } else if (code == 404) {
                    error = "未找到 Release。请确认仓库为公开状态，并且已经发布版本。";
                } else if (code == 403 || code == 429) {
                    error = "GitHub API 请求受限，请稍后重试。";
                } else {
                    error = "GitHub API 返回 HTTP " + code;
                }
            } catch (Exception e) {
                error = "检查更新失败：" + message(e);
            } finally {
                if (conn != null) conn.disconnect();
            }
            final Release fRelease = release;
            final String fError = error;
            MAIN.post(() -> callback.onResult(fRelease, fError));
        });
    }

    static Release parseRelease(JSONObject json) {
        if (json == null) return null;
        Release release = new Release();
        release.tagName = json.optString("tag_name", "").trim();
        release.name = json.optString("name", "").trim();
        release.body = json.optString("body", "");
        release.htmlUrl = json.optString("html_url", "");

        JSONArray assets = json.optJSONArray("assets");
        JSONObject chosen = null;
        JSONObject sums = null;
        String expectedName = "NoAd-" + release.tagName + ".zip";
        if (assets != null) {
            for (int i = 0; i < assets.length(); i++) {
                JSONObject asset = assets.optJSONObject(i);
                if (asset == null) continue;
                String name = asset.optString("name", "");
                String lower = name.toLowerCase(Locale.ROOT);
                if (lower.startsWith("sha256sums-v") && lower.endsWith(".txt")) {
                    sums = asset;
                } else if (lower.startsWith("noad-v") && lower.endsWith(".zip")
                        && !lower.startsWith("noad-source-")) {
                    if (chosen == null || name.equalsIgnoreCase(expectedName)) {
                        chosen = asset;
                    }
                }
            }
        }
        if (chosen == null) return null;
        release.assetName = chosen.optString("name", "");
        release.downloadUrl = chosen.optString("browser_download_url", "");
        release.digest = chosen.optString("digest", "");
        release.size = chosen.optLong("size", 0);
        if (sums != null) {
            release.sumsName = sums.optString("name", "");
            release.sumsUrl = sums.optString("browser_download_url", "");
            release.sumsDigest = sums.optString("digest", "");
        }
        if (release.tagName.isEmpty() || release.downloadUrl.isEmpty()) return null;
        return release;
    }

    static boolean isNewer(String remoteVersion, String currentVersion) {
        return compareVersions(remoteVersion, currentVersion) > 0;
    }

    static int compareVersions(String a, String b) {
        int[] left = parseVersion(a);
        int[] right = parseVersion(b);
        int count = Math.max(left.length, right.length);
        for (int i = 0; i < count; i++) {
            int l = i < left.length ? left[i] : 0;
            int r = i < right.length ? right[i] : 0;
            if (l != r) return l < r ? -1 : 1;
        }
        return 0;
    }

    private static int[] parseVersion(String value) {
        if (value == null) return new int[0];
        String text = value.trim();
        if (text.startsWith("v") || text.startsWith("V")) text = text.substring(1);
        ArrayList<Integer> parts = new ArrayList<>();
        int i = 0;
        while (i < text.length()) {
            if (!Character.isDigit(text.charAt(i))) {
                i++;
                continue;
            }
            int start = i;
            while (i < text.length() && Character.isDigit(text.charAt(i))) i++;
            try {
                parts.add(Integer.parseInt(text.substring(start, i)));
            } catch (NumberFormatException e) {
                parts.add(0);
            }
        }
        int[] out = new int[parts.size()];
        for (int n = 0; n < out.length; n++) out[n] = parts.get(n);
        return out;
    }

    static void download(final Context context, final Release release, final FileCallback callback) {
        final Context app = context.getApplicationContext();
        EXECUTOR.execute(() -> {
            File result = null;
            String error = null;
            File temp = null;
            HttpURLConnection conn = null;
            try {
                File dir = new File(app.getCacheDir(), "updates");
                if (!dir.exists() && !dir.mkdirs()) {
                    throw new IOException("无法创建更新缓存目录");
                }
                temp = new File(dir, "download.part");
                File target = new File(dir, "noad-update.zip");
                if (temp.exists() && !temp.delete()) {
                    throw new IOException("无法清理旧的下载文件");
                }
                conn = open(release.downloadUrl, "application/octet-stream");
                conn.setRequestProperty("Accept", "*/*");
                int code = conn.getResponseCode();
                if (code != 200) {
                    throw new IOException("下载失败，HTTP " + code);
                }
                long contentLength = conn.getContentLengthLong();
                if (contentLength > MAX_DOWNLOAD_BYTES) {
                    throw new IOException("更新包过大");
                }
                try (InputStream in = conn.getInputStream();
                     FileOutputStream out = new FileOutputStream(temp)) {
                    copyLimited(in, out, MAX_DOWNLOAD_BYTES);
                }
                String expected = resolveDigest(release);
                if (expected == null || expected.isEmpty()) {
                    throw new IOException("发布资源缺少 SHA-256 校验值");
                }
                String actual = sha256Hex(temp);
                if (!actual.equalsIgnoreCase(expected)) {
                    throw new IOException("更新包 SHA-256 校验失败");
                }
                if (target.exists() && !target.delete()) {
                    throw new IOException("无法替换旧的更新包");
                }
                if (!temp.renameTo(target)) {
                    throw new IOException("无法保存下载的更新包");
                }
                temp = null;
                result = target;
            } catch (Exception e) {
                error = "下载更新失败：" + message(e);
            } finally {
                if (conn != null) conn.disconnect();
                if (temp != null) temp.delete();
            }
            final File fFile = result;
            final String fError = error;
            MAIN.post(() -> callback.onResult(fFile, fError));
        });
    }

    private static String resolveDigest(Release release) throws Exception {
        String digest = release.digest == null ? "" : release.digest.trim();
        if (digest.toLowerCase(Locale.ROOT).startsWith("sha256:")) {
            return digest.substring(7).trim();
        }
        if (release.sumsUrl == null || release.sumsUrl.isEmpty()) return "";

        HttpURLConnection conn = null;
        try {
            conn = open(release.sumsUrl, "application/octet-stream");
            conn.setRequestProperty("Accept", "*/*");
            int code = conn.getResponseCode();
            if (code != 200) {
                throw new IOException("下载校验文件失败，HTTP " + code);
            }
            byte[] bytes = readBytes(conn.getInputStream(), 256 * 1024);
            String sumsDigest = release.sumsDigest == null ? "" : release.sumsDigest.trim();
            if (sumsDigest.toLowerCase(Locale.ROOT).startsWith("sha256:")) {
                String expectedSums = sumsDigest.substring(7).trim();
                if (!sha256Hex(bytes).equalsIgnoreCase(expectedSums)) {
                    throw new IOException("校验文件 SHA-256 校验失败");
                }
            }
            String text = new String(bytes, StandardCharsets.UTF_8);
            for (String line : text.split("\\r?\\n")) {
                String trimmed = line.trim();
                if (trimmed.isEmpty() || trimmed.startsWith("#")) continue;
                String[] parts = trimmed.split("\\s+", 2);
                if (parts.length < 2) continue;
                String name = parts[1].trim();
                if (name.startsWith("*")) name = name.substring(1);
                if (name.equals(release.assetName) || name.endsWith("/" + release.assetName)) {
                    return parts[0].trim();
                }
            }
            return "";
        } finally {
            if (conn != null) conn.disconnect();
        }
    }

    static void installModule(final Context context, final File zip,
                              final InstallCallback callback) {
        if (zip == null || !zip.isFile()) {
            callback.onResult("", "更新包不存在");
            return;
        }
        String command = "SRC=" + shellQuote(zip.getAbsolutePath()) + "\n"
                + "DST=/data/local/tmp/noad-update.zip\n"
                + "cp \"$SRC\" \"$DST\" || { echo '无法复制更新包到 /data/local/tmp'; exit 2; }\n"
                + "chmod 0600 \"$DST\" 2>/dev/null\n"
                + "KS=\"\"\n"
                + "if [ -x /data/adb/ksud ]; then KS=/data/adb/ksud; "
                + "elif [ -x /data/adb/ksu/bin/ksud ]; then KS=/data/adb/ksu/bin/ksud; "
                + "elif command -v ksud >/dev/null 2>&1; then KS=\"$(command -v ksud)\"; fi\n"
                + "if [ -n \"$KS\" ]; then\n"
                + "  \"$KS\" module install \"$DST\"\n"
                + "  RC=$?\n"
                + "elif command -v magisk >/dev/null 2>&1; then\n"
                + "  magisk --install-module \"$DST\"\n"
                + "  RC=$?\n"
                + "elif [ -x /data/adb/magisk/magisk ]; then\n"
                + "  /data/adb/magisk/magisk --install-module \"$DST\"\n"
                + "  RC=$?\n"
                + "else\n"
                + "  echo '未找到 KernelSU（ksud）或 Magisk（magisk）安装管理器。'\n"
                + "  RC=127\n"
                + "fi\n"
                + "rm -f \"$DST\"\n"
                + "exit $RC\n";
        RootShell.runAsync(command, 240, (output, exitCode, error) -> {
            if (error != null) {
                callback.onResult(output, error);
            } else if (exitCode != 0) {
                String message = output == null ? "" : output.trim();
                if (message.isEmpty()) {
                    message = "安装管理器返回错误（退出码 " + exitCode + "）";
                } else {
                    message = message + "\n（退出码 " + exitCode + "）";
                }
                callback.onResult(output, message);
            } else {
                callback.onResult(output, null);
            }
        });
    }

    private static String shellQuote(String value) {
        return "'" + value.replace("'", "'\\''") + "'";
    }

    private static HttpURLConnection open(String address, String accept) throws IOException {
        HttpURLConnection conn = (HttpURLConnection) new URL(address).openConnection();
        conn.setConnectTimeout(CONNECT_TIMEOUT_MS);
        conn.setReadTimeout(READ_TIMEOUT_MS);
        conn.setInstanceFollowRedirects(true);
        conn.setRequestProperty("User-Agent", "NoAd-Android");
        conn.setRequestProperty("Accept", accept);
        conn.setRequestProperty("X-GitHub-Api-Version", "2022-11-28");
        return conn;
    }

    private static byte[] readBytes(InputStream in, int maxBytes) throws IOException {
        try (InputStream input = in; ByteArrayOutputStream out = new ByteArrayOutputStream()) {
            byte[] buffer = new byte[8192];
            int total = 0;
            int read;
            while ((read = input.read(buffer)) > 0) {
                total += read;
                if (total > maxBytes) throw new IOException("响应内容过大");
                out.write(buffer, 0, read);
            }
            return out.toByteArray();
        }
    }

    private static String readText(InputStream in, int maxBytes) throws IOException {
        return new String(readBytes(in, maxBytes), StandardCharsets.UTF_8);
    }

    private static void copyLimited(InputStream in, FileOutputStream out, long maxBytes)
            throws IOException {
        byte[] buffer = new byte[8192];
        long total = 0;
        int read;
        while ((read = in.read(buffer)) > 0) {
            total += read;
            if (total > maxBytes) throw new IOException("文件过大");
            out.write(buffer, 0, read);
        }
    }

    private static String sha256Hex(File file) throws Exception {
        MessageDigest digest = MessageDigest.getInstance("SHA-256");
        try (InputStream in = new FileInputStream(file)) {
            byte[] buffer = new byte[8192];
            int read;
            while ((read = in.read(buffer)) > 0) {
                digest.update(buffer, 0, read);
            }
        }
        return hex(digest.digest());
    }

    private static String sha256Hex(byte[] bytes) throws Exception {
        MessageDigest digest = MessageDigest.getInstance("SHA-256");
        digest.update(bytes);
        return hex(digest.digest());
    }

    private static String hex(byte[] bytes) {
        StringBuilder out = new StringBuilder(bytes.length * 2);
        for (byte b : bytes) {
            out.append(String.format(Locale.ROOT, "%02x", b & 0xff));
        }
        return out.toString();
    }

    private static String message(Throwable e) {
        String m = e.getMessage();
        return m == null || m.isEmpty() ? e.toString() : m;
    }
}
