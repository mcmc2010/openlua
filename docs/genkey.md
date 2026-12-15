
```shell

openssl genrsa -out ca.key 4096
openssl req -x509 -new -nodes -key ca.key -sha256 -days 3650 -subj "/C=CN/ST=Guangdong/L=Shenzhen/O=Example Org/CN=Example Root CA" -out ca.crt
```

```shell
openssl genrsa -out www.key 2048
openssl req -new -key www.key -subj "/C=CN/ST=Guangdong/L=Shenzhen/O=Example Org/CN=www.mcmcx.com" -out www.csr

#
openssl x509 -req -in www.csr -CA ca.crt -CAkey ca.key -CAcreateserial -days 397 -sha256 -extfile openssl-www.cnf -extensions v3_server -out www.crt
```

```shell
# 中间链（中间CA + 根CA），部分场景用
# cat intermediate_ca.crt ca.crt > chain.crt
cat ca.crt > chain.crt
# 
# openssl verify -CAfile ca.crt -untrusted intermediate_ca.crt www.crt
openssl verify -CAfile ca.crt  www.crt
openssl x509 -in www.crt -noout -subject -issuer -dates
```