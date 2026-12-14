# 14 交接文档（Handover）

> 最后更新：2026-12-14（v1.11.0 发布后）
> 适用范围：Argus 单仓库全栈（Go 后端 + React 前端 + 文档站 + CI/CD）

## 1. 当前状态

| 项 | 状态 |
|---|---|
| 当前版本 | **v1.11.0**（已发布，2026-12-14） |
| 最近发布内容 | **v1.11.0**：IIS/Tomcat 下载包附加 `import.ps1`（PFX + 中间证书 + FriendlyName，T14 低风险方案）。v1.10.0：域名台账 canonical 自动别名。v1.9.0：跳转配置 + 访问验证。v1.8.0：裸域 + www 一体化。v1.7.3：详情页横向溢出。v1.7.2：IIS 中间证书 + AIA 补链。v1.7.1：Apache 链修复 + `chain_count`。v1.7.0：自动续期开关 + resources/prompts |
| 最近版本线 | v1.4.0（MCP stdio）→ v1.5.0（MCP HTTP + 审计归属）→ v1.5.1（PFX legacy）→ v1.6.0（DNS 提供商 + IIS 名称列）→ v1.7.0（自动续期开关 + resources/prompts）→ v1.7.1（Apache 链修复）→ v1.7.2（IIS 中间证书存储 + 自动补链）→ v1.7.3（详情页横向溢出）→ v1.8.0（裸域 + www 一体化）→ v1.9.0（跳转配置 + 访问验证）→ v1.10.0（台账 canonical 自动别名）→ **v1.11.0**（IIS 导入脚本） |
| 仓库同步 | GitHub `iamartinlong/Argus`（主）+ 内网 gitea（`origin`，main + tag 同步；当前 `main`/`origin/main` 均为 `3e37b30`，v1.11.0 已双端发布） |
| CI | 4 job（Go vet+test / Web typecheck+build / Cross-build / Docs Pages）+ Release（tag 触发，6 平台 zip + SHA256SUMS） |
| 未发布改动 | 无（CHANGELOG 无 `[未发布]` 段） |
| 测试 | **Go 428 个用例 + 前端 126 个全绿**；Go 函数级覆盖率 48.9%（2026-12-14 统计） |
| MCP 能力 | stdio 本地+远程（v1.4.0）+ HTTP 传输 `/mcp`（v1.5.0）+ **resources/prompts（v1.7.0）**；OAuth 未做（API Token 已够用） |
| 本地开发实例 | **已关闭**（2026-11-03）：8443 服务已停、端口释放、浏览器标签页已关；临时配置 `%TEMP%\opencode\argus-web\` 保留备用。数据 `data/argus.db` 原样保留（含 `admin` 账号） |

## 2. 本次工作日志

### 2.1 MCP M1 三批（`74e28a3` → `576f8b5` → `635d6d0`）

| 批次 | 内容 | 关键决策 |
|---|---|---|
| M1a 骨架 | 引入官方 SDK `modelcontextprotocol/go-sdk v1.8.0`；`internal/mcp/server.go`（SDK 装配 + `CertOps` 接口 + stderr 日志）；`argus mcp` 子命令 | stdout 是协议通道，日志一律走 stderr；零工具阶段先验证握手 |
| M1b 工具 | 13 工具 + 本地/远程双 ops + scope 过滤 + 错误映射；`internal/infrastructure/certbundle` 从 httpapi 抽出（下载共用）；`MCPConfig` 配置段 | 用 SDK 泛型 `AddTool` + struct tag 自动推断 schema（自动 `additionalProperties:false`，NFR-7 零成本）；T13 只返回文件名与大小，**私钥文本不进对话通道**；远程模式不注册 T13（无法确认服务端开关，最小暴露） |
| M1c 测试文档 | stdio e2e（spawn 真实二进制）；文档站 `guide/mcp.md`；Web「系统 → MCP」静态指南页；README/CHANGELOG | 文档站为唯一事实源，Web 页只做摘要 + 一键复制 |

### 2.2 AC4 远程联调与两个真 bug（`3d510b5`）

自建联调环境（临时服务端 127.0.0.1:18600 + 只读/全权双 API Token + 自签证书），实测发现：

1. **`mcp.go` 漏接远程分支**：传 `--server` 仍走本地 bootstrap（要求本地 config 与库），连接直接 EOF。→ 按 `remoteEnabled()` 分流
2. **远程 ops 直 unmarshal domain 实体丢字段**：domain 实体无 json tag，REST 的 `not_after`/`primary_domain` 等下划线字段匹配不上，导入证书显示零值有效期。→ 引入 DTO 层（`certDTO`/`targetDTO`/`agentDTO`/`taskLogDTO`/`accountDTO` + `toDomain()`）

实测结论：只读 token 写操作被服务端 403 拒绝且无副作用；全权 token 导入/按域名查询/列表正常。新增 `ops_remote_test.go` 锁定 DTO 转换与错误映射。

### 2.3 `--scopes` flag 缺失（`fddbbce`）

本地验证时发现：文档与 CHANGELOG 承诺 `argus mcp --scopes certificates:read`，但 CLI **从未定义该 flag**（cobra 直接 unknown flag 退出，表现为 MCP 进程秒退、initialize 超时）。`Config.Scopes` 与过滤逻辑早有且有单测，只差接线。已补。

### 2.4 Web 指南页增强（`7e3de63`）

按用户要求：新增「客户端配置模板（JSON，一键复制）」（本地/远程两个 `mcpServers` 模板，token 用 `st_xxxxxxxx` 占位符）；去掉跳外部文档站的按钮（页面自此自包含）。

### 2.5 文档站发版前审计（`29d52a2`）

审计方法：**Web 侧边栏实际功能 × CHANGELOG 关键词 × 真实 CLI/API 路由**三方交叉。发现 7 处遗漏并全部补齐：

| # | 遗漏 | 处理 |
|---|---|---|
| 1 | 域名管理（域名台账）整页缺失（v1.3.0 主打功能） | 新增 `manual/domains.md` + 侧边栏 + API 表 + 交叉链接 + 首页 |
| 2 | `argus cert` / `argus account` 命令组零文档 | 新增 `manual/cli.md`（CLI 速查） |
| 3 | `ops/backup.md` 教 sqlite3/停机复制，未提内置命令 | 改以 `argus backup`/`restore` 为主 |
| 4 | IIS 的 SNI 主机名未文档化 | 补配置项与多站点同端口必填说明 |
| 5 | 升级指南停在 1.0→1.1 | 加「1.3.x→1.4」与「跳过版本直升 1.4」两张表 |
| 6 | 首页特性表未提域名台账/MCP | 补两项 |
| 7 | milestones 只到 v1.1.0；quickstart 缺 `mcp` 段 | 补齐 |

### 2.6 发版 v1.4.0（`10dcfc8` + tag `v1.4.0`）

CHANGELOG `[未发布]` 转正 → `root.go` version 1.3.0→1.4.0 → commit → tag → 双端推送 → CI 自动发布（6 平台 + SHA256SUMS）。CI 全绿，GitHub Release 已建，文档站 Pages 新页面全部 200。

### 2.7 覆盖率审计与测试补充（`d9db94b` / `5c81282` / `0ebfbc6`）

函数级覆盖率审计（44.8% 起）→ 补充 47 个用例（总 337 PASS）→ 47.5%：

| 包 | 前 | 后 | 内容 |
|---|---|---|---|
| `internal/domain` | 27.8% | **100%** | 9 个枚举 `Valid()`、**API Token scope 矩阵**（all/read/精确/多 scope/空/nil——安全关键，此前 0%）、证书状态机 `UpdateStatus`（终态保护、无有效期归 pending、30 天窗口边界） |
| `certbundle` | **0%** | **86.6%** | zip/空包、随机密码（长度+字符集+唯一性）、5 种服务器格式；iis/tomcat 用 go-pkcs12 **真解析 PFX** 校验密码/证书 CN/私钥一致 |
| `internal/mcp` | 27.8% | **60.7%** | httptest 覆盖 `do()`（信封解包、`X-API-Token`、HTTP→domain 错误映射、5xx 不透细节）、8 个远程 ops 的 method+path 映射表、`certBrief` 不泄露 PEM/私钥 |

顺带修掉两个问题：

1. **`deploy.SplitChain` 文档与实现不符**（真缺陷）：注释称"无法解析为任何证书时返回错误"，实现却静默返回空串——会导致 apache 格式下载把**空证书文件**递给用户。改为非空但解析失败才报错（空/空白输入行为不变）+ 4 个边界用例。
2. **`mcp.certBrief` 不可测**：内部读系统时钟。改为显式传 `now`（与 `domain.ComputeCoverage` 同风格），5 个调用点传 `time.Now().UTC()`。

**收敛重复实现**：`ops_local.go` 与 `ops_remote.go` 各写了一遍同样的过滤规则（刷新过渡态 + 状态/临期天数/关键字）——正是远程联调出 bug 的同类风险，且远程那份有测试、本地那份没有。抽出 `internal/mcp/filter.go` 的 `filterCertificates(certs, f, now)` 共用，两侧各减 17 行，配 26 例表驱动测试。

剩余 15 个 0% 全为 `ops_local` 薄委托方法 + `server.go Run`：前者需装配 application 服务栈而业务逻辑已在 application 层覆盖，后者由 stdio e2e 覆盖——**结论是不补**。

### 2.8 M2 第一步：HTTP 传输（`f238da3`）

**需求变更**：用户明确「客户机不会安装 argus 二进制，只会通过 MCP 连接服务器」——stdio 模式（客户端拉起本地子进程）在此场景下不可用，HTTP 传输从可选变为刚需。

| 决策 | 落地 |
|---|---|
| 挂载路径 `/mcp` | 与 Web/REST **同端口同 TLS**，不新开端口，反代配置零改动 |
| Stateless | 每 POST 自包含、无会话亲和性，反代后可水平扩容 |
| T13 | HTTP 模式下 MCP Server 即 Argus 本体，能读到服务端开关 → 改为「`allow_key_download: true` 才注册」，与 REST 下载接口暴露条件一致（补了 M1 的 T5 缺口） |
| scope 强制 | SDK 的 `getServer(req)` 钩子按请求构造 Server，用请求凭证的 scopes 过滤工具集；JWT 按角色映射（admin 全量 / operator 证书与部署读写 / readonly 只读，与 REST `requireRole` 一致） |

关键实现文件：`internal/mcp/http.go`（`NewHTTPHandler`）、`httpapi/handler.go`（挂载 + 审计钩子）、`httpapi/middleware.go`（`principal.TokenScopes` + `scopesForPrincipal`）。

**踩到并修掉的坑**：`webassets.Handler` 的 SPA 回退把 `/mcp` 当前端路由，直接返回 index.html——挂载根本不执行（不实测发现不了）。

### 2.9 本地实测（官方 SDK 客户端）

起本地服务端（`mcp.enabled: true` + 只读/全权双 token），用 **SDK 的 Streamable HTTP 客户端**连接：

| 场景 | 结果 |
|---|---|
| 只读 token | `tools/list` 6 个（写工具不出现）；`list_certificates`/`list_deploy_targets` 正常 |
| 全权 token | 12 个（5 个写工具在列）；`list_accounts`/`get_task_logs` 正常；缺参返回工具级错误 |
| 无效 token | 连接被拒（Unauthorized） |

### 2.10 审计 M2 并修复（`caff1f6`）

安全与质量审计发现 4 项，修复 2 项：

1. **【中】T13 私钥下载在 MCP 下零审计**——REST 有 `authorizeKeyAccess`（含用户/IP/UA），MCP 一个记录都不写。已加 `AuditKeyDownload` 钩子，**仅成功路径触发**（失败尝试不写，避免记成"已下载"）。**关键前提**：先查 SDK 源码确认 `connectStreamable(req.Context(), ...)` 用请求上下文建会话，principal 能穿透到工具 handler——否则审计会静默退化成 `system`。
2. **【中】每请求重建 Server：1.68ms + 764KB 分配 + 7879 allocs**。已按「scope 集合 + 开关」缓存（稳定键、条目上限 64、mutex 并发保护）。
3. **【低-中】fail-open 隐患**：principal 缺失时 `hasScope(nil)` 返回 true → 放行全部工具。当前不可达（`authenticate` 必经），但已改为 fail-closed（哨兵 `scopeDenyAll`）。
4. **【低】MCP 发起的证书操作审计记 `system`**（丢失用户归属）。REST 同样如此，属既有设计；修复需把 actor 穿透整个 service 层，影响面超出发版范围 → **记为已知缺口**。

核查确认无害：`MaxRequestBodyBytes` SDK 默认 4 MiB；stateless 无会话 ID，无 SDK 所述的会话劫持面。

新增 16 个单测 + 1 个 e2e（`TestMCPHTTPKeyDownloadAudit`：开关开→T13 注册、只读 token 看不到 T13、失败调用不产审计）；mcp 覆盖率 60.7% → **65.1%**，总用例 **353 PASS**。

### 2.11 旧版 Windows 兼容性两连修（`8654727` / 发布 v1.5.1）

**问题 A：IIS 导入 PFX 报「指定的网络密码不正确」（Server 2008 R2 / 2016 等）**

真因不是密码，而是 PFX 加密算法：合成用 `pkcs12.Modern`（PBES2 +
PBKDF2-HMAC-SHA256 + AES-256-CBC），go-pkcs12 官方注释明确该格式
**仅 Windows Server 2019+ 可读**；旧版 CryptoAPI 解密失败却误报密码错误。

- 新增 `deploy.pfx_profile`：`legacy`（默认，3DES+SHA1，全 Windows 可读）/
  `modern`（仅 2019+）
- 覆盖全部 PFX 生成路径（IIS/SSH/本机部署、Agent 合成、下载中心）
- **已由用户在 2008 R2 SP1 实测确认修复**

**问题 B：IIS「服务器证书」列表的「名称」列为空**

该列读证书的 **FriendlyName**，而 `Import-PfxCertificate` 不会设置它。
已在 SSH/本机与 Agent 两套 IIS 脚本中，导入后追加：

```powershell
$friendlyName = '<primary domain>'
if ($friendlyName) {
    try { (Get-Item "Cert:\LocalMachine\My\$thumb").FriendlyName = $friendlyName }
    catch { Write-Warning "设置证书友好名称失败（不影响部署）: $_" }
}
```

- 取值为证书主域名；空值不设置（不覆盖既有名称）；单引号已转义
- 失败仅告警不中断部署（名称是展示属性，不影响导入与绑定）
- 下载的 PFX 无法内嵌名称（go-pkcs12 不暴露 friendlyName），手工导入时
  可在 IIS 导入向导里填写
### 2.12 证书明细显示 DNS 提供商 + v1.6.0（`7459f04` / `66e084b`）



用户反馈：DNS-01 签发的证书在明细里看不到用的哪个 DNS 账户/服务商。



排查发现**三层全缺**：详情页只展示 SAN/渠道/CA/验证方式/部署目标/有效期/通知事件；

`certResponse`（`certificate_handler.go:18-36`）与前端的 `Certificate` 类型都没有

任何 DNS 字段——但数据层其实有 `Certificate.DNSProviderAccountID` 与历史

`DNSConfigEnc`。根因不只是漏映射：即便只返回 ID，前端也只能显示 UUID，必须由

后端解析 `DnsProviderAccount{Name,Provider}`，而 handler 当时没有 DNS 账户服务依赖。



实现：

- `certResponse` 增 4 字段：`dns_provider_account_id` / `dns_provider_account_name` /

  `dns_provider` / `dns_manual_config`（无账户但有历史 `DNSConfigEnc`）

- `toCertResponse` 填零查询字段（ID + 手动标记）；`enrichDNS` /

  `toCertResponseWithDNS` 用 id→账户 映射补名称与 provider

- `CertificateHandler` 加 `dnsAccounts` 依赖与 `dnsAccountsMap`（每请求一次 `List`，

  **避免逐证书 N+1**；查询失败返回 nil → 降级只显示 ID）

- 前端在「验证方式」后加一行，仅 `dns01` 显示：有账户 `账户名（provider）`、

  仅手动凭据「手动填写凭据」、账户已删显示截断 ID、都没有显示 `-`

- **隐私**：只暴露名称与 provider，`CredentialsEnc` / `DNSConfigEnc` 永不返回



验证：后端 6 例（含账户已删/映射为 nil 降级/凭据不外泄）、前端 3 例；

Go 381 + 前端 90 全绿；CI 全绿；v1.6.0 已发布（6 平台 zip + SHA256SUMS）。



> 发版时 GitHub 网络抖动两次（Connection reset / 连接超时），重试后成功。

### 2.13 单证书自动续期 + MCP resources/prompts → v1.7.0（`512f04d` / `f54771a` / `eddc287` + tag）

**T16 单证书关闭自动续期**（`512f04d`）：

- `domain.Certificate.AutoRenew`（默认 true）、迁移 id=20（sqlite `INTEGER DEFAULT 1` / pg `BOOLEAN DEFAULT TRUE`）、store 读写同步
- `CertificateService.SetAutoRenew`（拒绝导入证书，审计 `certificate.auto_renew`）；`PUT /certificates/{id}/auto-renew`
- 调度器：`!AutoRenew` 时跳过续期，但**仍发到期提醒**，summary 记 `auto_renew_off`
- API `certResponse.auto_renew`、MCP `certBrief` 字段、详情页开关（导入证书置灰）
- 测试：后端 4 例、前端 3 例

**T12 MCP resources / prompts**（`f54771a`）：

- 资源 3 个 + 模板 1 个：`argus://certificates`（按剩余天数升序）、`argus://certificates/expiring`（30 天内）、`argus://domains`（覆盖状态排序）、`argus://certificates/{id}`
- 提示 2 个：`cert_health_check`（按「已过期 / 7 天内 / 8–N 天 / 缺少证书」分组）、`plan_renewal`（标注 `auto_renew=false` 需人工、导入证书只能重签）
- 均需 `certificates:read`，scope 不足不注册；内容为 Markdown，不含 PEM/私钥；提示明确「只输出结论与建议，不执行写操作」
- `CertOps` 增 `ListDomains`（本地 `DomainService.Ledger(30)` / 远程 `GET /api/v1/domains`）
- 测试：渲染 6 + 协议 7 + HTTP e2e 断言

**发版**：CHANGELOG `[未发布]` 转 1.7.0 → `root.go` 1.6.0→1.7.0（`eddc287`）→ tag `v1.7.0` → CI 6 平台发布成功。

### 2.14 移动端证书链修复（v1.7.1，`557b603` / `7fb812d` + tag）

**用户反馈**：部分手机访问部署后的站点报 `NET::ERR_CERT_AUTHORITY_INVALID`。

**定位**：`certbundle` 的 Apache 格式只写了叶子证书（`SplitChain` 的 chain 被 `_` 丢弃）。桌面浏览器可通过 AIA 自动补中间证书，移动端不会。修复：

- Apache 包同时提供 `cert.crt`（叶子）、`chain.crt`（中间，`SSLCertificateChainFile`）、`fullchain.pem`（叶子+中间，Apache 2.4.8+ 可直接作 `SSLCertificateFile`）、`privkey.key`
- `certResponse` 增 `chain_count`（PEM 中 CERTIFICATE 块数）；详情页 `chain_count=1` 时提示「证书链仅含 1 张证书」
- 文档 `ops/troubleshooting.md` 新增「手机提示证书颁发机构无效」章节（含 openssl 验证命令）
- 测试：certbundle 2 例、httpapi 计数 1 例、前端 2 例

> 该修复只覆盖 Apache 下载包；用户的 IIS 场景是独立问题，见 §2.15。

### 2.15 IIS 中间证书存储修复 + AIA 自动补链（v1.7.2，`c0fb766` / `0fd2ce9` + tag）

**用户补充**：出问题的证书是 **ACME Let's Encrypt，部署在 IIS**。

**根因**：

- ACME 证书链本身完整（lego `Bundle=true`，PFX 内确有中间证书）
- 但部分 Windows Server 的 `Import-PfxCertificate` 只把中间证书放进「个人」存储（`LocalMachine\My`）；HTTP.sys 构建链只查 `LocalMachine\CA`，于是 IIS 只下发叶子证书
- 桌面浏览器靠 AIA 补链；移动端不追 AIA → `CERT_AUTHORITY_INVALID`
- 本机用真实三层链（根→中间→叶子）验证：PFX 含链、`Get-PfxData.OtherCertificates=1`；Win11 会放 `CA`，但不能依赖旧版 Server 的行为

**修复**：

1. IIS 脚本（SSH/本机/Agent 共用）导入 PFX 后用 `Get-PfxData` 读取 `OtherCertificates`，把非根中间证书写入 `LocalMachine\CA`；再用 `X509Chain.Build` 自检，缺根证书时在部署记录告警
2. 新增 `internal/infrastructure/certchain`：签发/续期（`applyIssued`）与 PEM 导入时通过证书 AIA 补全中间证书
   - 已有完整链/自签/无 AIA → 零网络请求
   - SSRF 防护：仅 http(s)、拒绝私网/环回/CGNAT/保留段、10s 超时、1MiB 上限
3. 文档与 CHANGELOG 更新

**测试**：certchain 9 例（已有链/自签/单层/多层不下发根/错误签发者/私网拦截/PEM 响应/404/非法 PEM）；IIS 脚本 2 例（CA 写入 + 链自检）；全量 Go 421 + 前端 95 全绿；CI 全绿；v1.7.2 已发布。

**用户侧待验证**：升级服务器 → **重新执行一次 IIS 部署** → 手机访问；部署记录若出现「本机证书链构建失败（可能缺少根证书）」，需更新服务器根证书（如 ISRG Root X1）。

### 2.16 证书详情页横向溢出修复（v1.7.3，`f3d388c` / `c0a20cd` + tag）

**反馈**：证书明细页内容溢出，出现左右滚动条。

**定位**（代码层）：

- 页头 `CardHeader` 被强制单行 `flex-row justify-between`，主域名无换行、5 个操作按钮 `flex gap-2` 不换行
- 详情网格 `md:grid-cols-2` 的子项默认 `min-width:auto`，长 DNS 账户名 / 部署目标名会把列撑宽
- 部署记录 / 任务记录是单行 `flex`，目标名 / 日期 / 校验和与长消息叠加后超宽
- `SidebarInset` 与内容容器缺 `min-w-0`，上述 min-content 会继续撑宽整页

**修复**：

- 页头移动端纵向 / 桌面横向；主域名 `break-all` + title；按钮 `flex-wrap`
- 详情网格子项 `[&>div]:min-w-0`；DNS 账户名 `break-words`；部署目标 Badge `max-w-full truncate` + title
- 部署记录 / 任务记录 `flex-wrap`；长消息 `truncate` + title；校验和 / 类型 `shrink-0`
- `SidebarInset` 与内容容器补 `min-w-0`
- 回归测试：超长主域名使用 `break-all`（前端 96 全绿）；`tsc` / build / CI 全绿

**发版**：v1.7.3（2026-12-14）。

### 2.17 裸域 + www 一体化（v1.8.0，`196ae5c` / `abbeb22` + tag）

**需求**：签发的证书同时包含裸域 + www，访问两者都能使用同一张证书，并统一跳到一个 canonical 域名。

**P0 已落地**：

1. **签发弹窗**新增「为主域名同时包含 www / 裸域」勾选项（`issue-dialog.tsx`）：
   - 输入 `ab.com` 提交时自动补 `www.ab.com`，反之亦然；主域名保持第一位
   - 通配符（`*.ab.com`）不自动补全（避免非法域名）
   - 勾选后实时预览将签发的域名
2. **详情页**（`certificate-detail-page.tsx`）：
   - 主域名缺少 www/裸域时显示提示
   - 提供「重新签发（含 xxx）」按钮，跳转 `/certificates?issue=1&domains=...`，
     签发弹窗自动预填两个域名
3. **IIS 多主机名**（`internal/infrastructure/deploy/iis.go`）：
   - 「主机名（SNI）」支持逗号/换行/空白分隔多个值（如 `ab.com, www.ab.com`）
   - 部署脚本循环创建全部 `netsh`（HTTP.sys）与 IIS 站点绑定
   - 单值配置行为不变；空值仍走通配绑定
   - 前端 `DomainInput` 去掉 `single`，部署目标页面支持多个主机名
4. **文档**：
   - 新增 `site-docs/docs/guide/domain-www.md`（签发、DNS/HTTP 验证、
     Nginx/Apache/IIS 一跳 301、验收、常见坑）
   - `deploy-targets/iis.md` 补充多主机名与裸域 + www 说明
   - 侧边栏「快速开始」加入该指南

**测试**：前端 113（新增域名工具 17 例、签发弹窗勾选/预填 3 例、详情提示 1 例）；
Go 422（新增 IIS 多主机名脚本用例）；`tsc` / vitest / go test / e2e / docs build / CI 全绿。

**发版**：v1.8.0（2026-12-14）。

**P1 待继续**（按原顺序）：

- 下载中心生成「服务器配置片段」（Nginx/Apache/IIS web.config，按 canonical 生成 301）
- 部署后自动探测两个域名（TLS + 301），结果写入部署记录
- 域名台账 canonical 标记 / 自动带出别名

### 2.18 跳转配置生成 + 访问验证（v1.9.0，`d1539fb` / `48e9fd0` + tag）

**P1-1 下载中心生成跳转配置**：

- 新增 `web/src/lib/server-config.ts`：按证书域名 + canonical 生成
  Nginx / Apache / IIS（web.config）的 301 片段
- 下载弹窗新增「跳转配置（301）」区域：切换服务器类型、切换 canonical、
  一键复制；证书路径按 `/etc/nginx/certs/<canonical>/...` 占位
- 片段均为「一跳」：80 直接跳 `https://canonical`，443 别名跳 canonical；
  只有一个域名时不生成别名跳转块

**P1-2 访问验证（手动触发）**：

- 新增 `internal/infrastructure/domaincheck`：
  - 逐个域名请求 HTTPS，检查 TLS、证书 `VerifyHostname`、canonical 跳转、最终 URL
  - 仅 HTTPS、8 秒/域名、最多 10 个域名；返回结构化结果
- 新增 `POST /api/v1/certificates/{id}/verify-domains`（admin/operator）
- 详情页「部署记录」卡片右上角新增「验证访问」，结果弹窗展示
  通过/失败、TLS/证书/跳转勾选、最终地址与错误原因
- **为什么手动触发**：Argus 服务端到目标域名可能受内网/防火墙/CDN 限制；
  自动探测容易把网络不可达误报成证书问题，因此先提供显式按钮

**P1-3 未做（下一项）**：

- 域名台账 canonical 标记；签发/续期时自动带出 www/裸域别名
- 如需要，可把验证结果自动追加到部署记录（需先解决内网误报与 SSRF 策略）

**测试**：前端 125（server-config 11、详情验证/下载配置 4）；Go 422
（domaincheck 3、路由 1）；tsc / vitest / go test / e2e / docs build / CI 全绿。

**发版**：v1.9.0（2026-12-14）。

### 2.19 域名台账 canonical 标记 + 自动带出别名（v1.10.0，`01b4873` / `ccecfc3` + tag）

**P1-3 落地**：

- `domain.Domain.Canonical`；迁移 id=21（sqlite `INTEGER DEFAULT 0` /
  pg `BOOLEAN DEFAULT FALSE`）；sqlite store 的 columns/scan/Create/Update 同步
- 台账 API 请求/响应、富化行、前端表单/列表增加「主域名（canonical）」；
  列表中显示「主域名」Badge
- 新增 `domain.CanonicalCounterpart`（服务端）与前端 `wwwCounterpart` 规则一致：
  - `ab.com` ↔ `www.ab.com`
  - 支持 `ab.com.cn` 这类国别后缀裸域
  - `api.ab.com` / `shop.ab.com` 等子域、通配符不处理
- `CertificateService.expandCanonicalAliases`：
  - 仅看主域名（第一个）；主域名或对应域名在台账标记 canonical 时补别名
  - 已存在、或被 `*.ab.com` 精确覆盖时跳过
  - **签发与续期共用**；续期先改内存，成功由 `applyIssued` 落库，失败不污染原证书
- 文档：`manual/domains.md` 增加 canonical 章节；`guide/domain-www.md` 增加
  「台账自动带出」入口
- 测试：domain 1、application 5（签发 3 / 续期 1 / 服务 1）、store CRUD 断言、
  前端台账 2；全量 Go 428 / 前端 126 / e2e / docs build / CI 全绿

**发版**：v1.10.0（2026-12-14）。

**注意**：canonical 标记只影响 Argus 发起的签发/续期 SAN；证书只保证 TLS，
www/裸域的 301 跳转仍需按 v1.9.0 的下载中心片段配置服务器。

### 2.20 IIS/Tomcat 下载包 import.ps1（v1.11.0，`9df8c07` / `3e37b30` + tag）

**T14 低风险方案**：不改 PFX DER 注入 friendlyName（风险中高），改为在
IIS/Tomcat 下载 zip 中附带 `import.ps1`。

脚本行为（管理员 PowerShell）：

1. 读取同目录 `password.txt`，`Import-PfxCertificate` 导入 `cert.pfx` 到 `LocalMachine\My`
2. `Get-PfxData` 读取 `OtherCertificates`，非根中间证书写入 `LocalMachine\CA`
   （兼容旧版 Windows 只放「个人」存储的行为）
3. 从 Subject 提取 CN 写为 `FriendlyName`（IIS「服务器证书」名称列）
4. 输出 thumbprint / FriendlyName / 下一步绑定提示

交付：

- `certbundle` 的 iis/tomcat 包新增 `import.ps1`（已转 CRLF，PowerShell 直接运行）
- 文档：IIS 部署目标「名称列」章节、证书下载说明
- 测试：PFX 格式断言脚本存在且含关键语句；HTTP 下载断言 3 个文件；
  本机 PowerShell Parser 校验 0 语法错误；全量 Go / e2e / docs build / CI 全绿

**发版**：v1.11.0（2026-12-14）。

## 3. 待办（TODO）

### P1 — 近期

| # | 事项 | 说明 | 负责方 |
|---|---|---|---|
| T1 | **生产环境升级 v1.11.0 并启用 MCP HTTP** | 两步：①升级二进制（先 `argus backup`）；②`config.yaml` 加 `mcp.enabled: true` 并重启。v1.11.0 已包含 `/mcp`、resources/prompts、自动续期开关、PFX legacy、Apache/IIS 证书链修复、详情页溢出修复、裸域 + www 一体化、跳转配置与访问验证、台账 canonical 自动别名、IIS 导入脚本 | 用户侧操作 |
| T2 | **M2 收尾** | HTTP 传输（`f238da3` + `caff1f6`）与 **resources/prompts（v1.7.0，T12）** 均已完成并实测。剩余仅 **OAuth 评估**（多用户各自登录授权，替代共享 token；当前 API Token 已够用，建议不做）。DNS rebinding 已由 SDK 默认防护 + 标准库跨源防护解决 | 待排期 |
| T3 | ~~清理本地开发实例~~ | **已完成（2026-11-03）**：8443 服务已停、进程无残留、端口已释放、浏览器标签页已关；临时配置 `%TEMP%\opencode\argus-web\` 保留备用（启动脚本见 §5）。数据 `data/argus.db` 原样保留 | ✅ |
| T17 | **验证 IIS 证书链修复（v1.7.2+，当前 v1.7.3）** | 升级服务器 → 重新部署一次 IIS 目标（脚本由服务器下发，Agent 无需升级）→ 手机访问；用 `openssl s_client` 确认下发 ≥2 张证书；若部署记录提示「本机证书链构建失败（可能缺少根证书）」，更新服务器根证书（ISRG Root X1） | 用户侧操作 |
| T19 | **验证详情页溢出修复（v1.7.3+，当前 v1.9.0）** | 升级后打开证书详情页（建议窄窗口 / 手机宽度），确认无左右滚动条；重点看长域名、长 DNS 账户名、长部署目标名、长错误 / 部署消息；若仍有溢出，用 §4.3 的 Console 脚本定位超宽节点并发我 | 用户侧操作 |
| T20 | ~~P1-1 / P1-2：配置片段 + 访问验证~~ | ✅ **已完成（v1.9.0）**：下载弹窗生成 Nginx/Apache/IIS 301 片段；详情页「验证访问」探测 TLS/证书匹配/canonical 跳转；见 §2.18 | ✅ |
| T21 | ~~P1-3：域名台账 canonical 标记~~ | ✅ **已完成（v1.10.0）**：`domains.canonical`（迁移 id=21）+ API/UI；签发/续期自动带出 www/裸域（已有/通配符覆盖跳过）；见 §2.19 | ✅ |
| T22 | 可选：验证结果自动追加部署记录 | 当前「验证访问」为手动触发；自动追加需评估内网误报、部署异步回执与 SSRF 策略 | 待评估 |

### P2 — 可选增强

| # | 事项 | 说明 |
|---|---|---|
| T4 | 文档站同步 JSON 模板 | Web 页已有一键复制 JSON 模板；`guide/mcp.md` 可补同样段落保持两处一致（当前文档站是手写配置示例，内容等价） |
| T5 | ~~MCP 远程模式 T13~~ | **已由 M2 解决**：HTTP 模式下 MCP Server 即 Argus 本体，能直接读到 `mcp.allow_key_download`，改为按开关注册（stdio 的 REST 代理模式仍不注册，因其确实无法确认） |
| T6 | MCP 工具覆盖面扩展 | 当前 12+1 未含：批量续期/部署、通知规则查询、证书导出。按需增量 |
| T7 | Playwright E2E 冒烟 | 路线图 P3，M5 预留 |
| T8 | CLI 子命令补全 | `deploy-target`/`agent`/`notification` 使用频率低，已下调可选 |
| T9 | ~~`internal/testutil` 拆分~~ | ✅ **已完成**：新增 `internal/testcert`（GenTestCert / GenEd25519Key / RandSuffix，只依赖 stdlib + x/crypto/ssh），testutil 只留 live_server/docker；certbundle 测试删除内联证书生成，改用它（此前因 cycle 无法复用）。`40edb77` |
| T10 | ~~仓库级 gofmt 对齐~~ | ✅ **已完成**（`ff1d9be` + `15a93cc`）：mcp 包先行对齐；本次对 `internal/` `cmd/` 下 55 个漂移文件执行 gofmt -w，纯对齐/注释换行 + 少量 EOF 换行补齐（54 files, +205/−192）。`gofmt -l internal cmd` = 0；go vet / test / e2e / 构建全绿 |
| T11 | ~~MCP/REST 的证书操作审计记 `system`~~ | **已完成（`3500d72`，随 v1.5.0 发布）**：改为上下文传递操作者（`domain.WithActor` + `application.resolveActor` + `authenticate` 注入），覆盖证书/账户/联系人/部署四类操作；显式 actor 仍优先，无人格触发源仍记 system；e2e 双通道验证 | ✅ |
| T12 | ~~M2 的 resources / prompts~~ | ✅ **已完成**：3 个资源 + 1 个模板（证书清单/临期/域名台账/单证书详情，Markdown）、2 个提示（cert_health_check / plan_renewal）；均需 certificates:read，scope 不足不注册；CertOps 增 ListDomains。测试：渲染 6 + 协议 7 + HTTP e2e。OAuth 仍未做（API Token 够用）。 |
| T13 | ~~下次发版~~ | ✅ **已完成**：含 IIS 名称列修复与 DNS 提供商显示，因含新增功能按语义化版本发了 **v1.6.0**（`66e084b` + tag） |
| T14 | ~~下载的 PFX 内嵌 friendlyName~~ | ✅ **已完成（v1.11.0，低风险方案）**：IIS/Tomcat 下载包附带 `import.ps1`，以管理员运行即可导入 PFX、补齐中间证书到 `LocalMachine\CA`、把 CN 写为 FriendlyName；未改 PFX DER（规避「密码不正确」风险）。见 §2.20 | ✅ |
| T15 | ~~证书明细缺少「DNS 提供商」显示~~ | ✅ **已完成（`7459f04`，随 v1.6.0 发布，见 §2.12）**。实现要点：certResponse 增 4 字段、每请求一次账户映射（避免 N+1）、查询失败降级、只暴露名称与 provider 不暴露凭据。**原分析**： **现状**：详情页（`certificate-detail-page.tsx:305-369`）只展示 SAN/签发渠道/签发 CA/验证方式/部署目标/有效期/通知事件，没有 DNS 提供商；`certResponse`（`certificate_handler.go:18-36`）与前端的 `Certificate` 类型（`web/src/lib/types.ts`）都**完全没有** DNS 相关字段。**数据层其实有**：`domain.Certificate.DNSProviderAccountID`（新）与 `DNSConfigEnc`（历史手动凭据）。**缺口**：①`toCertResponse` 从未映射这两个字段；②即便映射 ID，前端也只能显示 UUID——要显示「阿里云/Cloudflare」需后端解析 `DnsProviderAccount{Name,Provider}`，而当前 `newCertificateHandler` 只注入了 certs/deploy/cryptor/audit，无 DNS 账户服务；③前端类型与页面均未定义。**建议修复（约 1–2h）**：`certResponse` 增 `dns_provider_account_id` / `dns_provider_account_name` / `dns_provider`（alidns/cloudflare/dnspod/godaddy）/ `dns_manual_config`（bool，无账户但有 `DNSConfigEnc`）；解析走 `CertificateService` 已持有的 `dnsAccounts` 存储（`SetDnsAccounts` 注入）或给 handler 注入 `DnsProviderAccountService`；前端在「验证方式」后加一行，有账户显示 `账户名（provider）`、仅手动凭据显示「手动填写凭据」、非 dns01 不显示。**边界**：导入证书/http01 无 DNS 账户；旧数据只有 `DNSConfigEnc`；账户被删后 ID 存在但查不到（显示 ID 或「已删除」）。**隐私**：只显示名称与 provider，绝不显示凭据。 |
| T16 | ~~缺少「单证书关闭自动续期」入口~~ | ✅ **已完成**：详情页新增「自动续期」开关；关闭后**仍发到期提醒**（关键，避免重蹈导入证书提醒丢失）；导入证书置灰；certificates.auto_renew（迁移 id=20）+ PUT /certificates/{id}/auto-renew + 审计 + MCP certBrief 字段。测试：调度器 2 例、service 2 例、前端 3 例。 |
| T18 | 历史叶子链证书批量补链 | v1.7.2 起新签发/新导入会自动补链；库中**已有**的叶子-only 证书不会自动回填。可选：加一次性 CLI/管理动作遍历 `chain_count=1` 的证书并尝试 AIA 补链（注意外网可达与 SSRF 限制），或提示用户重新导入 |

### P3 — 长期（路线图）

多中心 HA（PostgreSQL 共享存储 + 会话外部化）、登录限流外部化（Redis/DB）、更多部署目标类型（FTP/IPv6）。

> **P2 详细规划**：见 [`15-p2-roadmap.md`](./15-p2-roadmap.md)（2026-12-14 起草，**仅规划、未实施**）。
> 已包含现状盘点、目标架构、P2-0～P2-7 工作包、关键决策、验收标准、风险与开放问题、排期。

## 4. 关键上下文（操作手册）

### 4.1 常用命令

```powershell
# 构建
go build -o build\argus.exe .\cmd\argus

# 全量验证
go vet ./...; go test ./...
go test -tags integration ./internal/tests/e2e/ -run TestMCPStdioEndToEnd   # 需 $env:ARGUS_E2E_BIN 指向二进制

# 覆盖率（函数级；total 行是总体，按包筛 0% 函数找缺口）
go test ./... -coverprofile=coverage -covermode=atomic
go tool cover -func coverage          # 注意：文件名叫 coverage 而非 coverage.out

# MCP HTTP 传输验证（integration tag，需二进制）
$env:ARGUS_E2E_BIN = "D:\opencode\SuperCert\build\argus.exe"
go test -tags integration ./internal/tests/e2e/ -run "TestMCPHTTP" -v
# 本地手工验证：起服务端（config 里 mcp.enabled: true）→ init-admin →
# 登录改密 → 建只读/全权两个 API Token → 用 SDK StreamableClientTransport 连 /mcp

# 前端
cd web; npx tsc -b; npx vitest run; npm run build     # build 输出到 webassets/dist（go:embed 源）
cd site-docs; npm run build                            # 文档站（死链会报错）

# MCP 一键验证脚本（自建环境，跑完自动清理）
powershell -ExecutionPolicy Bypass -File $env:TEMP\opencode\argus-mcp-verify.ps1
```

### 4.2 发版流程

1. CHANGELOG 写 `## [未发布]` → 发版时转正为 `## [X.Y.Z] - 日期`
2. bump `cmd/argus/cmd/root.go` 的 `version`
3. commit → `git tag -a vX.Y.Z` → **双端推送**（`git push github main` + `git -c credential.helper=wincred push origin main`，tag 同理）
4. CI 自动：校验 CHANGELOG 有条目 → 6 平台构建 → 建 Release；文档站 Pages 同步部署

> CI guard 强制：**CHANGELOG 没有对应版本条目会直接失败**。

### 4.3 踩过的坑（重要）

| 坑 | 说明 |
|---|---|
| **jsonschema tag 不能含 `=`** | SDK 的 tag 解析器把 `acme=SSL` 当选项赋值，直接 panic。描述里用「acme 表示 SSL」 |
| **PowerShell 读子进程 stdout 要指定 UTF8** | 否则按本地代码页（GBK）解码，中文把 JSON 结构破坏（引号被吃进多字节字符）→ `$psi.StandardOutputEncoding = [Text.Encoding]::UTF8` |
| **PowerShell here-string `@"` 后不能跟内容** | 必须独占行尾，否则解析报错；复杂脚本一律落盘成 .ps1 再跑 |
| **PS 5.1 跑脚本要 CRLF + BOM** | 落盘后转换：`-replace "\r\n","\n" -replace "\n","\r\n"` + `UTF8Encoding($true)` |
| **控制台内联中文会被损坏** | 校验文件内容用落盘 + `[IO.File]::ReadAllText(path, UTF8)` 再读，别用内联中文 grep |
| **go:embed 路径是 `webassets/dist`** | 不是 `web/dist`；前端 `npm run build` 的 outDir 已指向 `../webassets/dist` |
| **domain 实体无 json tag** | 任何跨边界序列化（REST 响应 → 远程 ops）都要 DTO 层，不能直接 unmarshal 进 domain 实体 |
| **`.ac4-test/` 等联调产物** | 未 gitignore，提交前必须删；`mock-data/`、`data/` 已 gitignore |
| **`internal/testutil` 有 import cycle 陷阱** | 已拆出 `internal/testcert`（纯 stdlib，`GenTestCert`/`GenEd25519Key`/`RandSuffix`），`testutil` 只留 `live_server.go`/`docker.go`；certbundle/e2e 测试统一用它（T9，`40edb77`） |
| **IIS 中间证书必须进 `LocalMachine\CA`** | 部分 Windows Server 的 `Import-PfxCertificate` 只放「个人」存储，HTTP.sys 不查该存储 → IIS 只下发叶子证书，手机报 `CERT_AUTHORITY_INVALID`。IIS 脚本已显式写 CA 并自检（v1.7.2） |
| **AIA 补链默认拒绝私网** | `certchain.Complete` 生产默认只允许公网 http(s)，内网 CA 的 AIA 会被拒（记录日志但不阻断签发/导入）；需要时手动导入完整链 |
| **长内容把页面撑宽** | 长域名 / 账户名 / 部署目标名 / 错误消息：容器需 `min-w-0`，不可断行文本用 `break-all` / `truncate`，flex 行加 `flex-wrap`；`SidebarInset` 也需 `min-w-0`（v1.7.3） |
| **裸域 + www** | 签发时两个域名都要填；`*.ab.com` 不覆盖 `ab.com`；证书只保证 TLS，301 跳转仍需服务器配置；IIS「主机名」可逗号分隔多个，一次创建全部绑定（v1.8.0） |
| **PowerShell here-string 匹配文件内容常失败** | 目标 Go 文件多为 LF 行尾，而 here-string 是 CRLF——匹配前先 `-replace "\r\n","\n"` 归一化；或直接用 edit 工具（ASCII 片段） |
| **PS 5.1 无 3 参数 `Replace` / `IndexOf` 后要手动拼** | `$t.Replace($a,$b,1)` 会报"找不到替换"；用 `IndexOf` + `Substring` 拼接实现单次替换 |
| **`go test -race` 本机跑不了** | 需 gcc/cgo，Windows 开发机未装；并发单测可跑，竞态检测靠 CI（Linux） |
| **SDK 客户端连不上先查响应体** | Streamable HTTP 出错时 SDK 只给状态码；用裸 HTTP 打一发看 body 才能定位（本次靠这招发现 `Bearer Bearer` 双前缀） |
| **PFX「密码不正确」多半不是密码** | AES-256/PBES2 的 PFX 在 Server 2016 及更早解不开，CryptoAPI 报「指定的网络密码不正确」。见 §2.11 与 `deploy.pfx_profile` |
| **IIS 证书「名称」列是 FriendlyName** | `Import-PfxCertificate` 不设置它 → 列为空。部署脚本已在导入后赋值（主域名）；下载的 PFX 需手工填 |

### 4.4 测试环境变量

- `ARGUS_E2E_BIN`：指向 `build/argus.exe` 才跑 stdio e2e
- `ARGUS_JWT_SECRET` / `ARGUS_MASTER_KEY`：本机 Machine 级已存在，会影响本地实例解密（与建库时不一致则渠道凭据等加密字段解不开，登录不受影响）
- `ARGUS_API_TOKEN`：远程模式 token（也可用 `--token`）

## 5. 本地开发实例现状

| 项 | 值 |
|---|---|
| 地址 | http://127.0.0.1:8443 |
| 二进制 | `D:\opencode\SuperCert\build\argus.exe`（2026-12-14 已用 v1.11.0 源码构建；如需与 Release 完全一致可重新 `go build`） |
| 配置 | `%TEMP%\opencode\argus-web\config.yaml`（临时目录，不污染仓库） |
| 数据 | 仓库 `data/argus.db`（gitignore；**库里基本是空的**，只有 admin 用户） |
| 管理员 | `admin` / `DevReset2026Argus`（开发环境临时值，≥12 位含大小写数字） |
| 启动脚本 | `%TEMP%\opencode\argus-web-start.ps1` |
| **当前状态** | **已停止**（2026-11-03）：进程已终止、8443 已释放、浏览器标签页已关；上述配置与数据保留，随时可重启 |

重启：`powershell -ExecutionPolicy Bypass -File %TEMP%\opencode\argus-web-start.ps1`（脚本自带健康检查等待）

停掉：`Get-CimInstance Win32_Process -Filter "Name='argus.exe'" | ? { $_.CommandLine -like "*argus-web*" } | % { Stop-Process -Id $_.ProcessId -Force }`

## 6. 风险与遗留

| 风险 | 状态 / 缓解 |
|---|---|
| M2 HTTP 传输的 DNS rebinding CVE | **已解决**：SDK 默认防护 + `http.NewCrossOriginProtection()`（v1.5.0） |
| 远程模式无法确认服务端 `allow_key_download` | 当前按最小暴露直接不注册 T13；见 TODO T5 |
| 主密钥不可轮换 | 轮换需重新加密全部私钥/凭据（规划中） |
| 生产机密码 | 用户侧持有，未记录在本仓库 |
| `data/argus.db` 本地库近乎空 | 若要有数据的验证环境，可从生产备份 restore（`argus restore`） |
| 仓库级 gofmt 漂移 | **已清理**（`15a93cc`）：`internal/` `cmd/` 全部 gofmt-clean；后续提交建议在 CI/本地跑 `gofmt -l` 防回退 |
| 旧 Windows 根证书缺失 | IIS 链自检会在部署记录告警；需 Windows Update 或手动安装根证书（如 ISRG Root X1）。无法由 Argus 自动安装（涉及信任决策） |
| AIA 补链依赖外网 | 离线/内网环境无法补链；已有完整链（ACME）不受影响。历史叶子-only 证书见 T18 |
| 验证访问的 SSRF 面 | `verify-domains` 由 admin/operator 显式触发，为支持内网证书允许私网域名；存在被用于探测内网 HTTP 的可能。若需收紧，加配置开关/域名白名单，或限制仅公网 |
| canonical 标记会改变续期 SAN | 仅当主域名或其对应域名在台账标记 canonical 时补别名；补上后取消标记**不会**自动移除（续期只加不减），需要移除须重新签发 |
