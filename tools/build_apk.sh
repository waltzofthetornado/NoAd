#!/usr/bin/env bash
# Builds the NoAd settings APK without Gradle. Requires JDK 17+, the commands
# javac/jar/zip, and an Android SDK build-tools + platform jar.
#
# Optional environment overrides:
#   ANDROID_JAR, BUILD_TOOLS, AAPT2, ZIPALIGN, D8_JAR, APKSIGNER_JAR,
#   KEYSTORE, KS_PASS, KEY_ALIAS, KEY_PASS
#
# Signing material is intentionally not stored in this repository. Provide the
# signing key through the environment, or create an untracked
# tools/keystore.properties from tools/keystore.properties.example.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

# --- Android tools -----------------------------------------------------------
if [ -z "${ANDROID_JAR:-}" ]; then
  SDK="${ANDROID_SDK_ROOT:-${ANDROID_HOME:-$HOME/Android/Sdk}}"
  ANDROID_JAR="$(ls -1 "$SDK"/platforms/android-*/android.jar 2>/dev/null | sort -V | tail -1 || true)"
fi
[ -f "${ANDROID_JAR:-}" ] || { echo "error: ANDROID_JAR not found (set ANDROID_JAR)" >&2; exit 1; }

if [ -z "${BUILD_TOOLS:-}" ]; then
  SDK="${ANDROID_SDK_ROOT:-${ANDROID_HOME:-$HOME/Android/Sdk}}"
  BUILD_TOOLS="$(ls -1d "$SDK"/build-tools/* 2>/dev/null | sort -V | tail -1 || true)"
fi
[ -d "${BUILD_TOOLS:-}" ] || { echo "error: BUILD_TOOLS not found (set BUILD_TOOLS)" >&2; exit 1; }
AAPT2="${AAPT2:-$BUILD_TOOLS/aapt2}"
ZIPALIGN="${ZIPALIGN:-$BUILD_TOOLS/zipalign}"
D8_JAR="${D8_JAR:-$BUILD_TOOLS/lib/d8.jar}"
APKSIGNER_JAR="${APKSIGNER_JAR:-$BUILD_TOOLS/lib/apksigner.jar}"
[ -x "$AAPT2" ] || { echo "error: aapt2 not executable: $AAPT2" >&2; exit 1; }
[ -x "$ZIPALIGN" ] || { echo "error: zipalign not executable: $ZIPALIGN" >&2; exit 1; }
[ -f "$D8_JAR" ] || { echo "error: d8.jar not found: $D8_JAR" >&2; exit 1; }
[ -f "$APKSIGNER_JAR" ] || { echo "error: apksigner.jar not found: $APKSIGNER_JAR" >&2; exit 1; }

uname -s | grep -qi linux || { echo "error: this build script currently targets Linux hosts" >&2; exit 1; }

# --- version + signing -------------------------------------------------------
VERSION_NAME="$(sed -n 's/^version=//p' "$ROOT/module/module.prop" | head -1)"
VERSION_CODE="$(sed -n 's/^versionCode=//p' "$ROOT/module/module.prop" | head -1)"
# --- compile resources -------------------------------------------------------
BUILD="$ROOT/build/app"
rm -rf "$BUILD"
mkdir -p "$BUILD/gen" "$BUILD/classes" "$BUILD/dex" "$BUILD/pkg"

echo "  aapt2 compile"
"$AAPT2" compile --dir "$ROOT/app/res" -o "$BUILD/res.zip"
echo "  aapt2 link"
"$AAPT2" link -o "$BUILD/unsigned.apk" -I "$ANDROID_JAR" \
  --manifest "$ROOT/app/AndroidManifest.xml" --java "$BUILD/gen" \
  --min-sdk-version 26 --target-sdk-version 34 \
  --version-code "$VERSION_CODE" --version-name "$VERSION_NAME" \
  --auto-add-overlay "$BUILD/res.zip"

# --- compile Java ------------------------------------------------------------
echo "  javac"
mapfile -t JAVA_FILES < <(find "$ROOT/app/src" "$BUILD/gen" -name '*.java' | sort)
javac -encoding UTF-8 --release 8 -classpath "$ANDROID_JAR" -d "$BUILD/classes" "${JAVA_FILES[@]}"

echo "  d8"
jar cf "$BUILD/classes.jar" -C "$BUILD/classes" .
java -cp "$D8_JAR" com.android.tools.r8.D8 --release --min-api 26 \
  --lib "$ANDROID_JAR" --output "$BUILD/dex" "$BUILD/classes.jar"

# --- package + align + sign --------------------------------------------------
echo "  package + zipalign + sign"
cp "$BUILD/unsigned.apk" "$BUILD/pkg/NoAd-unsigned.apk"
cp "$BUILD/dex/classes.dex" "$BUILD/pkg/classes.dex"
( cd "$BUILD/pkg" && zip -q -j NoAd-unsigned.apk classes.dex )
"$ZIPALIGN" -f -p 4 "$BUILD/pkg/NoAd-unsigned.apk" "$BUILD/pkg/NoAd-aligned.apk"
if [ "${UNSIGNED_ONLY:-0}" = 1 ]; then
  echo "Unsigned build only: $BUILD/pkg/NoAd-aligned.apk"
  exit 0
fi
if [ -z "${KEYSTORE:-}" ]; then
  # Local, untracked signing setup. Neither path is present in a fresh checkout.
  KEYSTORE="$ROOT/app/keystore/noad-release.jks"
  if [ -f "$ROOT/tools/keystore.properties" ]; then
    # shellcheck disable=SC1091
    . "$ROOT/tools/keystore.properties"
    KEYSTORE="$ROOT/$storeFile"
    KS_PASS="${KS_PASS:-$storePassword}"
    KEY_ALIAS="${KEY_ALIAS:-$keyAlias}"
    KEY_PASS="${KEY_PASS:-$keyPassword}"
  fi
fi
[ -f "${KEYSTORE:-}" ] || { echo "error: keystore not found (set KEYSTORE)" >&2; exit 1; }
: "${KS_PASS:?missing keystore password}"
: "${KEY_ALIAS:?missing key alias}"
: "${KEY_PASS:?missing key password}"

export KS_PASS KEY_PASS
java -jar "$APKSIGNER_JAR" sign \
  --ks "$KEYSTORE" --ks-key-alias "$KEY_ALIAS" \
  --ks-pass "env:KS_PASS" --key-pass "env:KEY_PASS" \
  --min-sdk-version 26 \
  --v1-signing-enabled true --v2-signing-enabled true --v3-signing-enabled true \
  --out "$BUILD/pkg/NoAd.apk" "$BUILD/pkg/NoAd-aligned.apk"
java -jar "$APKSIGNER_JAR" verify --verbose --print-certs "$BUILD/pkg/NoAd.apk" > "$BUILD/pkg/signature.txt"

grep -qx 'Signer #1 certificate SHA-256 digest: c07664f20f16a7d468de94180f6435edc5b78501ba74b672ce7cda10ffdf530b' "$BUILD/pkg/signature.txt" || { echo 'NoAd release certificate mismatch' >&2; exit 1; }
mkdir -p "$ROOT/module/app" "$ROOT/dist"
cp "$BUILD/pkg/NoAd.apk" "$ROOT/module/app/NoAd.apk"
sha256sum "$ROOT/module/app/NoAd.apk" | cut -d " " -f1 > "$ROOT/module/app/sha256"
cp "$BUILD/pkg/NoAd.apk" "$ROOT/dist/NoAd.apk"
printf '%s\n' "$VERSION_CODE" > "$ROOT/module/app/versionCode"
echo "  APK: $ROOT/dist/NoAd.apk ($(wc -c < "$ROOT/dist/NoAd.apk") bytes, version $VERSION_NAME/$VERSION_CODE)"
