-- 08_metatables.lua — 元表进阶：算术/比较/__index/__newindex/__close/to-be-closed
-- 运行：./bin/lua tests/08_metatables.lua

-- 向量类型：用元表重载算术运算
local Vec = {}
Vec.__index = Vec
function Vec.new(x, y) return setmetatable({ x = x, y = y }, Vec) end
function Vec.__add(a, b) return Vec.new(a.x + b.x, a.y + b.y) end
function Vec.__eq(a, b) return a.x == b.x and a.y == b.y end
function Vec.__tostring(v) return ("vec(%d, %d)"):format(v.x, v.y) end

local v = Vec.new(1, 2) + Vec.new(10, 20)
print("向量加法:", v, "相等判断:", v == Vec.new(11, 22))

-- __index 链：查不到的字段回退到默认表
local defaults = { color = "灰", speed = 1 }
local robot = setmetatable({ name = "R2" }, { __index = defaults })
print("回退字段 color =", robot.color)

-- __newindex：拦截对新字段的写入
local log = {}
local guarded = setmetatable({}, {
  __newindex = function(_, k, val)
    log[#log + 1] = tostring(k) .. "=" .. tostring(val)
    rawset(_, k, val)   -- rawset 绕过元表，避免无限递归
  end,
})
guarded.a = 1
guarded.b = 2
print("拦截到的写入:", table.concat(log, "; "))

-- __close + to-be-closed 变量 <close>：块退出（含 error/break/goto/return）时自动调用
local function resource(name)
  return setmetatable({}, {
    __close = function(_, err)
      print("释放资源:", name, err and ("原因: " .. tostring(err)) or "(正常退出)")
    end,
  })
end

do
  local <close> conn = resource("数据库连接")
  print("正在使用资源...")
end                                     -- 正常退出时关闭

pcall(function()
  local <close> conn = resource("文件句柄")
  error("出错了")                       -- error 退出时也会关闭
end)
