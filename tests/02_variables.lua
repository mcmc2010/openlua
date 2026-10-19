-- 02_variables.lua — 动态类型、nil/boolean/number/string 基础
-- 运行：./bin/lua tests/02_variables.lua

-- 全局变量（未声明时默认读写，见 04 号脚本的 global 声明）
VERSION_TAG = "openlua-test"

-- 局部变量
local a, b, c = 1, 2
print("a, b, c =", a, b, c)   -- c 为 nil

-- 整数与浮点数
local i = 10
local f = 10.5
print("整数 10 是", math.type(i))
print("浮点 10.5 是", math.type(f))
print("整除 7//2 =", 7 // 2, " 取模 7%3 =", 7 % 3, " 幂 2^10 =", 2 ^ 10)

-- 字符串是不可变值；连接用 ..
local s = "Lua"
print("连接：", s .. " 5.5", #s .. " 个字节")

-- 逻辑运算的短路特性
local x = nil or "默认值"
local y = false and error("不会执行")
print("or 默认值：", x, "and 短路：", y)

-- 比较与相等
print("1 == 1.0 ?", 1 == 1.0)        -- 数值相等
print("'1' == 1 ?", "1" == 1)        -- 类型不同，不相等

-- 全局变量
print("全局 VERSION_TAG =", VERSION_TAG)
