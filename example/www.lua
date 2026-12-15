-- 这是一个简单的www服务示例
-- 目前暂时处理Text

print("WEB Application" .. _VERSION);
print("WEB Application Root Path: " .. WebApp.GetRootPath());
-- 设置www服务的根目录
WebApp.SetServerPath(WebApp.GetRootPath() .. "/www");
print("WEB WWW Path: " .. WebApp.GetServerPath());

-- 创建www服务
local server = WebApp.Create();
local server_https = WebApp.Create();

-- 全部Handlers
WebApp.AddHandler("GET", "/hello", function(req, res)
    res:Write("Hello World!");
end);

-- 设置www服务监听端口，默认是绑定0.0.0.0或者IPv6的::
-- 默认不开启IPv6监听，如果需要开启IPv6监听，需要在Listen方法中传入参数IPv6:true
-- 只有server中才会有
server:Get("/hello", function(req, res)
    res:Write("Hello World!");
end);
server:Post("/status", function(req, res)
    res:Write("Hello World!");
end);
server:Listen(8080, function(err) 
    print("HTTP Server is running on port 8080");
end);

server_https:Get("/hello", function(req, res)
    res:Write("Hello World!");
end);
server_https:Post("/status", function(req, res)
    res:Write("Hello World!");
end);
server_https:All("/ping", function(req, res)
    res:Write("Hello World!");
end);
server_https:SetCertFiles("certs/www.crt", "certs/www.key");
server_https:Listen({ Port = 8443, IPv6 = true }, function(err) 
    print("HTTPS Server is running on port 8443");
end);

-- 启动www服务
WebApp.Run({server, server_https});

-- 关闭www服务 回收资源
print("WEB Application Release");
server:Close();
server_https:Close();