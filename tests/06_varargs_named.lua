-- 06_varargs_named.lua — 【Lua 5.5 新特性】具名 vararg 表 (varargparam ::= '...' [Name])
-- 在参数表末尾写 "...名字"（名字前无逗号）即可得到引用 vararg 表的只读局部变量。
-- 运行：./bin/lua tests/06_varargs_named.lua

local fmt = string.format

-- 具名 vararg 表：直接用名字访问参数，还能读字段 n
local function report(level, ... args)   -- ← 注意 "... args"（无逗号）
  print(fmt("级别 %s：收到 %d 个额外参数", level, args.n))
  for i = 1, args.n do
    print(fmt("  第 %d 个 = %s", i, tostring(args[i])))
  end
  return args.n
end
report("INFO", "disk", "cpu", "mem")

-- 与匿名写法（只写 "..."）对比：功能一致
local function plain(level, ...)
  return select("#", ...)
end
print("匿名写法参数个数:", plain("X", 1, 2, 3))

-- 具名 vararg 作为唯一参数
local function named_sum(... args)
  return args.n
end
print("具名写法字段 n:", named_sum("p", 10, 20))

-- vararg 表是只读的：对其赋值会报错
local function readonly_check(... args)
  local ok = pcall(function() args.x = 1 end)
  print("vararg 表只读:", not ok)
end
readonly_check()

-- 用具名 vararg 表实现求和
local function total(... args)
  local sum = 0
  for i = 1, args.n do sum = sum + args[i] end
  return sum
end
print("总和:", total(10, 20, 12))

-- 命名 vararg 表与常规参数列表共存
local function split(first, ... rest)
  return first, rest[1], rest[2]
end
print("拆分参数:", split("a", "b", "c"))
