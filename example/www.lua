-- 这是一个简单的www服务示例
-- 目前暂时处理Text

print("WEB Application" .. _VERSION);
print("WEB Application Root Path: " .. WebApp.GetRootPath());
-- 设置www服务的根目录
WebApp.SetServerPath(WebApp.GetRootPath() .. "/www");
print("WEB WWW Path: " .. WebApp.GetServerPath());
-- 设置www服务的缓存加载脚本，默认是true
-- false表示每次请求都会重新加载脚本，true表示只加载一次，后续请求直接使用缓存的脚本
WebApp.CachedLoadScript = false;
-- 设置www服务的开发模式，默认是false
-- 开启开发模式后，需要把错误反馈到浏览器上，方便调试
WebApp.DevelopmentMode = true;
-- 设置www服务的请求日志打印，默认是false
WebApp.PrintRequestLog = true;

-- 创建www服务
local server = WebApp.Create();
local server_https = WebApp.Create();

-- 全部Handlers
WebApp.AddHandler("GET", "/hello", "example/handlers/hello.lua");

-- 设置www服务监听端口，默认是绑定0.0.0.0或者IPv6的::
-- 默认不开启IPv6监听，如果需要开启IPv6监听，需要在Listen方法中传入参数IPv6:true
-- 只有server中才会有
server:Get("/hello", "example/handlers/hello.lua");

server:Listen(8080, function(err) 
    print("HTTP Server is running on port 8080");
end);

server_https:Get("/hello", "example/handlers/hello.lua");
server_https:All("/status", "example/handlers/status.lua", {
    -- 特殊需要，比如后台管理API
    WithUserStateManager = true,
    -- 本地域名访问才允许访问，比如 localhost, 127.0.0.1
    WithLocalAccessOnly = true,
    -- 本地回环访问才允许访问，比如 192.168.0.0/16,
    WithLoopbackAccessOnly = true
});

server_https:All("/ping", "example/handlers/ping.lua");
server_https:SetCertFiles("certs/www.crt", "certs/www.key");
-- 允许不安全的连接，主要是为了方便测试，生产环境请不要开启
-- 这个警告 “remote error: tls: unknown certificate”
server_https:AllowInsecureConnection(true);
server_https:Listen({ Port = 8443, IPv6 = true }, function(err) 
    print("HTTPS Server is running on port 8443");
end);

-- 启动www服务
WebApp.Run({server, server_https});

-- 关闭www服务 回收资源
print("WEB Application Release");
server:Close();
server_https:Close();