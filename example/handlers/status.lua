return function(context)
    local m = context.user_state_manager
    local stats = m:Stats()
    context.res:Json({
        code = 200,
        active = stats.active,
        max_active = stats.max_active,
        total_created = stats.total_created,
        total_closed = stats.total_closed,
        states = m:List(),
    })
end
