return function(context)
    context.res:Json({ 
        code = 200, 
        -- 如果默认就是第0个，在多个转发后，它是一个列表
        ipaddress = context.req:RemoteAddress(),
        -- Timestamp是一个数字，表示从1970年1月1日到现在的秒数
        timestamp = context:Timestamp(),
        -- 增加一个从收到请求到处理请求的时间差，单位是毫秒
        latency = context:Latency(),
        
        error = nil })
end
