-- 10_stdlib_io.lua — 标准库综合：string 模式匹配/pack、os、io、math、错误处理
-- 运行：./bin/lua tests/10_stdlib_io.lua

-- string：查找、匹配、替换、gmatch 迭代
local text = "name=lua; version=5.5; type=language"
print("find:", string.find(text, "version=(%S+)"))
print("match:", string.match(text, "type=(%w+)"))
print("gsub 次数:", (string.gsub(text, "=", " -> ")))
for k, v in string.gmatch(text, "(%w+)=(%S+);?") do
  print("  gmatch:", k, "=", v)
end

-- string.pack / unpack：二进制序列化（5.3+）
local bin = string.pack(">I4 d", 0x12345678, 3.14)
print("pack 长度:", #bin, "unpack:", string.unpack(">I4 d", bin))

-- utf8 库
local zh = "你好, 世界"
print("utf8 字符数:", utf8.len(zh), "码点:", utf8.codepoint(zh, 1, 3))

-- math 库
print("math:", math.max(3, 9, 1), math.floor(3.7), math.type(1), math.type(1.0))

-- os 库：时间与环境
print("os.date:", os.date("%Y-%m-%d %H:%M", 0))   -- UTC 纪元时间
print("os.getenv(HOME) 存在:", os.getenv("HOME") ~= nil)

-- io 库：写临时文件再读回（不依赖外部命令，跨平台安全）
local tmp = os.tmpname()
local f = assert(io.open(tmp, "w"))
f:write("第一行\n第二行\n")
f:close()

for line in io.lines(tmp) do
  print("读取:", line)
end
os.remove(tmp)

-- 错误处理：assert / pcall / xpcall + traceback
local ok, err = pcall(function() error("自定义错误") end)
print("pcall 捕获:", ok, err)

local ok2, tb = xpcall(function() error("带栈回溯") end, debug.traceback)
print("xpcall 栈回溯包含 traceback:", string.find(tb, "stack traceback") ~= nil)

-- string.dump + load：函数字节码往返（同一解释器内）
local bytecode = string.dump(function(x) return x * 2 end)
local roundtrip = assert(load(bytecode))
print("字节码往返:", roundtrip(21))

print("=== 全部 10 个测试脚本运行完毕 ===")
