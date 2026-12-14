# 裸域 + www 同时使用

很多人希望 `https://ab.com` 和 `https://www.ab.com` 都能访问，并统一跳到一个主域名。
证书和跳转是两件事：**证书负责两个域名都能完成 TLS 握手，跳转由 Web 服务器配置。**

## 1. 签发：把两个域名都加进去

签发证书时，在「域名」里填：

```text
ab.com
www.ab.com
```

或一行：

```text
ab.com, www.ab.com
```

- 第一个域名是 **主域名**（证书 CN、默认部署主机名、IIS FriendlyName）
- 想以 `www.ab.com` 为主站，就把 `www.ab.com` 写在第一个
- 详情页确认 **SAN 域名** 同时包含两个
- 自动续期会沿用这两个域名，不需要重新配置

### 通配符不覆盖裸域

- `*.ab.com` 覆盖 `www.ab.com`，但**不覆盖** `ab.com`
- 所以要么 `ab.com + www.ab.com`，要么 `ab.com + *.ab.com`
- 只签 `ab.com` 不会自动带 `www`

> Argus 签发弹窗提供「为主域名同时包含 www / 裸域」勾选项：输入 `ab.com` 后勾选，
> 会自动在提交时加入 `www.ab.com`（反之亦然；通配符不会自动补全）。
>
> 也可以到 [域名台账](/manual/domains) 勾选「主域名（canonical）」：之后签发/续期
> 该域名会**自动带出** www / 裸域，无需每次在签发弹窗勾选。

## 2. 验证方式

| 方式 | 要求 |
|---|---|
| **DNS-01**（推荐） | 两条 TXT：`_acme-challenge.ab.com`、`_acme-challenge.www.ab.com`；绑定 DNS 账户时自动添加 |
| **HTTP-01** | 两个域名都必须解析到 Argus 所在服务器，且 80 端口可达 |

如果 `www.ab.com` 是 CNAME 到 CDN 或其他机器，HTTP-01 会失败，请用 DNS-01。

## 3. 绑定与跳转

### Nginx（一跳到位）

```nginx
# 80：所有变体直接跳 canonical
server {
    listen 80;
    server_name ab.com www.ab.com;
    return 301 https://www.ab.com$request_uri;
}

# 443 裸域 → canonical
server {
    listen 443 ssl;
    server_name ab.com;
    ssl_certificate     /etc/nginx/certs/ab.com/fullchain.pem;
    ssl_certificate_key /etc/nginx/certs/ab.com/privkey.pem;
    return 301 https://www.ab.com$request_uri;
}

# 443 主站
server {
    listen 443 ssl;
    server_name www.ab.com;
    ssl_certificate     /etc/nginx/certs/ab.com/fullchain.pem;
    ssl_certificate_key /etc/nginx/certs/ab.com/privkey.pem;
    # ...
}
```

### Apache

```apache
<VirtualHost *:80>
    ServerName ab.com
    ServerAlias www.ab.com
    Redirect permanent / https://www.ab.com/
</VirtualHost>

# 裸域 → www
<VirtualHost *:443>
    ServerName ab.com
    SSLEngine on
    SSLCertificateFile    /path/fullchain.pem
    SSLCertificateKeyFile /path/privkey.key
    Redirect permanent / https://www.ab.com/
</VirtualHost>

# 主站
<VirtualHost *:443>
    ServerName www.ab.com
    SSLEngine on
    SSLCertificateFile    /path/fullchain.pem
    SSLCertificateKeyFile /path/privkey.key
    DocumentRoot /var/www/ab.com
</VirtualHost>
```

### IIS

「主机名（SNI）」支持多个值（逗号分隔），部署时会为同一站点创建多个绑定：

```text
ab.com, www.ab.com
```

也可以部署后手动补绑定：

```powershell
Import-Module WebAdministration
$site  = "YourSite"
$thumb = (Get-ChildItem Cert:\LocalMachine\My |
  Where-Object { $_.Subject -like "*ab.com*" } |
  Sort-Object NotAfter -Descending | Select-Object -First 1).Thumbprint

New-WebBinding -Name $site -Protocol https -Port 443 -HostHeader "ab.com" -SslFlags 1
(Get-WebBinding -Name $site -Protocol https -Port 443 -HostHeader "ab.com").AddSslCertificate($thumb, "My")
```

跳转放在站点根目录 `web.config`（需 URL Rewrite）：

```xml
<configuration>
  <system.webServer>
    <rewrite>
      <rules>
        <!-- http→https，且裸域→www，一次跳转到位 -->
        <rule name="Canonical HTTPS www" stopProcessing="true">
          <match url="(.*)" />
          <conditions logicalGrouping="MatchAny">
            <add input="{HTTPS}" pattern="off" ignoreCase="true" />
            <add input="{HTTP_HOST}" pattern="^ab\.com$" />
          </conditions>
          <action type="Redirect" url="https://www.ab.com/{R:1}" redirectType="Permanent" />
        </rule>
      </rules>
    </rewrite>
  </system.webServer>
</configuration>
```

## 4. 验收

**在 Argus 中一键验证**：证书详情页 →「部署记录」卡片右上角 **验证访问**。

从 Argus 服务端依次请求证书里的域名，检查：

- TLS 是否可信（链完整、未过期）
- 证书是否匹配域名
- `ab.com` 等别名是否 301 到 canonical（`https://www.ab.com`）
- 最终地址与 HTTP 状态

> 内网域名 / 防火墙限制时，Argus 服务端可能探测失败；这属于网络可达性问题，不代表证书错误。

命令行验收：

```bash
# 应看到 301 到 canonical
curl -I http://ab.com
curl -I https://ab.com

# 应看到 2 张及以上证书（叶子 + 中间）
openssl s_client -connect www.ab.com:443 -servername www.ab.com </dev/null 2>/dev/null \
  | openssl crl2pkcs7 -nocrl -certfile /dev/stdin | openssl pkcs7 -print_certs -noout
```

| 现象 | 原因 |
|---|---|
| `www` 证书错误 | SAN 中没有 `www.ab.com` |
| 裸域证书错误 | 只签了 `*.ab.com` |
| 重定向循环 | 两个 vhost 互相 301，只保留一个方向 |
| 两跳重定向 | 先跳 https 再跳 www；在 80 端口直接跳到 canonical |
| IIS 只有一个域名可用 | 主机名只填了一个，补第二个或用逗号分隔 |
