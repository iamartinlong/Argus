# 15 P2 路线图：多实例 / 高可用 / 状态外部化

> 状态：**规划中（Draft）**，未实施
> 起草：2026-12-14
> 关联：`docs/plan/14-handover.md` §3 P3；当前版本 v1.11.0
> 范围：让 Argus 从「单实例 + 本地 SQLite」演进为「2+ 实例 + 共享 PostgreSQL」的
> 可用架构；本文件只做设计与排期，不含代码变更。

---

## 1. 目标与非目标

### 1.1 目标

1. **HTTP 层可水平扩展**：2 台及以上 Argus 实例放在负载均衡后，不需要会话粘滞。
2. **后台任务只执行一次**：定时扫描、日志清理、Agent 离线检测、部署重试、
   Agent 任务超时回收等多实例下不重复执行。
3. **事件与通知不丢失、不重复**：签发/续期/部署事件跨实例传递；实例重启后
   未处理事件可继续投递；重复投递有幂等保护。
4. **认证与限流共享**：刷新令牌轮换、登录失败锁定在多实例间一致。
5. **文件类资源共享**：Agent 二进制、备份等不再依赖单机目录。
6. **可滚动升级**：数据库迁移有互斥；旧实例可安全下线；升级期间任务不丢。
7. **可观测**：能看出哪个实例是 leader、锁等待、outbox 积压、扫描耗时。

### 1.2 非目标

- 多地域双活、跨城容灾、数据分片；
- Kubernetes Operator / 自动扩缩容；
- 强制引入 Redis / Kafka（可作为可选适配器）；
- SQLite 多实例支持（SQLite 仍只用于单实例）；
- 主密钥 / JWT 密钥在线轮换（单独议题）；
- 重写为微服务。

---

## 2. 现状盘点（按多实例风险排序）

| 组件 | 当前实现 | 多实例问题 | P2 动作 |
|---|---|---|---|
| **定时扫描** | 每个实例启动 `robfig/cron`（`internal/infrastructure/scheduler/scheduler.go:32`）；`SchedulerService` 只有进程内 `scanMu`（`scheduler_service.go:43`） | N 个实例同时扫描：重复续期、重复通知、重复任务日志 | 分布式锁 / leader |
| **登录限流** | 进程内 `LoginLimiter` map（`auth_service.go:205`） | 每个实例独立计数，攻击可轮换实例绕过；锁定状态不一致 | DB/Redis 限流器 |
| **刷新令牌轮换** | `GetByTokenHash` → `Revoke` → `Create`（`auth_service.go:119`）非原子 | 同一 refresh token 并发请求两个实例可能都成功，产生两条新会话 | 单事务原子轮换 |
| **部署锁** | 进程内 `sync.Map` 按证书 ID（`deploy_service.go:36`） | 两个实例可同时对同一证书发起部署，产生重复部署记录/任务 | DB 锁 + 事务校验 |
| **事件总线** | 进程内 `EventBus`（`internal/application/events.go`） | 请求落在 A，通知订阅只在 A 触发；B 实例收不到；重启丢事件 | 事务性 outbox + 消费器 |
| **部署重试** | `RunScan` 中调用 `RetryFailed`（`serve.go:189`） | 每个实例都重试，可能重复执行 | 锁 / leader |
| **Agent 离线检测** | 每实例 30s goroutine（`serve.go:198`） | 重复更新/日志；结果幂等但噪音大 | leader / 锁 |
| **Agent 任务领取** | DB 事务 + 条件 `UPDATE ... WHERE status='pending'`（`agent_store.go` ClaimNext） | **已是多实例安全**；仅超时回收的 SELECT+UPDATE 需要收敛 | 保留 + 回收加锁 |
| **日志保留清理** | 每实例每日任务（`serve.go:195`） | 重复 DELETE；幂等但浪费 | leader / 锁 |
| **Agent 二进制** | 本地目录 `filepath.Dir(dsn)/agent-binaries`（`serve.go:166`） | 上传到 A，B 看不到/下载 404；版本列表不一致 | BlobStore（共享 FS/S3） |
| **备份** | `argus backup` 写本地文件（`cmd/argus/cmd/backup.go`） | 多实例各自备份；恢复入口不明确 | 单点执行 + 共享存储 |
| **数据库迁移** | `Open()` 时自动 `migrate()`（sqlite/pg） | 多实例同时启动会竞争 DDL | 迁移互斥 / 独立 migrate 命令 |
| **MCP HTTP** | Stateless + 每请求按 scope 构建 Server，进程内缓存 | 无状态，基本安全 | 仅需共享配置/审计一致性 |
| **配置/密钥** | 每实例 `config.yaml` + ENV | 配置漂移、JWT/主密钥不一致会导致解密/登录异常 | 启动一致性校验 |
| **健康检查** | `/healthz` 只返回进程存活 | 无法判断 DB/迁移/依赖是否就绪 | 新增 `/readyz` |
| **指标** | `/metrics` 每实例独立 | 无实例/leader 维度；重复计数 | 加 labels |

---

## 3. 目标架构

```text
                    ┌─────────────────────────────┐
                    │  LB / 反向代理（TLS 终止）   │
                    └──────────────┬──────────────┘
                                   │  无粘滞
                 ┌─────────────────┼─────────────────┐
                 │                 │                 │
           ┌─────▼─────┐     ┌─────▼─────┐     ┌─────▼─────┐
           │ Argus #1  │     │ Argus #2  │     │ Argus #N  │
           │ HTTP/MCP  │     │ HTTP/MCP  │     │ HTTP/MCP  │
           └─────┬─────┘     └─────┬─────┘     └─────┬─────┘
                 │                 │                 │
                 └─────────────────┼─────────────────┘
                                   │
              ┌────────────────────┼────────────────────┐
              │                    │                    │
     ┌────────▼────────┐  ┌────────▼────────┐  ┌────────▼────────┐
     │ PostgreSQL      │  │ BlobStore       │  │ Redis（可选）   │
     │ 数据 + 锁 + outbox│ │ S3/MinIO 或 NFS │  │ 限流/缓存       │
     └─────────────────┘  └─────────────────┘  └─────────────────┘
```

原则：

- **PostgreSQL 是唯一事实源**：数据、分布式锁、事件 outbox、限流（可选）都在库里。
- **HTTP 无状态**：access token 为 JWT；refresh token 存 DB；不要求 LB 粘滞。
- **后台任务两种模式**：
  - 正确性要求高的任务用**按任务加锁**（scan / deploy / retry）；
  - 高频、可幂等的 housekeeping 用 **leader 选举**减少重复噪音。
- **文件与二进制**走 `BlobStore` 接口：单实例默认本地目录，多实例切 S3/NFS。
- **SQLite 保持单实例模式**，`ha.enabled=true` 时拒绝 SQLite（或至少强警告）。

---

## 4. 工作包与里程碑

### P2-0 基础前置（1–2 天）

- 配置新增（建议）：
  ```yaml
  ha:
    enabled: false
    instance_id: ""        # 空则启动时生成
    lock_ttl: 10m
    leader_ttl: 30s
  blob:
    driver: local          # local | s3 | nfs
  ```
- `ha.enabled=true` 且 `storage.driver=sqlite` → 启动失败并给出明确提示。
- 启动一致性校验：JWT secret、master key、DB 连通、迁移版本。
- 新增 `GET /readyz`：DB ping + 迁移完成 + Blob 可写（可选 leader 状态）。
- 迁移互斥：PostgreSQL advisory lock（固定 key）包住 `migrate()`；
  或新增 `argus migrate` 子命令，服务启动只校验不自动迁移。
- 交付：两实例同时启动不冲突；`/readyz` 能反映依赖状态。

### P2-1 分布式锁与 leader（2–3 天）

- 新增 `internal/infrastructure/coordination`：
  - `Locker` 接口：`Acquire(ctx, name, ttl) (release, error)`；
  - PostgreSQL 实现：`coordination_locks(name PK, owner, expires_at)`，
    用 `INSERT ... ON CONFLICT ... WHERE expires_at < now()` 原子抢锁；
  - 时间比较使用 **DB `now()`**，避免实例时钟漂移；
  - 租约续期（长任务）或按任务设置足够 TTL。
- leader 选举（可选）：`coordination_leader(name PK, owner, expires_at)`，
  心跳续约；leader 负责维护类任务。
- 接入：
  - `SchedulerService.RunScan` 外层加 `lock("scan")`；
  - `startMaintenance` 加 `lock("maintenance")`；
  - `RetryFailed` 加 `lock("deploy-retry")`；
  - `ReconcileStaleOffline` / `ReconcileStaleAgentTasks` 加锁或 leader。
- 交付：两实例只产生一份扫描任务日志；kill 持锁实例后 TTL 到期可接管。

### P2-2 会话与登录限流（1–2 天）

- **刷新令牌原子轮换**：
  - 新接口 `Rotate(ctx, oldHash, newSession) (bool, error)`；
  - 单事务：`UPDATE refresh_sessions SET revoked_at=now() WHERE token_hash=? AND revoked_at IS NULL`，
    影响行数 1 才插入新会话；否则返回冲突（401/重试）。
  - 旧接口保留兼容单实例。
- **登录限流**：
  - `LoginLimiter` 抽成接口；
  - PostgreSQL 实现：`login_attempts(scope_key PK, failures, locked_until, updated_at)`，
    原子 upsert；清理过期行；
  - 可选 Redis 适配器（若已有 Redis）。
- 交付：两个实例并发刷新只成功一次；跨实例累计 5 次失败后锁定。

### P2-3 事件 outbox 与通知（2–3 天）

- 新表 `event_outbox`：
  `id, name, payload, idempotency_key, created_at, available_at, attempts,
   locked_by, locked_until, processed_at, last_error`。
- 发布：`EventPublisher.Publish` 写 outbox（与业务写库尽量同事务）；
  保留进程内 `EventBus` 供本实例立即消费。
- 消费：每实例 dispatcher 用 `FOR UPDATE SKIP LOCKED` 批量领取，
  交给本地订阅者（通知服务），成功后标记 processed；失败指数退避。
- 幂等：通知发送日志增加唯一键（事件 + 渠道 + 接收人），重复投递不重复发。
- 清理：processed 超过 N 天由维护任务删除。
- 交付：A 实例签发、B 实例处理通知；重启后未处理事件继续投递。

### P2-4 Agent 二进制与备份共享存储（2–3 天）

- `BlobStore` 接口：`Put/Get/Stat/List/Delete`；
  - `local`：现有目录（单实例）；
  - `s3`：S3/MinIO，支持 presigned URL 或服务端代理下载；
  - `nfs`：共享挂载。
- Agent 二进制元数据入库（版本、大小、SHA256、上传时间），
  列表/下载不再依赖本地目录扫描；上传改为流式，避免一次性读入内存。
- 备份：文档明确 HA 下由单一节点/外部定时任务执行；
  PostgreSQL 使用 `pg_dump`，对象存储单独备份。
- 交付：A 上传、B 列表/下载成功；SHA256 校验一致。

### P2-5 部署 / Agent / MCP 一致性（1–2 天）

- `DeployService`：用 DB 锁替换 `deployLocks sync.Map`；
  `hasRunningDeploy` 的 check-then-act 放进同一锁/事务。
- `RetryFailed`：按部署记录加锁，避免两实例同时重试同一记录。
- Agent 任务：`ClaimNext` 已安全；`MarkStaleTasks` 的 SELECT+UPDATE
  收敛到锁内，避免重复处理同一批超时任务。
- MCP HTTP：无状态，保持现状；补一个两实例并发调用的 e2e（可选）。
- 交付：同一证书并发部署只产生一条执行记录；Agent 任务不重复。

### P2-6 可观测性与运维（1–2 天）

- `/readyz`（DB / 迁移 / Blob / leader）。
- Prometheus labels：`instance_id`、`is_leader`。
- 指标：扫描耗时/跳过次数、锁等待、outbox 积压、通知重试、部署重复拒绝。
- 结构化日志带 `instance_id`、`request_id`。
- 运维手册：滚动升级、leader 故障、锁卡住、outbox 积压、PG 备份恢复、
  时钟同步要求（NTP）。

### P2-7 压测与故障演练（1–2 天）

- 负载：N 实例 + 并发签发/部署/通知。
- 故障：
  - kill leader 正在扫描；
  - PG 短暂不可用；
  - 两实例同时点部署；
  - 刷新令牌并发；
  - outbox 消费中断后重启；
  - 时钟偏差（验证 DB 时间方案）。
- 输出：瓶颈、告警阈值、回滚步骤。

---

## 5. 关键设计决策

| 决策 | 建议 | 理由 |
|---|---|---|
| 锁实现 | **租约表**（`coordination_locks`）为主，迁移用 PG advisory lock | 可观测、可跨连接池、易测试；advisory lock 连接生命周期难控 |
| leader vs 按任务锁 | **按任务锁保证正确性**；leader 仅减少 housekeeping 噪音 | 单点 leader 故障会停所有后台任务；按任务锁可并行 |
| 事件传递 | **事务性 outbox + 本地 EventBus** | 不引入 MQ；重启不丢；天然支持多实例 |
| 限流 | **PostgreSQL 适配器默认**，Redis 可选 | 登录 QPS 低，不强制新组件 |
| Blob | **接口 + local/S3/NFS** | 单实例零变化；多实例有明确升级路径 |
| 迁移 | **启动时 advisory lock** 或独立 `migrate` 子命令 | 避免多实例 DDL 竞争 |
| 时间 | 锁/租约用 **DB now()** | 避免实例时钟漂移导致双持锁 |
| SQLite | **仅单实例**；`ha.enabled` 时拒绝 | WAL 单写者，不适合共享 |

---

## 6. 迁移与兼容

### 6.1 单实例 → 多实例

1. `argus backup`（SQLite）并验证可恢复；
2. 切换到 PostgreSQL（现有 `storage.driver=postgres` 已支持）；
3. 所有实例使用**相同的** `ARGUS_JWT_SECRET`、`ARGUS_MASTER_KEY`；
4. 前置 LB，关闭粘滞；
5. `ha.enabled=true`，逐台启动；
6. 验证 `/readyz`、扫描任务日志、通知、Agent 任务。

### 6.2 滚动升级

- 数据库迁移必须向后兼容至少一个 minor；
- 新实例先启动（迁移锁），旧实例继续服务；
- 观察 outbox/锁/错误率，再逐台下线旧实例；
- 大表变更走 expand/contract（先加列、双写/回填、再删旧列）。

### 6.3 兼容性

- 单实例 SQLite 行为不变；P2 新表/新代码默认不启用。
- MCP stdio 模式不受影响。
- API 响应保持兼容；新增字段只增不改。

---

## 7. 验收标准（DoD）

在 2 实例 + 共享 PostgreSQL + LB 环境下：

1. 登录/刷新/登出跨实例正常；同一 refresh token 并发只成功一次。
2. 跨实例累计 5 次失败登录触发锁定；锁定到期自动恢复。
3. 一个扫描周期只产生一条扫描任务日志；无重复续期/通知。
4. 同一证书并发部署：一个成功，另一个 409/等待；无重复部署记录。
5. Agent 任务只被一个 Agent 领取一次；超时回收只处理一次。
6. A 实例签发证书，B 实例的通知订阅者能收到并只发送一次。
7. A 上传 Agent 二进制，B 能列表/下载且 SHA256 一致。
8. kill 持锁实例：TTL 后任务被接管；outbox 事件重启后继续投递。
9. 两实例同时启动执行迁移：无错误、无重复迁移。
10. `/readyz` 能正确反映 DB/迁移/Blob 状态；指标含实例与 leader 维度。

---

## 8. 风险与开放问题

| 风险/问题 | 说明 | 缓解 |
|---|---|---|
| PostgreSQL 单点 | DB 故障则全站不可用 | 使用托管 PG 或 Patroni；备份/恢复演练 |
| 锁租约过期 | 长扫描超过 TTL 可能双执行 | 续约或按任务设置足够 TTL；扫描拆分 |
| 时钟漂移 | 租约判断错误 | 统一用 DB `now()`；NTP |
| outbox 积压 | 消费失败堆积 | 指标告警、重试上限、死信表 |
| 通知 exactly-once | 分布式下难保证 | at-least-once + 发送日志唯一键 |
| Agent 二进制大文件 | 现有 `data []byte` 全量读入 | 改流式上传/下载，限制大小 |
| 配置漂移 | 各实例配置不一致 | 启动校验 + 配置中心/ConfigMap |
| PgBouncer | 会话级 advisory lock 不兼容 | 用租约表而非会话锁 |
| SQLite 误用于多实例 | 数据损坏风险 | `ha.enabled` 时拒绝启动 |
| 旧客户端缓存 | 升级期间前端资源版本不一致 | 静态资源 hash + 短缓存；API 兼容 |

### 需要产品/运维确认

1. 目标实例数与 RTO/RPO？
2. PostgreSQL 是自建还是托管？是否经过 PgBouncer？
3. 是否已有 Redis / S3/MinIO / NFS 可复用？
4. SQLite 单实例是否仍需长期支持？
5. 滚动升级可接受的停机窗口？

---

## 9. 工作量与顺序

| 工作包 | 估算 | 依赖 | 风险 |
|---|---|---|---|
| P2-0 基础前置 | 1–2d | — | 低 |
| P2-1 锁与 leader | 2–3d | P2-0 | 中 |
| P2-2 会话与限流 | 1–2d | P2-0 | 中 |
| P2-3 outbox | 2–3d | P2-1 | 中高 |
| P2-4 BlobStore | 2–3d | P2-0 | 中 |
| P2-5 部署/Agent/MCP | 1–2d | P2-1 | 中 |
| P2-6 可观测性 | 1–2d | P2-1/3 | 低 |
| P2-7 压测/演练 | 1–2d | 全部 | 中 |

合计约 **2.5–3 周**（单人，含评审）；P2-1 完成后可并行 P2-2/P2-4。

建议顺序：**P2-0 → P2-1 → P2-2 → P2-3 → P2-5 → P2-4 → P2-6 → P2-7**。
（先保证「不重复执行」，再保证「事件不丢」，最后处理文件与演练。）

---

## 10. 参考代码位置

| 主题 | 文件 |
|---|---|
| 登录限流 | `internal/application/auth_service.go:205` |
| 刷新轮换 | `internal/application/auth_service.go:119` |
| 扫描锁 | `internal/application/scheduler_service.go:43` |
| cron | `internal/infrastructure/scheduler/scheduler.go:32` |
| 部署锁 | `internal/application/deploy_service.go:36` |
| 事件总线 | `internal/application/events.go` |
| Agent 任务领取 | `internal/infrastructure/storage/sqlite/agent_store.go` |
| Agent 二进制 | `internal/application/agent_service.go:55` |
| 启动接线 | `cmd/argus/cmd/serve.go:166`、`:170`、`:195` |
| 存储/迁移 | `internal/infrastructure/storage/{sqlite,postgres}` |
| 备份 | `cmd/argus/cmd/backup.go` |

---

## 11. 下一步

1. 评审本文件，确认 §8 的 5 个开放问题；
2. 产出 P2-0 + P2-1 的详细设计（表结构、接口、失败语义）；
3. 在 PostgreSQL 上完成「两实例只跑一次扫描」的原型验证；
4. 再决定是否进入编码。
