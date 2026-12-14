# OpenLua native library builds

The embeddable library is built from `cmd/libopenlua/capi.go`, which is only compiled with
the `openlua_capi` build tag. It imports only the `lua` core package, so the
frontend does not include `io`. The backend CLI imports
`openlua/extensions/lua_io` and gets `io` automatically. The normal CLI build
remains cgo-free:

```bash
go build -o bin/lua ./cmd/lua/
```

## macOS Editor + Android arm64 + iOS

```bash
# macOS default SDK location is $HOME/Library/Android/sdk.
# Override with OPENLUA_ANDROID_SDK / ANDROID_SDK_ROOT / ANDROID_HOME /
# ANDROID_SDK_HOME, and the NDK with OPENLUA_ANDROID_NDK / ANDROID_NDK_HOME /
# ANDROID_NDK_ROOT. Pin a specific NDK with OPENLUA_ANDROID_NDK_VERSION,
# e.g. OPENLUA_ANDROID_NDK_VERSION=23.2.8568313.
OPENLUA_ANDROID_SDK=$HOME/applications/android/sdk \
./scripts/build_unity.sh
```

Outputs (inside this repository):

- `unity/Assets/OpenLua/Plugins/macOS/libopenlua.dylib`
- `unity/Assets/OpenLua/Plugins/Android/libs/arm64-v8a/libopenlua.so`
- `unity/Assets/OpenLua/Plugins/iOS/libopenlua.xcframework` (if Xcode is available)

Then copy `unity/Assets/OpenLua` into your Unity project's `Assets` folder.

iOS can be skipped with `BUILD_IOS=0`; `BUILD_IOS=1` makes a missing Xcode/iOS
SDK an error. The simulator slice is arm64 only because Go's iOS `c-archive`
mode does not support x86_64.

## Windows x86_64

Run on Windows with MinGW-w64 `gcc` in `PATH`:

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\build_unity.ps1
```

`GO` and `OPENLUA_CC` can be set as environment variables instead of parameters.

Output (inside this repository):

- `unity\Assets\OpenLua\Plugins\x86_64\openlua.dll`

Then copy `unity\Assets\OpenLua` into your Unity project's `Assets` folder.

## Manual builds

macOS:

```bash
CGO_ENABLED=1 go build -tags openlua_capi -buildmode=c-shared \
  -o libopenlua.dylib ./cmd/libopenlua
```

Android arm64:

```bash
CGO_ENABLED=1 GOOS=android GOARCH=arm64 \
  CC=$NDK/toolchains/llvm/prebuilt/darwin-x86_64/bin/aarch64-linux-android21-clang \
  go build -tags openlua_capi -buildmode=c-shared -o libopenlua.so ./cmd/libopenlua
```

iOS device arm64:

```bash
SDK=$(xcrun --sdk iphoneos --show-sdk-path)
CC=$(xcrun --sdk iphoneos --find clang)
CGO_ENABLED=1 GOOS=ios GOARCH=arm64 CC="$CC" \
  CGO_CFLAGS="-isysroot $SDK -arch arm64 -miphoneos-version-min=12.0" \
  CGO_LDFLAGS="-isysroot $SDK -arch arm64 -miphoneos-version-min=12.0" \
  go build -tags openlua_capi -buildmode=c-archive -o libopenlua.a ./cmd/libopenlua
```

Windows x86_64:

```powershell
$env:CGO_ENABLED="1"; $env:GOOS="windows"; $env:GOARCH="amd64"; $env:CC="gcc"
go build -tags openlua_capi -buildmode=c-shared -o openlua.dll ./cmd/libopenlua
```

## C ABI

Exported from `cmd/libopenlua/capi.go`:

```c
uintptr_t OpenLua_NewState(void);
void      OpenLua_CloseState(uintptr_t state);
char*     OpenLua_DoString(uintptr_t state, const char* code, const char* chunk);
char*     OpenLua_GetOutput(uintptr_t state);
void      OpenLua_Free(char* p);

int       OpenLua_SetGlobalString(uintptr_t, const char* name, const char* value);
char*     OpenLua_GetGlobalString(uintptr_t, const char* name);
int       OpenLua_SetGlobalNumber(uintptr_t, const char* name, double value);
double    OpenLua_GetGlobalNumber(uintptr_t, const char* name);
int       OpenLua_SetGlobalBool(uintptr_t, const char* name, int value);
int       OpenLua_GetGlobalBool(uintptr_t, const char* name);
```

`OpenLua_DoString` returns `NULL` on success or an allocated error string.
`OpenLua_GetOutput` returns captured `print`/`io.write` output, or `NULL`.
Free returned strings with `OpenLua_Free`.
