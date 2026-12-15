return function(context)
    context.res:Json({ 
        code = 200, 
        -- 如果默认就是第0个，在多个转发后，它是一个列表
        ipaddress = context.req:RemoteAddress(),
        error = nil })
end
