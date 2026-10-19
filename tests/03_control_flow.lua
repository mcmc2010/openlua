-- 03_control_flow.lua — if/while/repeat/for/goto
-- 运行：./bin/lua tests/03_control_flow.lua

-- if / elseif / else
local score = 85
local grade
if score >= 90 then
  grade = "A"
elseif score >= 80 then
  grade = "B"
else
  grade = "C"
end
print("分数", score, "等级", grade)

-- while
local n, sum = 1, 0
while n <= 5 do
  sum = sum + n
  n = n + 1
end
print("while 求和 1..5 =", sum)

-- repeat ... until（至少执行一次；条件在循环体内可见）
local k = 10
repeat
  k = k - 1
until k <= 3
print("repeat 直到 k <= 3, k =", k)

-- 数值 for（带步长；控制变量只读，见 08 号脚本）
for i = 10, 2, -4 do
  io.write(i, " ")
end
print()

-- 泛型 for + ipairs/pairs
local fruits = { "apple", "banana", "cherry" }
for idx, fruit in ipairs(fruits) do
  print("  [" .. idx .. "] = " .. fruit)
end
for key, value in pairs({ lang = "lua", ver = 5.5 }) do
  print("  pairs:", key, value)
end

-- goto 与标签（跳过一段代码）
for i = 1, 3 do
  if i == 2 then goto continue end
  print("goto 跳过第 2 次:", i)
  ::continue::
end
