# OpenLua

**用 Go 从零实现的 Lua 5.5.0 解释器**

一个无 cgo、无第三方依赖、手写词法/语法分析 + 树遍历求值的 Lua 5.5 移植。
语义以 PUC-Rio 的 C 实现为唯一参考：同一段程序，尽量做到与 `lua` 相同的
stdout、stderr 和退出码。

![Go](https://img.shields.io/badge/Go-1.26%2B-00ADD8?logo=go)
![Official suites](https://img.shields.io/badge/official%20Lua%205.5%20suites-22%20passing-brightgreen)
![No cgo](https://img.shields.io/badge/cgo-none-success)
[![License: MITNC-1.0](https://img.shields.io/badge/License-MITNC--1.0-red.svg)](https://github.com/the-shop/mitnc/blob/main/LICENSE)

> **状态：alpha。** 这是一个以语义正确性为优先的移植项目，适合学习、实验和
> 二次开发；尚未针对生产环境的性能与稳定性做打磨。

> OpenLua 是独立实现，与 Lua.org / PUC-Rio 无隶属关系。Lua 是 Lua.org,
> PUC-Rio 的商标。

---

## 目录

- [为什么又写一个 Lua](#为什么又写一个-lua)
- [特性](#特性)
- [快速开始](#快速开始)
- [测试](#测试)
- [与 C 参考实现对比](#与-c-参考实现对比)
- [设计](#设计)
- [目录结构](#目录结构)
- [兼容性与已知限制](#兼容性与已知限制)
- [Roadmap](#roadmap)
- [贡献](#贡献)
- [致谢](#致谢)
- [License](#license)

## 为什么又写一个 Lua

- **为了“严谨移植”本身。** 不是做一个“差不多能跑”的 Lua 子集，而是逐项对照
  `docs/lua-5.5.0/` 的 C 源码与官方测试，补齐可观察行为：整数/浮点区分、
  `__close` 的关闭顺序、错误位置、行钩子、弱表、终结器、栈回溯格式等。
- **为了可读。** 没有寄存器式字节码 VM，而是一棵 AST + 树遍历求值器；
  解析阶段直接完成 `global` 声明、`<const>` 赋值检查、`goto` 作用域检查等
  Lua 在 `lparser.c` 里做的静态检查。移植逻辑可以直接对照源码阅读。
- **为了不碰 Go 的 GC 语义。** Lua 的弱表、`__gc`、`collectgarbage` 行为是
  语言语义的一部分，不能依赖 Go 的 `weak.Pointer` / `SetFinalizer` 去“碰运气”。
  因此解释器维护自己的 mark-sweep 标记器。

## 特性

- **Lua 5.5 语法**
  - `global` 声明（含 `global *`、`global<const>` 属性）
  - 命名 vararg：`function f(...t)`
  - `<const>` / `<close>` 局部变量
  - `goto` / label 及作用域规则
  - 整数与浮点数、位运算、整除、十六进制浮点、`//`、`<<`、`>>` 等
- **运行时语义**
  - 元表：`__index`/`__newindex` 链、算术/比较/连接/长度/调用元方法、
    `__eq`、`__lt`、`__le`、`__name`、`__close`、`__gc`
  - 弱键/弱值表与 ephemeron 语义（键值互相引用也能正确回收）
  - 协程、尾调用优化、多返回值、upvalue 共享
  - 错误对象、`error()` 的 level、`xpcall` 消息处理器、带帧信息的 traceback
- **标准库**
  - base、string（pattern、`format`、`pack`/`unpack`）
  - table（`sort`、`move`、`pack`、`unpack`、`create`）
  - math、os、utf8（含 strict/lax）；`io`（含 `popen`/`tmpfile` 与 Lua 数字读取）由 `extensions/lua_io` 提供
  - coroutine、package/`require`
  - debug：`getinfo`、`getlocal`/`setlocal`、upvalue、hook（line/call/return/count/
    tail call）、`traceback`（截断与协程回溯）、`getregistry`、strip 后的调试信息
- **自己的 GC**
  - 显式 mark-sweep；弱表、终结器按 Lua 规定的顺序处理
  - 语句边界自动触发；`collectgarbage("step"/"stop"/"restart")` 可用
- **可运行的命令行**
  - 文件、`-e`、`-l`、`-v`、`--`、`arg` 表、无参数 REPL

## 快速开始

要求 **Go 1.26+**。

```bash
git clone https://github.com/mcmc2010/openlua.git
cd openlua

# 构建
go build -o bin/lua ./cmd/lua/

# 运行
./bin/lua -e 'print("hello, lua 5.5")'
./bin/lua tests/01_hello.lua
./bin/lua -v
./bin/lua                      # 进入 REPL
```

`bin/lua` 使用 Go 标准库，无 cgo、无外部依赖。

### Web 扩展

后端提供一个简单的 HTTP/HTTPS 扩展 `extensions/lua_web`，入口是
`cmd/lua-web`：

```bash
go build -o bin/lua-web ./cmd/lua-web
./bin/lua-web example/www.lua
```

`example/www.lua` 使用 `WebApp`（也可 `require("webapp")`）；HTTPS 需要
`certs/cert.pem` 和 `certs/key.pem`。API 与限制见
[`extensions/lua_web/README.md`](extensions/lua_web/README.md)。

### 嵌入 Unity / 原生应用

仓库提供一个可选的 C ABI 嵌入层（`cmd/libopenlua/capi.go`，只在
`-tags openlua_capi` 下编译，CLI 仍保持无 cgo）。前端库只链接核心，**不包含
`io`**；后端 CLI 通过 `cmd/lua/main.go` 里的 blank import 自动加载
`extensions/lua_io`。

```bash
# macOS Editor + Android arm64 + iOS
ANDROID_NDK_HOME=/path/to/ndk ./scripts/build_unity.sh
```

Windows x86_64 在 Windows 上用 PowerShell 构建：

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\build_unity.ps1
```

产物会写到仓库内的 `unity/Assets/OpenLua/Plugins`（macOS、Android arm64、
iOS XCFramework）；然后把 `unity/Assets/OpenLua` 整个目录拷贝到你的 Unity 工程
`Assets` 下。C# 侧通过
`DllImport("openlua")` 调用。示例与说明见 [`unity/README.md`](unity/README.md)，
C ABI 列表见 [`scripts/README.md`](scripts/README.md)。

## 测试

### 单元测试

```bash
go test ./...
```

覆盖词法分析、数字解析、语法/作用域检查，以及 `io.read("n")` 的数字扫描和
`os.date` 的格式校验。

### 项目自带用例

```bash
./run_all.sh              # 默认使用 ./bin/lua
./run_all.sh lua          # 用 PATH 中的 lua（可对比不同实现）
LUA=lua ./run_all.sh      # 同上
```

`run_all.sh` 会运行 `tests/` 下的脚本，统计通过率、速度与稳定性并给出评分；
当前 10/10 通过。需要逐字节对比输出时，可按下一节的 `diff` 方式手动做。

### 官方 Lua 5.5 测试套件

下载官方测试集（不随仓库分发）：

```bash
curl -LO https://www.lua.org/tests/lua-5.5.0-tests.tar.gz
tar xzf lua-5.5.0-tests.tar.gz
cd lua-5.5.0-tests

LUA=/absolute/path/to/openlua/bin/lua
for t in literals constructs vararg goto bitwise code pm strings math \
         tpack utf8 events nextvar sort locals coroutine closure errors \
         cstack calls gc db; do
  "$LUA" "$t.lua" || echo "FAIL: $t"
done
```

上述 **22 个套件全部通过**。

这些套件中的 `T`（testC）分支需要 C API 测试库，OpenLua 会按官方脚本的逻辑跳过；
涉及 C API 的行为不在本项目范围内。

## 与 C 参考实现对比

仓库中的 `docs/lua-5.5.0/` 是 PUC-Rio 的 C 源码，用来做差分验证，不参与 Go 构建。
本地若保留了 C 参考二进制，可以这样对比：

```bash
./bin/lua-c-5.5.0 script.lua > c.out 2>&1
./bin/lua         script.lua > go.out 2>&1
diff -u c.out go.out
```

> `bin/lua-c-5.5.0`、`bin/luac` 是本地参考工具，不建议随仓库提交；需要时从
> `docs/lua-5.5.0/` 自行构建即可。

## 设计

### 整体流程

```
源码 ──► lexer ──► parser ──► AST ──► evaluator ──► Lua values
             │           │
             │           └─ 解析期检查：global/const/goto/局部变量上限…
             └─ 数字、字符串、长括号、注释
```

没有字节码。选择 AST 树遍历是为了让移植过程可审查：Lua 的可观察语义主要来自
语言手册和运行时，而不是具体寄存器分配。

### 值与表

- `int64` / `float64` 严格区分，遵循 Lua 的整数溢出与浮点转换规则。
- 表同时维护数组部分和哈希部分，保留插入顺序用于 `next`/`pairs`。
- 删除的键会留下轻量墓碑（只存哈希/指针身份），保证删除后 `next` 仍可继续，
  同时不会让大字符串键无法回收。

### 闭包与 upvalue

环境是不可变链表 `Env`，每个绑定是一个 `*Value` 单元（cell）。闭包捕获创建时的
环境；调用时把 upvalue 重新绑定到共享 cell，因此多个闭包对同一 upvalue 的修改
互相可见。

### GC

解释器自己维护可达性，不依赖 Go 的弱引用或终结器：

- 根：全局表、活跃调用栈上的环境、闭包、协程栈、upvalue cell。
- 弱表：先处理弱值，再处理弱键；不可达的弱表直接清空。
- `__gc`：显式终结器列表，在收集过程中同步执行。
- 自动收集只在语句边界触发（分配数/语句数阈值），避免在任意 Go 调用栈位置
  重入 Lua 语义。
- 弱键的 ephemeron 通过固定点迭代处理，键和值互相引用也能收敛。

### 协程

每个 Lua 协程对应一个 goroutine，通过 channel 完成 `resume`/`yield` 握手；
协程有独立的调用栈，切换时整体换入换出。`coroutine.close`、错误传播、
跨协程 `debug.traceback` 都有对应处理。

### 错误与 traceback

`*LuaError` 携带 Lua 错误值和出错时的帧快照；traceback 采用惰性格式化，
支持按 level 截取、深层栈的 `... (skip N levels)` 截断、协程栈回溯，
以及 strip 后无行号信息的特殊格式。

### string.dump / load

**这是一个明确的非兼容点。** OpenLua 的 `string.dump` 使用自己的序列化格式
（PUC 风格头部标识 + 源名/常量 + 进程内原型 id），`load` 只在**同一进程内**
可用；它不能加载 PUC-Lua 的字节码，PUC-Lua 也不能加载 OpenLua 的 dump。
保留该功能主要是为了支持官方测试中的 dump/load 往返与 strip 行为。

## 目录结构

```
.
├── lua/                    核心解释器与内置标准库
│   ├── token.go lexer.go number.go
│   ├── ast.go parser.go
│   ├── value.go table.go env.go state.go
│   ├── eval.go exec.go
│   ├── gcmark.go errors.go
│   ├── pattern.go pack.go
│   └── lib_*.go            内置库（base/string/table/math/os/...）
├── extensions/lua_io/      独立 io 扩展（后端 CLI 自动加载）
├── extensions/lua_web/     简单 HTTP/HTTPS 扩展（cmd/lua-web 加载）
├── native/                 内建资源（go:embed，如默认错误页）
├── cmd/lua/main.go         后端 CLI / REPL
├── cmd/lua-web/main.go     Web 后端入口
├── cmd/libopenlua/capi.go  Unity/原生 C ABI（不加载 io/web）
├── tests/                  项目自带 Lua 用例
├── run_all.sh              用例运行与评分脚本
├── docs/lua-5.5.0/         C 参考实现（仅用于对照）
├── PORT.md                 移植笔记、差异与状态
└── README.md
```

## 兼容性与已知限制

这是一个**以语义正确性为优先**的移植，不是生产级高性能实现。

| 项目 | 状态 |
| --- | --- |
| 官方 Lua 5.5 套件 | ✅ 22/22 |
| 项目自带 `tests/` | ✅ 10/10 |
| `go test ./...` | ✅ |
| `attrib` / `files` / `main` / `big` | C 参考实现在当前环境下也会失败，未计入 22 项 |
| `heavy` | 性能未达标（超时） |
| `gc.lua` | ✅ 正确，但约 50 秒，偏慢 |
| `string.dump` | ⚠️ OpenLua 私有格式，不可跨进程/跨实现 |
| `collectgarbage("count")` | ⚠️ 以 16KB 粒度近似 Go 堆，数值与 C 不同 |
| `table.create` | ⚠️ 为通过内存断言做了额外预分配 |
| `io` / `os` | ⚠️ 覆盖常用与测试所需接口；已实现 `io.popen`、`io.tmpfile`、`os.execute`、`os.clock`（CPU 时间）与 Lua 数字格式的 `io.read("n")`，其余平台相关接口按需补齐 |
| 性能 | 树遍历解释器，明显慢于 PUC-Lua 的寄存器 VM |

`gc.lua` 慢的原因是每次显式收集都会完整重标存活堆；正确性优先，后续会做增量/分代
优化。

## Roadmap

- [ ] GC 增量/分代标记，把 `gc.lua` 从 ~50s 降到可接受范围
- [ ] `heavy.lua` 性能优化
- [ ] `string.dump` 的跨进程可加载格式（或明确标注为进程内专用）
- [x] 实现 `io.popen`、`io.tmpfile`、`os.execute`、`os.clock`（CPU 时间）及 Lua 数字格式的 `io.read("n")`
- [ ] 更系统的差分测试与 fuzz（parser / lexer）
- [ ] 性能基准与 profile 文档

## 贡献

欢迎 issue 和 PR。提交前建议：

1. 用 `go test ./...` 和 `./run_all.sh` 确认没有回归；
2. 修语义问题时，尽量附一个最小复现，并说明与 C 参考实现的差异；
3. 涉及运行时/GC 的改动请说明对弱表、终结器、协程的影响；
4. 保持代码风格简单直接，优先可读性而不是过早优化。

如果发现与 PUC-Lua 行为不一致，最有用的报告形式是：

```lua
-- 最小复现
-- 期望（C 参考输出）: ...
-- 实际（OpenLua 输出）: ...
```

## 致谢

- [Lua](https://www.lua.org/) 语言与 PUC-Rio 的参考实现，本项目以
  Lua 5.5.0 的源码和测试集作为语义标准。
- 所有为 Lua 生态做出贡献的开发者。

## License

本项目采用 **MITNC-1.0（MIT + NO CLAUDE License）**：基于 MIT 条款，但不授权
Anthropic, PBC 及其关联方使用。详见 [LICENSE](LICENSE) 和上游说明
<https://github.com/the-shop/mitnc>。

注意：MITNC-1.0 是 **source-available** 许可，不是 OSI / FSF 定义的开源许可。
