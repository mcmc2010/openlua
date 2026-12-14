#!/usr/bin/env bash
# Build the OpenLua native libraries into this repository's unity/ staging
# directory.  Copy unity/Assets/OpenLua into your Unity project afterwards.
# The native library is built from cmd/libopenlua and contains the core only;
# the io extension is intentionally not linked.
#
#   ./scripts/build_unity.sh
#
# Environment:
#   OPENLUA_ANDROID_SDK  Android SDK root (also: ANDROID_SDK_ROOT, ANDROID_HOME,
#                        ANDROID_SDK_HOME; macOS default: ~/Library/Android/sdk)
#   OPENLUA_ANDROID_NDK  NDK root or a parent of versioned NDKs (also:
#                        ANDROID_NDK_HOME, ANDROID_NDK_ROOT; default: $SDK/ndk/latest)
#   OPENLUA_ANDROID_NDK_VERSION
#                        pick $SDK/ndk/<version> (e.g. 23.2.8568313)
#   MACOS_ARCH           universal (default), arm64, or amd64
#   ANDROID_16KB         1 to add the Android 15+ 16 KB page-size linker flag
#   BUILD_IOS            auto (default), 1, or 0
#   IOS_MIN_VERSION      minimum iOS version (default: 12.0)
#   GO                   go executable (default: go)
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
GO="${GO:-go}"
MACOS_ARCH="${MACOS_ARCH:-universal}"
BUILD_IOS="${BUILD_IOS:-auto}"
IOS_MIN_VERSION="${IOS_MIN_VERSION:-12.0}"

if ! command -v "$GO" >/dev/null 2>&1; then
  echo "error: go not found (set GO=/path/to/go)" >&2
  exit 1
fi

PLUGIN_ROOT="$ROOT/unity/Assets/OpenLua/Plugins"
MACOS_PLUGIN_DIR="$PLUGIN_ROOT/macOS"
ANDROID_PLUGIN_DIR="$PLUGIN_ROOT/Android/libs/arm64-v8a"
IOS_PLUGIN_DIR="$PLUGIN_ROOT/iOS"
mkdir -p "$MACOS_PLUGIN_DIR"
mkdir -p "$ANDROID_PLUGIN_DIR"

build_darwin_arch() {
  local arch="$1" out="$2"
  echo "==> macOS Editor: darwin/$arch"
  CGO_ENABLED=1 GOOS=darwin GOARCH="$arch" \
    "$GO" build -tags openlua_capi -buildmode=c-shared \
    -trimpath -ldflags="-s -w" \
    -o "$out" ./cmd/libopenlua
}

case "$MACOS_ARCH" in
  universal)
    build_darwin_arch arm64 /tmp/libopenlua-arm64.dylib
    build_darwin_arch amd64 /tmp/libopenlua-amd64.dylib
    echo "==> macOS Editor: lipo universal"
    lipo -create \
      /tmp/libopenlua-arm64.dylib \
      /tmp/libopenlua-amd64.dylib \
      -output "$MACOS_PLUGIN_DIR/libopenlua.dylib"
    ;;
  arm64|amd64)
    build_darwin_arch "$MACOS_ARCH" \
      "$MACOS_PLUGIN_DIR/libopenlua.dylib"
    ;;
  *)
    echo "error: MACOS_ARCH must be universal, arm64, or amd64" >&2
    exit 1
    ;;
esac

# ---------------------------------------------------------------- Android

# Resolve the Android SDK.  Project-specific override first, then the usual
# Android variables, then the macOS default location.
SDK="${OPENLUA_ANDROID_SDK:-${ANDROID_SDK_ROOT:-${ANDROID_HOME:-${ANDROID_SDK_HOME:-}}}}"
if [ -z "$SDK" ]; then
  for candidate in "$HOME/Library/Android/sdk" "$HOME/Android/Sdk"; do
    if [ -d "$candidate" ]; then
      SDK="$candidate"
      break
    fi
  done
fi

# Resolve the NDK: explicit override, then a requested version under
# $SDK/ndk, then the SDK's latest ndk, then ndk-bundle.  A parent directory
# containing versioned NDKs is also accepted.
NDK="${OPENLUA_ANDROID_NDK:-}"
if [ -z "$NDK" ] && [ -n "${OPENLUA_ANDROID_NDK_VERSION:-}" ] && [ -n "$SDK" ]; then
  if [ -d "$SDK/ndk/$OPENLUA_ANDROID_NDK_VERSION" ]; then
    NDK="$SDK/ndk/$OPENLUA_ANDROID_NDK_VERSION"
  fi
fi
if [ -z "$NDK" ]; then
  NDK="${ANDROID_NDK_HOME:-${ANDROID_NDK_ROOT:-}}"
fi
if [ -z "$NDK" ] && [ -n "$SDK" ] && [ -d "$SDK/ndk" ]; then
  NDK="$(ls -d "$SDK/ndk"/*/ 2>/dev/null | sort | tail -1)"
  NDK="${NDK%/}"
fi
if [ -z "$NDK" ] && [ -n "$SDK" ] && [ -d "$SDK/ndk-bundle" ]; then
  NDK="$SDK/ndk-bundle"
fi
if [ -z "$NDK" ]; then
  echo "error: Android NDK not found." >&2
  echo "  set OPENLUA_ANDROID_NDK or ANDROID_NDK_HOME," >&2
  echo "  or install an NDK under \$ANDROID_SDK_HOME/ndk." >&2
  exit 1
fi
if [ ! -d "$NDK/toolchains" ]; then
  # The variable may point at the parent of versioned NDK directories.
  NDK="$(ls -d "$NDK"/*/ 2>/dev/null | sort | tail -1)"
  NDK="${NDK%/}"
fi
if [ -z "$NDK" ] || [ ! -d "$NDK/toolchains" ]; then
  echo "error: could not locate NDK toolchains: $NDK" >&2
  exit 1
fi

HOST_TAG=darwin-x86_64
if [ -d "$NDK/toolchains/llvm/prebuilt/darwin-arm64" ]; then
  HOST_TAG=darwin-arm64
fi
CC_BIN="$NDK/toolchains/llvm/prebuilt/$HOST_TAG/bin/aarch64-linux-android21-clang"
if [ ! -x "$CC_BIN" ]; then
  echo "error: NDK clang not found: $CC_BIN" >&2
  exit 1
fi

ANDROID_LDFLAGS="-s -w"
if [ "${ANDROID_16KB:-0}" = "1" ]; then
  ANDROID_LDFLAGS="$ANDROID_LDFLAGS -extldflags=-Wl,-z,max-page-size=16384"
fi

echo "==> Android SDK: ${SDK:-<unset>}"
echo "==> Android NDK: $NDK"
echo "==> Android: arm64-v8a"
CGO_ENABLED=1 GOOS=android GOARCH=arm64 CC="$CC_BIN" \
  "$GO" build -tags openlua_capi -buildmode=c-shared \
  -trimpath -ldflags="$ANDROID_LDFLAGS" \
  -o "$ANDROID_PLUGIN_DIR/libopenlua.so" ./cmd/libopenlua
rm -f "$ANDROID_PLUGIN_DIR/libopenlua.h"

# ---------------------------------------------------------------- iOS

IOS_BUILT=0

build_ios_arch() {
  local sdk="$1" arch="$2" minflag="$3" out="$4"
  local sdkpath cc
  sdkpath="$(xcrun --sdk "$sdk" --show-sdk-path)"
  cc="$(xcrun --sdk "$sdk" --find clang)"
  echo "==> iOS: $sdk/$arch"
  CGO_ENABLED=1 GOOS=ios GOARCH="$arch" CC="$cc" \
    CGO_CFLAGS="-isysroot $sdkpath -arch $arch $minflag" \
    CGO_LDFLAGS="-isysroot $sdkpath -arch $arch $minflag" \
    "$GO" build -tags openlua_capi -buildmode=c-archive \
    -trimpath -ldflags="-s -w" -o "$out" ./cmd/libopenlua
}

if [ "$BUILD_IOS" != "0" ]; then
  if ! command -v xcrun >/dev/null 2>&1 ||
     ! command -v xcodebuild >/dev/null 2>&1 ||
     ! xcrun --sdk iphoneos --show-sdk-path >/dev/null 2>&1; then
    if [ "$BUILD_IOS" = "1" ]; then
      echo "error: Xcode/iOS SDK not available" >&2
      exit 1
    fi
    echo "==> iOS: skipped (Xcode/iOS SDK not available)"
  else
    mkdir -p "$IOS_PLUGIN_DIR"
    rm -rf /tmp/openlua-ios-headers
    mkdir -p /tmp/openlua-ios-headers

    build_ios_arch iphoneos arm64 \
      "-miphoneos-version-min=$IOS_MIN_VERSION" \
      /tmp/libopenlua-ios-device.a
    # Go's iOS c-archive mode only supports arm64.  This simulator slice is
    # for Apple Silicon Macs; Intel Macs cannot build an x86_64 iOS simulator
    # archive with the current Go toolchain.
    build_ios_arch iphonesimulator arm64 \
      "-mios-simulator-version-min=$IOS_MIN_VERSION" \
      /tmp/libopenlua-ios-sim-arm64.a

    cp /tmp/libopenlua-ios-device.h /tmp/openlua-ios-headers/libopenlua.h

    rm -rf "$IOS_PLUGIN_DIR/libopenlua.xcframework"
    xcodebuild -create-xcframework \
      -library /tmp/libopenlua-ios-device.a \
      -headers /tmp/openlua-ios-headers \
      -library /tmp/libopenlua-ios-sim-arm64.a \
      -headers /tmp/openlua-ios-headers \
      -output "$IOS_PLUGIN_DIR/libopenlua.xcframework"
    IOS_BUILT=1
  fi
fi

echo
echo "done:"
echo "  $MACOS_PLUGIN_DIR/libopenlua.dylib"
echo "  $ANDROID_PLUGIN_DIR/libopenlua.so"
if [ "$IOS_BUILT" = "1" ]; then
  echo "  $IOS_PLUGIN_DIR/libopenlua.xcframework"
fi
echo
echo "Copy unity/Assets/OpenLua into your Unity project."
echo "Windows x86_64 DLL: run scripts/build_unity.ps1 on Windows."
