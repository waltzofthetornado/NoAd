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
import java.net.URLDecoder;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.ArrayList;
import java.util.Locale;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * Checks publicly hosted GitHub Releases without using the GitHub API. The
 * latest complete module zip can be downloaded, verified and copied to
 * Download/NoAd for manual installation in Magisk or KernelSU. No component in
 * the app installs a downloaded module update automatically.
 */
final class AppUpdater {
    private static final String RELEASE_ROOT = "https://github.com/waltzofthetornado/NoAd";
    private static final String RELEASES_LATEST = RELEASE_ROOT + "/releases/latest";
    private static final String RELEASE_MANIFEST = RELEASES_LATEST + "/download/update.json";
    private static final int CONNECT_TIMEOUT_MS = 15000;
    private static final int READ_TIMEOUT_MS = 60000;
    private static final long MAX_DOWNLOAD_BYTES = 128L * 1024L * 1024L;
    private static final int MAX_MANIFEST_BYTES = 1024 * 1024;

    private static final ExecutorService EXECUTOR = Executors.newSingleThreadExecutor();
    private static final Handler MAIN = new Handler(Looper.getMainLooper());

    static final class Release {
        Release apk;
        int versionCode;
        boolean isApp;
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

    interface SaveCallback {
        void onResult(String path, String error);
    }

    private AppUpdater() {}

    static void checkLatest(final ReleaseCallback callback) {
        EXECUTOR.execute(() -> {
            AppLog.i("update", "开始检查 GitHub Releases");
            Release release = null;
            String error = null;
            String manifestError = null;
            HttpURLConnection conn = null;
            try {
                conn = open(RELEASE_MANIFEST, "application/json");
                int code = conn.getResponseCode();
                if (code == 200) {
                    String body = readText(conn.getInputStream(), MAX_MANIFEST_BYTES);
                    release = parseRelease(new JSONObject(body));
                    if (release == null) {
                        manifestError = "发布清单中没有找到可用的模块安装包。";
                    }
                } else if (code == 404) {
                    manifestError = "未找到发布清单 update.json。";
                } else {
                    manifestError = "获取发布清单失败，HTTP " + code;
                }
            } catch (Exception e) {
                manifestError = "获取发布清单失败：" + message(e);
            } finally {
                if (conn != null) conn.disconnect();
            }

            if (release == null) {
                try {
                    release = fetchLatestFromRedirect();
                    if (release == null) {
                        error = manifestError != null
                                ? manifestError
                                : "未找到 Release 更新信息。请确认仓库已公开发布版本。";
                    }
                } catch (Exception e) {
                    error = "检查更新失败：" + message(e);
                }
            }
            if (release != null) {
                AppLog.i("update", "发现版本 " + release.tagName + " (" + release.assetName + ")");
            } else {
                AppLog.w("update", "检查更新失败: " + (error == null ? "未知错误" : error));
            }
            final Release fRelease = release;
            final String fError = error;
            MAIN.post(() -> callback.onResult(fRelease, fError));
        });
    }

    /**
     * Fallback for releases that do not carry update.json: /releases/latest
     * redirects to /releases/tag/&lt;tag&gt; on github.com, which is not an API
     * endpoint. Asset names are predictable from the tag.
     */
    private static Release fetchLatestFromRedirect() throws Exception {
        HttpURLConnection conn = null;
        try {
            conn = open(RELEASES_LATEST, "text/html,application/xhtml+xml", false);
            int code = conn.getResponseCode();
            if (code < 300 || code >= 400) return null;
            String tag = extractTagFromLocation(conn.getHeaderField("Location"));
            if (tag.isEmpty()) return null;
            Release release = new Release();
            release.tagName = tag;
            release.name = "NoAd " + tag;
            release.htmlUrl = RELEASE_ROOT + "/releases/tag/" + tag;
            release.assetName = "NoAd-" + tag + ".zip";
            release.downloadUrl = RELEASE_ROOT + "/releases/download/" + tag + "/" + release.assetName;
            release.sumsName = "SHA256SUMS-" + tag + ".txt";
            release.sumsUrl = RELEASE_ROOT + "/releases/download/" + tag + "/" + release.sumsName;
            return release;
        } finally {
            if (conn != null) conn.disconnect();
        }
    }

    private static String extractTagFromLocation(String location) {
        if (location == null) return "";
        int marker = location.indexOf("/releases/tag/");
        if (marker < 0) return "";
        String tag = location.substring(marker + "/releases/tag/".length());
        int query = tag.indexOf('?');
        if (query >= 0) tag = tag.substring(0, query);
        int hash = tag.indexOf('#');
        if (hash >= 0) tag = tag.substring(0, hash);
        try {
            tag = URLDecoder.decode(tag, "UTF-8");
        } catch (Exception ignored) {
            return "";
        }
        if (tag.isEmpty() || !tag.matches("[0-9A-Za-z._-]+")) return "";
        return tag;
    }

    static Release parseRelease(JSONObject json) {
        if (json == null) return null;
        Release release = new Release();
        release.tagName = json.optString("tag_name", "").trim();
        release.name = json.optString("name", "").trim();
        release.body = json.optString("body", "");
        release.htmlUrl = json.optString("html_url", "");
        if (release.htmlUrl.isEmpty() && !release.tagName.isEmpty()) {
            release.htmlUrl = RELEASE_ROOT + "/releases/tag/" + release.tagName;
        }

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
                if (name.equals("NoAd.apk")) {
                    Release apk = new Release();
                    apk.isApp = true;
                    apk.tagName = json.optString("apk_version", release.tagName);
                    apk.versionCode = json.optInt("apk_version_code", 0);
                    apk.assetName = name;
                    apk.size = asset.optLong("size", 0);
                    apk.digest = asset.optString("digest", "");
                    apk.downloadUrl = asset.optString("browser_download_url", "");
                    if (apk.downloadUrl.startsWith(RELEASE_ROOT + "/releases/download/")) release.apk = apk;
                } else if (lower.startsWith("sha256sums-v") && lower.endsWith(".txt")) {
                    sums = asset;
                } else if (lower.startsWith("noad-v") && lower.endsWith(".zip")
                        && !lower.startsWith("noad-source-")) {
                    if (chosen == null || name.equalsIgnoreCase(expectedName)) {
                        chosen = asset;
                    }
                }
            }
        }
        if (release.tagName.isEmpty()) return null;
        if (chosen == null && release.apk == null) return null;
        if (chosen != null) {
        release.assetName = chosen.optString("name", "");
        release.downloadUrl = chosen.optString("browser_download_url", "");
        release.digest = chosen.optString("digest", "");
        release.size = chosen.optLong("size", 0);
        if (!release.downloadUrl.startsWith(RELEASE_ROOT + "/releases/download/")) return null;
        }
        release.tagName = json.optString("module_version", release.tagName);
        if (sums != null) {
            release.sumsName = sums.optString("name", "");
            release.sumsUrl = sums.optString("browser_download_url", "");
            release.sumsDigest = sums.optString("digest", "");
        }
        if (release.apk != null) {
            release.apk.sumsUrl = release.sumsUrl;
            release.apk.sumsDigest = release.sumsDigest;
            release.apk.sumsName = release.sumsName;
        }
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

    interface Progress { void update(int percent); }
    static void download(final Context context, final Release release, final Progress progress, final FileCallback callback) {
        final Context app = context.getApplicationContext();
        EXECUTOR.execute(() -> {
            AppLog.i("update", "开始下载更新包 " + release.tagName + " (" + release.assetName + ")");
            File result = null;
            String error = null;
            File temp = null;
            HttpURLConnection conn = null;
            try {
                File dir = new File(app.getCacheDir(), "updates");
                if (!dir.exists() && !dir.mkdirs()) {
                    throw new IOException("无法创建更新缓存目录");
                }
                temp = new File(dir, release.isApp ? "pending.apk" : "download.part");
                File target = new File(dir, release.isApp ? "verified.apk" : "noad-update.zip");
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
                    copyLimited(in, out, MAX_DOWNLOAD_BYTES, contentLength > 0 ? contentLength : release.size, progress);
                }
                String expected = resolveDigest(release);
                if (expected == null || expected.isEmpty()) {
                    throw new IOException("发布资源缺少 SHA-256 校验值");
                }
                String actual = sha256Hex(temp);
                if (!actual.equalsIgnoreCase(expected)) {
                    throw new IOException("更新包 SHA-256 校验失败");
                }
                if (release.isApp) verifyApp(app, temp, release);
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
            if (result != null) {
                AppLog.i("update", "更新包下载并校验成功: " + result.length() + " 字节");
            } else {
                AppLog.w("update", "更新包下载失败: " + (error == null ? "未知错误" : error));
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

    /**
     * Copies a verified update zip out of the app cache into the shared
     * Download folder so the user can flash it manually. No installation
     * command is executed here.
     */
    static void saveToDownload(final Release release, final File zip, final SaveCallback callback) {
        if (zip == null || !zip.isFile()) {
            callback.onResult("", "更新包不存在");
            return;
        }
        String tag = release == null || release.tagName == null ? "" : release.tagName.trim();
        if (tag.matches("[0-9].*")) tag = "v" + tag;
        tag = tag.replaceAll("[^0-9A-Za-z._-]", "_");
        if (tag.isEmpty()) tag = "update";
        final String dest = "/sdcard/Download/NoAd/NoAd-" + tag + ".zip";
        final String command = "SRC=" + shellQuote(zip.getAbsolutePath()) + "\n"
                + "DST=" + shellQuote(dest) + "\n"
                + "mkdir -p /sdcard/Download/NoAd || { echo '无法创建 /sdcard/Download/NoAd 目录'; exit 2; }\n"
                + "cp \"$SRC\" \"$DST\" || { echo '无法将更新包写入 Download/NoAd'; exit 3; }\n"
                + "chmod 0644 \"$DST\" 2>/dev/null || true\n"
                + "if command -v restorecon >/dev/null 2>&1; then restorecon \"$DST\" >/dev/null 2>&1 || true; fi\n"
                + "echo \"$DST\"\n";
        AppLog.i("update", "保存更新包到 " + dest);
        RootShell.runAsync(command, 90, (output, exitCode, error) -> {
            if (error != null) {
                AppLog.w("update", "保存更新包失败: " + error);
                callback.onResult("", error);
            } else if (exitCode != 0) {
                String message = output == null ? "" : output.trim();
                if (message.isEmpty()) {
                    message = "保存更新包失败（退出码 " + exitCode + "）";
                } else {
                    message = message + "（退出码 " + exitCode + "）";
                }
                AppLog.w("update", "保存更新包失败: " + message);
                callback.onResult("", message);
            } else {
                AppLog.i("update", "更新包已保存: " + dest);
                callback.onResult(dest, null);
            }
        });
    }

    private static String shellQuote(String value) {
        return "'" + value.replace("'", "'\\''") + "'";
    }

    private static HttpURLConnection open(String address, String accept) throws IOException {
        return open(address, accept, true);
    }

    private static HttpURLConnection open(String address, String accept, boolean followRedirects)
            throws IOException {
        HttpURLConnection conn = (HttpURLConnection) new URL(address).openConnection();
        conn.setConnectTimeout(CONNECT_TIMEOUT_MS);
        conn.setReadTimeout(READ_TIMEOUT_MS);
        conn.setInstanceFollowRedirects(followRedirects);
        conn.setRequestProperty("User-Agent", "NoAd-Android");
        conn.setRequestProperty("Accept", accept);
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

    private static void copyLimited(InputStream in, FileOutputStream out, long maxBytes, long size, Progress progress)
            throws IOException {
        byte[] buffer = new byte[8192];
        long total = 0;
        int read;
        while ((read = in.read(buffer)) > 0) {
            total += read;
            if (total > maxBytes) throw new IOException("文件过大");
            out.write(buffer, 0, read);
            if (size > 0 && (total == size || total / 131072 != (total-read) / 131072)) {
                int percent = (int)Math.min(100, total * 100 / size);
                MAIN.post(() -> progress.update(percent));
            }
        }
    }

    @SuppressWarnings("deprecation")
    private static void verifyApp(Context app, File file, Release release) throws Exception {
        android.content.pm.PackageManager pm = app.getPackageManager();
        android.content.pm.PackageInfo installed = pm.getPackageInfo(app.getPackageName(), android.content.pm.PackageManager.GET_SIGNATURES);
        android.content.pm.PackageInfo next = pm.getPackageArchiveInfo(file.getAbsolutePath(), android.content.pm.PackageManager.GET_SIGNATURES);
        if (next == null || !installed.packageName.equals(next.packageName)) throw new IOException("APK 包名不匹配");
        if (next.versionCode <= installed.versionCode || (release.versionCode > 0 && next.versionCode != release.versionCode))
            throw new IOException("APK 版本不符合升级条件");
        if (installed.signatures == null || installed.signatures.length != 1 || !java.util.Arrays.equals(installed.signatures, next.signatures))
            throw new IOException("APK 签名不一致，已停止更新");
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
