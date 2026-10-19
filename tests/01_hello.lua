-- 01_hello.lua — 入门：注释、字符串、print、基本类型
-- 运行：./bin/lua tests/01_hello.lua

print("Hello, Lua " .. _VERSION .. "!")

-- 单行与长注释
--[[
  这是块注释，
  可跨越多行。
]]

print("值类型速查：")
local samples = { 42, 3.14, "文本", true, nil, print, {} }
for _, v in ipairs(samples) do
  -- v 为 nil 时 ipairs 会停止，单独打印 nil
  print("  " .. type(v))
end
print("  " .. type(nil))

print("字符串格式化：", string.format("%s = %d (%.2f)", "答案", 42, 42.0))
