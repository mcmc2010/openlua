-- 07_tables.lua — 表构造、方法、table 库、元表基础
-- 运行：./bin/lua tests/07_tables.lua

-- 表构造：数组部分 + 哈希部分 + 混合写法
local hero = {
  name = "战士",              -- 哈希字段
  hp = 100,
  "sword", "shield",          -- 数组部分 [1], [2]
  [99] = "稀有物品",
}
print("名字:", hero.name, " 第1格:", hero[1], " 长度 #hero:", #hero)

-- 嵌套表
hero.skills = { fire = 30, ice = 15 }
print("技能 fire =", hero.skills.fire)

-- table 库常用操作
local list = { 3, 1, 2 }
table.insert(list, 99)          -- 末尾追加
table.insert(list, 1, 0)        -- 插入到位置 1
print("插入后:", table.concat(list, ","))
table.sort(list)                -- 原地排序
print("排序后:", table.concat(list, ","))
print("删除末尾:", table.remove(list), "剩余:", table.concat(list, ","))
print("移动:", (table.unpack(table.move({1,2,3,4,5}, 2, 4, 1))))

-- table.pack / unpack：保留 nil 与长度
local packed = table.pack(1, nil, 3)
print("pack 的 n =", packed.n)

-- 元表：__index 链与 __tostring
local Base = { speak = function(self) return self.name .. " 说话" end }
local Animal = setmetatable({}, { __index = Base })
Animal.__index = Animal
local dog = setmetatable({ name = "旺财" }, Animal)
print("方法继承:", dog:speak())
print("自定义 tostring:", setmetatable({}, { __tostring = function() return "<obj>" end }))
