-- 09_coroutines.lua — 协程：生产者/消费者、wrap、状态查询
-- 运行：./bin/lua tests/09_coroutines.lua

-- 基本用法：create / resume / yield / status
local co = coroutine.create(function(a, b)
  print("协程内收到:", a, b)
  local c = coroutine.yield(a + b)      -- 让出，携带结果
  print("恢复后收到:", c)
  return "完成"
end)

print("状态(suspended):", coroutine.status(co))
print("第一次恢复:", coroutine.resume(co, 2, 3))   -- true, 5
print("状态(suspended):", coroutine.status(co))
print("第二次恢复:", coroutine.resume(co, "hello"))-- true, 完成
print("状态(dead):", coroutine.status(co))

-- 生产者/消费者模式
local function producer()
  return coroutine.wrap(function()
    for i = 1, 3 do
      coroutine.yield("产品 " .. i)
    end
  end)
end

local function consumer(prod)
  while true do
    local item = prod()
    if item == nil then break end
    print("消费:", item)
  end
end
consumer(producer())

-- coroutine.isyieldable / running
print("主线程可让出?", coroutine.isyieldable())       -- false
local co2 = coroutine.create(function()
  print("协程内可让出?", coroutine.isyieldable())
end)
coroutine.resume(co2)

-- 错误处理：resume 捕获协程内错误
local bad = coroutine.create(function() error("协程内部错误") end)
local ok, msg = coroutine.resume(bad)
print("错误被捕获:", ok, "|", msg)
