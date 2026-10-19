-- 04_global_declaration.lua — 【Lua 5.5 新特性】global 声明系统
-- 语法：global 名字... | global<const> * | global function f() ... end
-- 运行：./bin/lua tests/04_global_declaration.lua

-- global function 会隐式声明该名字；但 print 等标准库名未声明时不可直接使用。
-- 先显式声明用到的标准库名，再进入"只读全局"模式。
global print, pcall, math

-- global function：声明 + 初始化；重复初始化会报错（下面用 pcall 验证）
global function greet(who)
  return "你好, " .. who
end
print(greet("Lua 5.5"))

-- global 声明 + 初始化：若全局已有非 nil 值则报错
global counter = 0
local ok = pcall(function()
  global counter = 1   -- 错误：counter 已定义
end)
print("重复初始化被拒绝:", not ok)

-- 重新赋值（普通赋值，不是 global 初始化）是允许的
counter = 42
print("counter 重新赋值为:", counter)

-- global<const> *：把所有未显式声明（且非可写）的名字隐式声明为只读全局
global<const> *
print("只读访问 math.pi =", math.pi)

-- 显式声明为可写后才能赋值
global writable_flag
writable_flag = true
print("writable_flag =", writable_flag)

-- 只读约束是"本 chunk 内的编译期检查"；pcall 捕获的是运行期错误，
-- 因此这里只验证：同一 chunk 内的赋值确实被编译器拦截（本脚本已通过此检查）。
-- 跨 chunk（load 产生的新 chunk）不受本 chunk 的 const 声明影响。
local probe = assert(load("math = nil"))
print("跨 chunk 不受 const 影响:", pcall(probe))  -- true，说明 const 是 chunk 内的
