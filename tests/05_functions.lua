-- 05_functions.lua — 函数、闭包、多返回值、可变参数
-- 运行：./bin/lua tests/05_functions.lua

-- 函数是一等公民，可以放进表里
local function add(a, b)
  return a + b
end
print("add(2, 3) =", add(2, 3))

-- 多返回值
local function minmax(...)
  local mn, mx = math.min(...), math.max(...)
  return mn, mx
end
local lo, hi = minmax(9, 4, 7, 1)
print("minmax =", lo, hi)

-- 闭包：记住外层局部变量
local function make_counter()
  local count = 0
  return function()
    count = count + 1
    return count
  end
end
local c1, c2 = make_counter(), make_counter()
c1(); c1()
print("闭包计数器 c1 =", c1(), " c2 =", c2())

-- 方法（冒号语法：隐式 self）
local Account = {}
Account.__index = Account
function Account.new(owner)
  return setmetatable({ owner = owner, balance = 0 }, Account)
end
function Account:deposit(n)        -- 等价于 Account.deposit = function(self, n)
  self.balance = self.balance + n
end
local acc = Account.new("alice")
acc:deposit(100)
print("账户余额:", acc.balance)

-- 可变参数：匿名 vararg 表 ... 与表展开
local function count_args(...)
  return select("#", ...)
end
print("参数个数:", count_args("a", "b", "c"))
print("展开表:", table.unpack({ 1, 2, 3 }))
