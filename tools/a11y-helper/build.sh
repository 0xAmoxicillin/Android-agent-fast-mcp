#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
SDK="${ANDROID_SDK_ROOT:-${ANDROID_HOME:-}}"
if [ -z "$SDK" ] || [ ! -d "$SDK/build-tools" ]; then
  for candidate in "$HOME/Library/Android/sdk" "$HOME/Android/Sdk"; do
    if [ -d "$candidate/build-tools" ]; then
      SDK="$candidate"
      break
    fi
  done
fi
BUILD_TOOLS="${BUILD_TOOLS:-}"
if [ -z "$BUILD_TOOLS" ]; then
  BUILD_TOOLS="$(ls -d "$SDK"/build-tools/* 2>/dev/null | sort -V | tail -1 || true)"
fi
PLATFORM="${PLATFORM:-}"
if [ -z "$PLATFORM" ]; then
  PLATFORM="$(ls -d "$SDK"/platforms/android-* 2>/dev/null | sort -V | tail -1 || true)"
fi
ANDROID_JAR="$PLATFORM/android.jar"
JAVA_HOME="${JAVA_HOME:-/opt/homebrew/opt/openjdk@21}"
OUT="$ROOT/bin/aam-a11y-helper.apk"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

if [ -z "$BUILD_TOOLS" ] || [ ! -x "$BUILD_TOOLS/d8" ] || [ ! -x "$BUILD_TOOLS/aapt2" ]; then
  echo "Android build-tools not found (set ANDROID_SDK_ROOT or BUILD_TOOLS)" >&2
  exit 1
fi
if [ -z "$PLATFORM" ] || [ ! -f "$PLATFORM/android.jar" ]; then
  echo "Android platform android.jar not found (set PLATFORM)" >&2
  exit 1
fi
if [ ! -x "$JAVA_HOME/bin/javac" ]; then
  echo "JDK 11+ not found (set JAVA_HOME); d8 requires it" >&2
  exit 1
fi

mkdir -p "$WORK/classes" "$WORK/dex" "$WORK/compiled"
JAVA_SOURCES=()
while IFS= read -r java_file; do
  JAVA_SOURCES+=("$java_file")
done < <(find "$ROOT/tools/a11y-helper/src" -name '*.java' -print)
if [ "${#JAVA_SOURCES[@]}" -eq 0 ]; then
  echo "no Java sources found" >&2
  exit 1
fi
"$JAVA_HOME/bin/javac" -source 8 -target 8 -cp "$ANDROID_JAR" -d "$WORK/classes" \
  "${JAVA_SOURCES[@]}"
CLASS_FILES=()
while IFS= read -r class_file; do
  CLASS_FILES+=("$class_file")
done < <(find "$WORK/classes" -name '*.class' -print)
if [ "${#CLASS_FILES[@]}" -eq 0 ]; then
  echo "no compiled classes found" >&2
  exit 1
fi
JAVA_HOME="$JAVA_HOME" "$BUILD_TOOLS/d8" --lib "$ANDROID_JAR" --min-api 24 \
  --output "$WORK/dex" "${CLASS_FILES[@]}"
"$BUILD_TOOLS/aapt2" compile --dir "$ROOT/tools/a11y-helper/res" -o "$WORK/compiled/"
"$BUILD_TOOLS/aapt2" link -o "$WORK/base.apk" \
  --manifest "$ROOT/tools/a11y-helper/AndroidManifest.xml" -I "$ANDROID_JAR" \
  --min-sdk-version 24 --target-sdk-version 32 -R "$WORK/compiled/"*.flat --auto-add-overlay
(cd "$WORK/dex" && zip -q -u "$WORK/base.apk" classes.dex)
"$BUILD_TOOLS/zipalign" -f 4 "$WORK/base.apk" "$WORK/aligned.apk"
JAVA_HOME="$JAVA_HOME" "$BUILD_TOOLS/apksigner" sign \
  --ks "$HOME/.android/debug.keystore" --ks-pass pass:android --key-pass pass:android \
  --out "$OUT" "$WORK/aligned.apk"
echo "built $OUT"
