# OpenLua for Unity

This folder is the build staging area. The scripts write the native libraries
into `unity/Assets/OpenLua/Plugins`; then copy the whole `unity/Assets/OpenLua`
folder into your Unity project.

## Build

### macOS + Android + iOS (run on macOS)

```bash
./scripts/build_unity.sh
```

This produces, inside this repository:

```
unity/Assets/OpenLua/Plugins/macOS/libopenlua.dylib
unity/Assets/OpenLua/Plugins/Android/libs/arm64-v8a/libopenlua.so
unity/Assets/OpenLua/Plugins/iOS/libopenlua.xcframework
```

Then copy `unity/Assets/OpenLua` into your Unity project's `Assets` folder.

macOS builds a universal dylib (arm64 + x86_64) by default. Android only builds
arm64-v8a. iOS builds an XCFramework with device arm64 and simulator arm64.

Environment variables:

- `OPENLUA_ANDROID_SDK` / `ANDROID_SDK_ROOT` / `ANDROID_HOME` / `ANDROID_SDK_HOME` — Android SDK root. On macOS the script falls back to `$HOME/Library/Android/sdk`.
- `OPENLUA_ANDROID_NDK` / `ANDROID_NDK_HOME` / `ANDROID_NDK_ROOT` — NDK root, a parent directory containing versioned NDKs, or unset to use `$SDK/ndk/<latest>`.
- `OPENLUA_ANDROID_NDK_VERSION` — pick a specific NDK under `$SDK/ndk`, e.g. `23.2.8568313` for Unity 2022.3.
- `MACOS_ARCH` — `universal` (default), `arm64`, or `amd64`.
- `ANDROID_16KB=1` — add the Android 15+ 16 KB page-size linker flag.
- `BUILD_IOS` — `auto` (default), `1`, or `0`; requires Xcode.
- `IOS_MIN_VERSION` — minimum iOS version (default `12.0`).

### Windows x86_64 (run on Windows)

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\build_unity.ps1
```

`GO` and `OPENLUA_CC` can also be set as environment variables instead of
parameters.

This produces, inside this repository:

```
unity\Assets\OpenLua\Plugins\x86_64\openlua.dll
```

Then copy `unity\Assets\OpenLua` into your Unity project's `Assets` folder.

The same DLL is used by the Unity Editor and Windows standalone players.
Requirements: Go 1.26+ and MinGW-w64 `gcc` in `PATH`.

## Unity import settings

- `Assets/OpenLua/Plugins/macOS/libopenlua.dylib`: Platform = Editor/macOS.
- `Assets/OpenLua/Plugins/Android/libs/arm64-v8a/libopenlua.so`: Platform = Android,
  CPU = ARM64.
- `Assets/OpenLua/Plugins/iOS/libopenlua.xcframework`: Platform = iOS.
- `Assets/OpenLua/Plugins/x86_64/openlua.dll`: Platform = Windows, CPU = x86_64.

`DllImport("openlua")` resolves to `libopenlua.dylib`, `libopenlua.so`, and
`openlua.dll` automatically. On iOS the C# wrapper uses
`DllImport("__Internal")` and links `libopenlua.xcframework` statically.

## Usage

```csharp
using OpenLua;

var lua = new LuaState();
lua.SetGlobalString("who", "Unity");

string output = lua.DoString(@"
    print('hello ' .. who)
    answer = 6 * 7
");
Debug.Log(output);
Debug.Log(lua.GetGlobalNumber("answer"));

lua.Dispose();
```

`print` is captured and returned from `DoString`. `os.exit` is disabled in
embedded mode. The frontend does not link `lua_io`, so `io` is absent; if a host
links an io extension, its `io.write` is captured too.

## Limits

- All calls must be on the Unity main thread.
- Call `Dispose()` from `OnDestroy` / `OnApplicationQuit`. Suspended coroutines
  are closed by `OpenLua_CloseState`.
- The Unity/native frontend does **not** link `extensions/lua_io`, so the Lua
  `io` table is absent. Use host callbacks/`DoString` or add a host VFS later.
- `os` remains in the core for now. `os.execute` is platform-dependent and is
  stubbed on iOS; `io.popen` is only available when the backend `lua_io`
  extension is linked.
- iOS uses `-buildmode=c-archive` packaged as an XCFramework and
  `DllImport("__Internal")`. The simulator slice is arm64 only; Intel Mac
  simulators are not supported by Go's iOS c-archive mode. `io.popen` and
  `os.execute` return "not supported" on iOS.
- Godot can consume the same C ABI through a GDExtension shim later.
