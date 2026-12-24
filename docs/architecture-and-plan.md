# Oasis（绿洲）工程架构与实施计划

> 本文档为 **Oasis（绿洲）** 的自包含工程设计规范与分阶段实施蓝图（前身 RigDeck v1 全面重构版）。可将其直接复制到新建仓库（如 `oasis/`）的 `docs/architecture-and-plan.md` 中，并一并复制已定稿的 `docs/oasis-brand/` 矢量 SVG 品牌套件，作为新工作区的唯一架构真相源直接开工，无需反复查阅 v1 旧代码。

---

## 1. 项目愿景与核心重构决策

### 1.1 系统定位

Oasis（绿洲）是面向矿场与算力集群的自托管运维控制平台，从零构建于全新仓库，使用干净的无历史包袱数据库 Schema，覆盖以下能力：

- **Linux CPU / GPU 矿机全生命周期管理**：纳管、部署、多矿工并发实例、飞行表编排与灰度下发、多矿池故障转移（Failover）、单调时钟看门狗与自动恢复、在线日志与交互终端。
- **带外管理与固件配置**：Redfish / IPMI 电源控制、传感器与事件日志采集、Supermicro SUM BIOS 读写与回滚日志。
- **多端协同体验**：React Web 管理台、Flutter 双端 App（iOS / Android，可选构建 PWA）以及兼容 AI Agent 的 Streamable HTTP MCP 接口。
- **系统级实时告警**：事件聚合防风暴，直连 iOS APNs 与 Android FCM 离线锁屏弹窗推送，支持深链直达故障矿机。

### 1.2 四大核心架构决策

| 编号 | 决策 | v1 痛点 | v2 目标架构 |
|---|---|---|---|
| **D1** | **全栈 Golang 统一主控与运行层** | Rust + Python 双语言割裂；`rig-runtime.py`（1,549 行）依赖目标机 Python/curl/screen，存在 `null` 崩溃、`NaN` 破 JSON、无 `fsync` 断电瘫痪、进程孤儿等大量缺陷 | 单一 Go Monorepo：`cmd/server`（主控）+ `cmd/agent`（`CGO_ENABLED=0` 静态 Linux 单二进制）+ `pkg/protocol`（共享强类型协议结构体），彻底废除 Python 运行层（含 `bios-sum.py`） |
| **D2** | **通信模型反转（Push > Pull）** | 主控每 10 秒通过 SSH 轮询 `cat snapshot.json`，半开 TCP 最长卡死 90 秒，NAT/内网穿透困难，离线检测严重滞后 | 矿机 **Go Agent 主动建立双向 WSS 长连接**（心跳 + 指标推送 + 事件补发 + 指令下发 + 终端/日志流复用）；SSH 降级为**仅用于首次一键部署 Agent 与极端故障急救** |
| **D3** | **在线/离线状态机成为一等公民** | `latest_observations` 混存状态、样本、硬件和错误；SSH 失败每 10 秒覆写 `data = null` 和 `observed_at = now()`，抹掉最后在线时间与硬件信息，导致“重新上线后才知道离线多久” | 独立 `machine_status` 表分离**连接状态机**（`online` / `last_online_at` / `offline_since` / `offline_reason`）与**最后一次成功快照**（硬件/系统/挖矿/功耗/传感器）；离线当秒感知、当秒计时、当秒入库事件并推送，且永不清空历史硬件与最后读数 |
| **D4** | **原生移动优先（Mobile-First API）** | 单一 Cookie+CSRF 鉴权不适合移动端；全量 10 秒轮询费电且易冻结；手写 OpenAPI 经常与路由漂移（202/204 写反） | **双轨鉴权**（Web Cookie+CSRF / App 15m Access + 30d 可撤销轮换 Refresh Device Session / API Token）；**SSE 实时状态流**取代轮询；**Huma v2 自动生成 OpenAPI 3.1** 同步产出 TS 与 Dart 客户端；内置 **APNs + FCM 系统级推送与防风暴聚合器** |

---

## 2. Monorepo 目录结构与技术栈选型

### 2.1 仓库目录结构

```text
oasis/
├── cmd/
│   ├── server/                  # 主控二进制: serve | migrate | create-admin | generate-key | openapi
│   └── agent/                   # 静态 Linux Agent: run | status | start | stop | restart | log | attach | version
├── pkg/
│   └── protocol/                # 主控 & Agent 共享强类型协议（Envelope/心跳/遥测/事件/操作/终端帧），零内部依赖
├── internal/
│   ├── domain/                  # 纯业务模型、枚举、显式状态机、结构化错误码（零框架/DB 依赖）
│   ├── store/
│   │   ├── migrations/          # 全新 PostgreSQL 18 SQL 迁移（全部 UTC 分区）
│   │   ├── queries/             # sqlc 查询定义（.sql）
│   │   ├── sqlc.yaml            # sqlc 配置（pgx/v5）
│   │   └── db/                  # sqlc 生成的强类型查询代码
│   ├── vault/                   # AES-256-GCM (v1: 前缀 + AAD 绑定 machine_id:column) + Argon2id 密码哈希
│   ├── auth/                    # Web Cookie+CSRF / App Device Session (JWT+Refresh 轮换) / API Token
│   ├── agenthub/                # WSS 长连接注册表、5s 断连宽限 / 15s 心跳超时判定、RPC/日志/PTY 多路复用
│   ├── jobs/                    # 无全局大锁调度器（SKIP LOCKED + machine_locks）、UNNEST 批量入队、优雅停机
│   ├── fleet/                   # 机器 CRUD、SSH 批量指纹探测、SSH 一键引导部署 Agent 与应急通道
│   ├── flights/                 # 飞行表编译、单遍模板展开、原生与 hive-custom 适配器（支持多矿池 failover）
│   ├── bmc/                     # Redfish（限并发+LRU TLS 缓存）、IPMI lanplus/DCMI、纯 Go SUM BIOS XML 适配
│   ├── notify/                  # 事件总线、防抖与批量聚合防风暴、APNs HTTP/2 (.p8)、FCM HTTP v1（支持代理）
│   ├── stream/                  # 面向 Web / Flutter App 的 SSE 实时广播中心 (/api/v1/stream)
│   └── api/                     # Huma v2 REST + 自动 OpenAPI 3.1 + WS 终端代理 + Streamable HTTP MCP
├── apps/
│   ├── web/                     # React + TypeScript + Vite 管理台（复用并重构 v1 UI 与状态层）
│   └── mobile/                  # Flutter 双端 App（iOS / Android / 可选 PWA）
├── deploy/
│   ├── build-release.sh         # 原子化构建与版本切换（frontend dist.next -> symlink 切换）
│   ├── install.sh               # 幂等原生安装脚本（不覆盖已有自定义配置）
│   ├── oasis-server.service     # 无 ExecStartPre 编译耦合的主控 systemd 单元
│   ├── oasis-agent.service      # 单单元 KillMode=process 的矿机 Agent systemd 单元
│   └── Caddyfile.in             # HTTPS / PWA CSP 模板
├── docs/
│   ├── architecture-and-plan.md # 本文档
│   └── oasis-brand/             # 已定稿的 Oasis 矢量 SVG 品牌套件（App 图标/Favicon/横版字标/单色通知标）
├── .golangci.yml                # 静态检查配置
├── Makefile                     # sqlc / openapi / codegen / build-agent / test 统一入口
└── go.mod
```

**依赖方向铁律**（CI 通过脚本/检查强制守护）：

- `pkg/protocol`：不依赖任何 `internal/` 包，仅依赖标准库。
- `internal/domain`：不依赖 `http`、`pgx`、`ssh`、`bmc` 等基础设施包。
- `internal/store` → `internal/domain`（禁止 `store` 反向依赖业务服务层，杜绝 v1 `infra → app` 依赖倒置）。
- `internal/api` → 各业务服务 + `internal/auth` + `internal/stream`（禁止 HTTP handler 直写 SQL）。

### 2.2 核心技术栈选型

| 层级 | 选型 | 选型理由 |
|---|---|---|
| **语言与运行时** | Go 1.24+ | 秒级编译、天然单调时钟 `time.Time`、`context.Context` 全链路超时取消、一行命令交叉编译全静态 Linux Agent |
| **HTTP & OpenAPI** | `net/http` (ServeMux) + `Huma v2` | 基于 Go struct 自动生成 **OpenAPI 3.1**，彻底消灭手写 OpenAPI 与路由实现漂移 |
| **数据库与 SQL** | PostgreSQL 18 + `pgx/v5` + `sqlc` | 编译期强类型 SQL，彻底告别 `to_jsonb()` + `map[string]any` 隐式映射 |
| **密码与加密** | `golang.org/x/crypto/argon2` + 标准库 `crypto/aes` (GCM) | Argon2id 抗暴力破解，GCM 绑定 AAD 与密钥版本前缀支持轮换 |
| **Agent 长连接** | `coder/websocket` (WSS) | 轻量、支持 `context` 取消、并发读写安全、易于穿透 Nginx/Caddy/Cloudflare Tunnel |
| **Agent 终端托管** | `creack/pty` + `SysProcAttr{Setpgid: true}` | 彻底取代 GNU `screen`，无 session 竞态，精确进程组回收零孤儿 |
| **SSH（引导/应急）** | `golang.org/x/crypto/ssh` | 运维界成熟标准库，配合 single-flight 连接池与全链路 `context` 超时 |
| **MCP 接口** | `modelcontextprotocol/go-sdk` (Streamable HTTP) | 与 REST 共享同一套服务层、鉴权、幂等与审计 |
| **APNs / FCM 推送** | `sideshow/apns2` (或自封装 HTTP/2 ES256) + FCM HTTP v1 (`golang.org/x/oauth2`) | 支持 `time-sensitive` 穿透专注模式、Android `HIGH` 优先级唤醒，原生支持 `OASIS_PUSH_PROXY` |
| **Web 前端** | React 19 + TypeScript + TanStack Query + `openapi-fetch` + ECharts | 从 OpenAPI 3.1 生成 `schema.d.ts`，搭配 SSE 增量更新 |
| **双端 App** | Flutter 3.x + `Riverpod` + `GoRouter` + `Dio` + `flutter_secure_storage` + `firebase_messaging` + `xterm` | 一套代码出 iOS + Android（兼顾 PWA），`openapi_generator` / `swagger_parser` 生成 Dart SDK |
| **质量保障** | `golangci-lint` + `sqlc vet` + `testcontainers-go` | 真实 PostgreSQL 18 集成测试、竞态检测 `go test -race` |

---

## 3. 全新 PostgreSQL 18 数据库 Schema 设计

> 所有时间字段统一使用 `timestamptz` 并按 **UTC** 存储与分区。以下 DDL 可直接作为 `internal/store/migrations/0001_init.sql` 落地。

### 3.1 身份、多端会话与推送设备

```sql
-- 管理员账户
CREATE TABLE users (
    id            uuid PRIMARY KEY,
    username      text NOT NULL UNIQUE,
    password_hash text NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);

-- 登录限速（定时任务按 window_start 清理）
CREATE TABLE login_limits (
    bucket       text PRIMARY KEY, -- sha256(source_ip + ':' + lower(username))
    attempts     int  NOT NULL,
    window_start timestamptz NOT NULL
);
CREATE INDEX login_limits_window_idx ON login_limits(window_start);

-- Web 浏览器会话（HttpOnly Cookie + CSRF）
CREATE TABLE web_sessions (
    token_hash text PRIMARY KEY,
    user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    csrf_token text NOT NULL,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX web_sessions_expires_idx ON web_sessions(expires_at);

-- Flutter 双端 App 设备会话（支持 Refresh Token 轮换与单设备踢下线）
CREATE TABLE device_sessions (
    id                 uuid PRIMARY KEY,
    user_id            uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    device_name        text NOT NULL,
    platform           text NOT NULL CHECK (platform IN ('ios', 'android', 'pwa')),
    refresh_token_hash text NOT NULL UNIQUE,
    last_seen_at       timestamptz NOT NULL DEFAULT now(),
    expires_at         timestamptz NOT NULL,
    revoked_at         timestamptz,
    created_at         timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX device_sessions_user_idx ON device_sessions(user_id) WHERE revoked_at IS NULL;

-- APNs / FCM 系统级推送 Token（随 device_session 绑定与注销）
CREATE TABLE device_push_tokens (
    id                uuid PRIMARY KEY,
    device_session_id uuid NOT NULL UNIQUE REFERENCES device_sessions(id) ON DELETE CASCADE,
    user_id           uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    platform          text NOT NULL CHECK (platform IN ('ios', 'android')),
    push_token        text NOT NULL,
    apns_sandbox      boolean NOT NULL DEFAULT false,
    enabled           boolean NOT NULL DEFAULT true,
    updated_at        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX device_push_tokens_active_idx ON device_push_tokens(user_id, platform) WHERE enabled;

-- MCP / 脚本专用 API Token
CREATE TABLE api_tokens (
    id         uuid PRIMARY KEY,
    user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name       text NOT NULL,
    token_hash text NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now(),
    revoked_at timestamptz
);
```

### 3.2 机器资产与“一等公民”在线/离线状态表

```sql
CREATE TABLE machines (
    id               uuid PRIMARY KEY,
    name             text NOT NULL,
    host             text NOT NULL,
    port             int  NOT NULL DEFAULT 22 CHECK (port BETWEEN 1 AND 65535),
    username         text NOT NULL DEFAULT 'root',
    host_key         text NOT NULL,
    group_name       text NOT NULL DEFAULT '',
    tags             text[] NOT NULL DEFAULT '{}',
    is_controller    boolean NOT NULL DEFAULT false,
    bmc_config       jsonb,                      -- {provider, url, username, ca_pem}
    policy           jsonb NOT NULL DEFAULT '{}',-- 强类型 WatchdogPolicy JSON
    agent_token_hash text UNIQUE,                -- sha256(agent_token)，首次部署签发/轮换
    ssh_secret_enc   text,                       -- v1:<base64(nonce|ciphertext)>，AAD = machine_id:ssh
    bmc_secret_enc   text,                       -- 移除 BMC 时必须同步置 NULL
    version          int  NOT NULL DEFAULT 1,    -- 乐观锁，防多端编辑互相覆盖
    created_at       timestamptz NOT NULL DEFAULT now(),
    deleted_at       timestamptz
);

-- 软删除后允许复用机器名
CREATE UNIQUE INDEX machines_name_active_idx
    ON machines(name) WHERE deleted_at IS NULL;

-- 从数据库层彻底杜绝多台 is_controller=true 引发电源任务死锁
CREATE UNIQUE INDEX machines_single_controller_idx
    ON machines((true)) WHERE is_controller AND deleted_at IS NULL;

-- 核心新表：1:1 分离实时连接态、最新成功快照与错误态
CREATE TABLE machine_status (
    machine_id          uuid PRIMARY KEY REFERENCES machines(id) ON DELETE CASCADE,
    -- 连接状态机（由 AgentHub 独占维护）
    online              boolean NOT NULL DEFAULT false,
    last_online_at      timestamptz,
    offline_since       timestamptz,             -- 离线瞬间写入，恢复上线置 NULL
    offline_reason      text,                    -- 'heartbeat_timeout' | 'connection_closed' | 'never_connected'
    last_heartbeat_at   timestamptz,
    -- Agent 运行态
    agent_version       text,
    boot_id             text,
    last_event_seq      bigint NOT NULL DEFAULT 0,
    -- 最新成功快照（离线或采集失败时绝不清空或覆盖！）
    hardware            jsonb,
    system              jsonb,
    mining              jsonb,
    power               jsonb,
    sensors             jsonb,
    system_observed_at  timestamptz,
    mining_observed_at  timestamptz,
    power_observed_at   timestamptz,
    sensors_observed_at timestamptz,
    -- 独立错误栏
    last_error          text,
    last_error_at       timestamptz,
    updated_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX machine_status_online_idx ON machine_status(online, offline_since);
```

### 3.3 币种、钱包与飞行表（已移除遗留 `pools` / `miners` / `package_artifacts`）

```sql
CREATE TABLE coins (
    id       uuid PRIMARY KEY,
    name     text NOT NULL,
    symbol   text NOT NULL UNIQUE CHECK (symbol = upper(symbol) AND length(symbol) BETWEEN 1 AND 24),
    revision int  NOT NULL DEFAULT 1
);

CREATE TABLE wallets (
    id       uuid PRIMARY KEY,
    name     text NOT NULL,
    coin_id  uuid NOT NULL REFERENCES coins(id),
    address  text NOT NULL,
    extra    jsonb NOT NULL DEFAULT '{}',
    revision int  NOT NULL DEFAULT 1
);

CREATE TABLE flight_sheets (
    id         uuid PRIMARY KEY,
    name       text NOT NULL UNIQUE,
    version    int  NOT NULL DEFAULT 1,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE flight_tasks (
    sheet_id   uuid NOT NULL REFERENCES flight_sheets(id) ON DELETE CASCADE,
    instance   text NOT NULL CHECK (instance ~ '^[A-Za-z0-9_-]{1,40}$'),
    ordinal    int  NOT NULL,
    wallet_id  uuid NOT NULL REFERENCES wallets(id),
    miner      jsonb NOT NULL,                   -- {adapter, name, version, url, sha256?, executable?, capabilities?}
    pool_urls  text[] NOT NULL DEFAULT '{}',     -- 有序矿池列表，首项为主池，其余为 Failover 备池
    config     jsonb NOT NULL DEFAULT '{}',      -- {algorithm, wallet_template, password, threads, cpus, api_port, extra_args, user_config, warmup_seconds, verification_seconds}
    PRIMARY KEY (sheet_id, instance)
);
```

### 3.4 作业调度、部署快照与 BIOS 缓存

```sql
CREATE TABLE jobs (
    id               uuid PRIMARY KEY,
    actor_id         uuid NOT NULL REFERENCES users(id),
    actor_name       text NOT NULL,
    kind             text NOT NULL, -- 'bootstrap' | 'upgrade_agent' | 'apply' | 'miner' | 'command' | 'adopt' | 'power' | 'bios_read' | 'bios_write'
    action           jsonb NOT NULL,
    request_hash     text NOT NULL,
    idempotency_key  text NOT NULL,
    status           text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','running','succeeded','failed','unknown','cancelled')),
    concurrency      int  NOT NULL DEFAULT 4 CHECK (concurrency BETWEEN 1 AND 16),
    canary           boolean NOT NULL DEFAULT true,
    cancel_requested boolean NOT NULL DEFAULT false,
    created_at       timestamptz NOT NULL DEFAULT now(),
    finished_at      timestamptz,
    UNIQUE (actor_id, idempotency_key)
);
CREATE INDEX jobs_status_idx  ON jobs(status) WHERE status IN ('queued', 'running');
CREATE INDEX jobs_created_idx ON jobs(created_at DESC);

CREATE TABLE job_targets (
    id               uuid PRIMARY KEY,
    job_id           uuid NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    machine_id       uuid NOT NULL REFERENCES machines(id),
    machine_name     text NOT NULL,
    ordinal          int  NOT NULL,
    operation_id     uuid NOT NULL UNIQUE,
    status           text NOT NULL DEFAULT 'queued'
        CHECK (status IN ('queued','running','reconciling','succeeded','failed','unknown','blocked','cancelled')),
    lease_id         uuid,
    lease_until      timestamptz,
    output           text NOT NULL DEFAULT '',
    output_truncated boolean NOT NULL DEFAULT false,
    result           jsonb,
    error            text,
    started_at       timestamptz,
    finished_at      timestamptz,
    UNIQUE (job_id, machine_id)
);
CREATE INDEX job_targets_queue_idx   ON job_targets(status, ordinal) WHERE status IN ('queued', 'reconciling', 'running');
CREATE INDEX job_targets_machine_idx ON job_targets(machine_id, finished_at DESC);
CREATE INDEX job_targets_lease_idx   ON job_targets(lease_until) WHERE status = 'running';

CREATE TABLE machine_locks (
    machine_id  uuid PRIMARY KEY REFERENCES machines(id),
    target_id   uuid NOT NULL UNIQUE REFERENCES job_targets(id),
    acquired_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE deployment_versions (
    id         uuid PRIMARY KEY,
    job_id     uuid NOT NULL REFERENCES jobs(id),
    machine_id uuid NOT NULL REFERENCES machines(id),
    sheet_id   uuid,
    snapshot   jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (job_id, machine_id)
);
CREATE INDEX deployment_versions_machine_idx ON deployment_versions(machine_id, created_at DESC);

CREATE TABLE bios_snapshots (
    machine_id        uuid PRIMARY KEY REFERENCES machines(id) ON DELETE CASCADE,
    revision          text,
    licenses          text[] NOT NULL DEFAULT '{}',
    settings          jsonb  NOT NULL DEFAULT '[]',
    pending           jsonb  NOT NULL DEFAULT '{}',
    observed_at       timestamptz,
    last_operation_id uuid
);
```

### 3.5 时序指标（强制 UTC 分区）、结构化事件、审计与告警

```sql
CREATE TABLE metrics (
    machine_id  uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    kind        text NOT NULL CHECK (kind IN ('system', 'mining', 'power', 'sensors')),
    observed_at timestamptz NOT NULL,
    data        jsonb NOT NULL
) PARTITION BY RANGE (observed_at);
CREATE INDEX metrics_host_time_idx ON metrics(machine_id, kind, observed_at DESC);

CREATE TABLE metric_minutes (
    machine_id  uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    kind        text NOT NULL CHECK (kind IN ('system', 'mining', 'power', 'sensors')),
    observed_at timestamptz NOT NULL,
    data        jsonb NOT NULL,
    PRIMARY KEY (machine_id, kind, observed_at)
);

CREATE TABLE telemetry_watermarks (
    name       text PRIMARY KEY,
    through_at timestamptz NOT NULL
);

-- 强制 UTC 分区函数：免疫 PG 会话 TimeZone 与夏令时漂移
CREATE OR REPLACE FUNCTION create_metric_partitions_utc() RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    base_day date := (now() AT TIME ZONE 'UTC')::date;
    d        date;
    tab      text;
    lo       timestamptz;
    hi       timestamptz;
BEGIN
    FOR d IN SELECT generate_series(base_day - 7, base_day + 14, interval '1 day')::date LOOP
        tab := 'metrics_' || to_char(d, 'YYYYMMDD');
        lo  := (d::timestamp) AT TIME ZONE 'UTC';
        hi  := ((d + 1)::timestamp) AT TIME ZONE 'UTC';
        IF to_regclass(tab) IS NULL THEN
            EXECUTE format(
                'CREATE TABLE IF NOT EXISTS %I PARTITION OF metrics FOR VALUES FROM (%L) TO (%L)',
                tab, lo, hi
            );
        END IF;
    END LOOP;
END $$;
SELECT create_metric_partitions_utc();

-- 结构化事件表（不再由 Agent 硬编码中文 UI 文案，客户端按 code + params 渲染）
CREATE TABLE machine_events (
    id         uuid PRIMARY KEY,
    machine_id uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    seq        bigint NOT NULL, -- controller 事件可为 0 或负/独立通道；agent 事件严格单调递增
    at         timestamptz NOT NULL,
    level      text NOT NULL CHECK (level IN ('info', 'success', 'warning', 'error')),
    source     text NOT NULL CHECK (source IN ('controller', 'agent', 'job', 'audit')),
    code       text NOT NULL,   -- 如 'machine.offline', 'machine.online', 'miner.faulted', 'gpu.overheat'
    instance   text,
    params     jsonb NOT NULL DEFAULT '{}'
);
CREATE INDEX machine_events_machine_time_idx ON machine_events(machine_id, at DESC);

CREATE TABLE message_clears (
    machine_id uuid PRIMARY KEY REFERENCES machines(id) ON DELETE CASCADE,
    cleared_at timestamptz NOT NULL
);
CREATE TABLE message_dismissals (
    machine_id   uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    message_key  text NOT NULL,
    dismissed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (machine_id, message_key)
);

CREATE TABLE audit_events (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor      text NOT NULL,
    action     text NOT NULL,
    target     text NOT NULL,
    detail     jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_events_time_idx   ON audit_events(created_at DESC);
CREATE INDEX audit_events_target_idx ON audit_events(target, created_at DESC);

-- 告警规则与推送投递审计
CREATE TABLE alert_rules (
    id                   uuid PRIMARY KEY,
    user_id              uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    machine_offline_sec  int  NOT NULL DEFAULT 20,   -- 连续离线多少秒触发弹窗（过滤瞬时抖动）
    notify_online_recover boolean NOT NULL DEFAULT true,
    gpu_temp_limit_c     int  NOT NULL DEFAULT 85,
    miner_fault_enabled  boolean NOT NULL DEFAULT true,
    cooldown_sec         int  NOT NULL DEFAULT 300,  -- 同类告警冷却时间
    quiet_hours_start    text,                       -- 例如 "23:00"
    quiet_hours_end      text,                       -- 例如 "08:00"
    timezone             text NOT NULL DEFAULT 'Asia/Shanghai',
    enabled              boolean NOT NULL DEFAULT true
);

CREATE TABLE alert_deliveries (
    id          uuid PRIMARY KEY,
    user_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    platform    text NOT NULL,
    code        text NOT NULL,
    machine_ids uuid[] NOT NULL,
    payload     jsonb NOT NULL,
    status      text NOT NULL CHECK (status IN ('sent', 'failed', 'suppressed')),
    error       text,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX alert_deliveries_time_idx ON alert_deliveries(created_at DESC);
```

---

## 4. 主控 ⇄ Agent 协议与在线/离线状态机规范

### 4.1 连接与离线状态机

```mermaid
stateDiagram-v2
    [*] --> NeverConnected: 创建机器
    NeverConnected --> Online: Agent 首次 WSS 握手 (Hello)
    Online --> GracePeriod: TCP/WS 断开（如网络闪断或 Agent 自升级重启）
    Online --> Offline: 超过 15s 未收到心跳/任意帧（静默死连接）
    GracePeriod --> Online: 5s 内重连成功（不产生离线误报）
    GracePeriod --> Offline: 5s 宽限到期仍未重连
    Offline --> Online: Agent 重连 (Hello)
```

**状态迁移严格规则：**

1. **认证与传输安全**：
   - Agent 主动拨号 `WSS /api/v1/agent/connect`，HTTP 头携带 `Authorization: Bearer <agent_token>`（每机独立随机 256-bit Token，服务端仅存 SHA-256）。
   - 支持配置主控 CA 证书，或首次安装时写入主控 TLS 证书 SHA-256 指纹进行 Pinning。
   - **断线重连退避**：指数退避 `1s -> 2s -> 4s -> ... -> 30s`（叠加 ±20% 抖动）。
2. **进入 `Offline`（由 `AgentHub` 当秒执行，单一事务落库）**：
   - 更新 `machine_status`：`online = false`、`offline_since = last_heartbeat_at`（或断连时刻）、`offline_reason = 'heartbeat_timeout' | 'connection_closed'`；**绝不修改** `hardware`、`system`、`mining`、`power`、`sensors` 及其 `*_observed_at`。
   - 写入 `machine_events`：`source = 'controller'`, `code = 'machine.offline'`, `level = 'error'`, `params = {"reason": ..., "last_online_at": ...}`。
   - 向 `stream`（SSE）广播 `machine.status` 变更事件。
   - 将事件送入 `notify` 告警聚合器（进入防抖延迟队列）。
3. **恢复 `Online`**：
   - 计算 `offline_duration_sec = int64(now.Sub(prev.OfflineSince).Seconds())`。
   - 更新 `machine_status`：`online = true`、`offline_since = NULL`、`offline_reason = NULL`、`last_online_at = now`、`last_heartbeat_at = now`、`agent_version`、`boot_id`。
   - 若此前处于 `Offline`，写入 `machine_events`：`source = 'controller'`, `code = 'machine.online'`, `level = 'success'`, `params = {"offline_duration_sec": ..., "rebooted": prev.BootID != hello.BootID}`。
   - 广播 SSE 事件并通知 `notify`（若之前发过离线弹窗则发送“已恢复上线，共离线 X 分 Y 秒”）。
4. **单调时钟时间校准**：
   - Agent 的每条遥测和事件均携带 `boot_id` 与相对采样年龄 `sample_age_ms`（由 Go 内置单调时钟 `time.Since(sampledAt)` 计算）。
   - 主控落库时间 `observed_at = serverNow - time.Duration(sampleAgeMs)*time.Millisecond`，**彻底免疫矿机 CMOS/NTP 时钟漂移**。

### 4.2 共享协议结构体（`pkg/protocol`）

> 铁律：所有可缺失的数值读数一律使用 `*float64` / `*int64` / `*bool`，严格区分 `0`（真实读数为零）与 `nil`（JSON `null`，未采集/不支持）。

```go
package protocol

import "encoding/json"

const ProtocolVersion = 1

type MsgType string

const (
    // Agent -> Server
    MsgHello      MsgType = "hello"
    MsgHeartbeat  MsgType = "heartbeat"
    MsgTelemetry  MsgType = "telemetry"
    MsgEvents     MsgType = "events"
    MsgOpProgress MsgType = "op.progress"
    MsgOpResult   MsgType = "op.result"
    MsgLogChunk   MsgType = "log.chunk"
    MsgTermOut    MsgType = "term.out"

    // Server -> Agent
    MsgHelloAck   MsgType = "hello.ack"
    MsgOpDispatch MsgType = "op.dispatch"
    MsgOpCancel   MsgType = "op.cancel"
    MsgPolicySync MsgType = "policy.sync"
    MsgLogStart   MsgType = "log.start"
    MsgLogStop    MsgType = "log.stop"
    MsgTermOpen   MsgType = "term.open"
    MsgTermIn     MsgType = "term.in"
    MsgTermResize MsgType = "term.resize"
    MsgTermClose  MsgType = "term.close"
)

type Envelope struct {
    Version int             `json:"v"`
    Type    MsgType         `json:"t"`
    ID      string          `json:"id,omitempty"` // 请求/流关联 ID
    Payload json.RawMessage `json:"p,omitempty"`
}

type HelloPayload struct {
    AgentVersion string          `json:"agent_version"`
    BootID       string          `json:"boot_id"`
    UptimeSec    float64         `json:"uptime_sec"`
    PolicyDigest string          `json:"policy_digest"`
    Hardware     *HardwareInfo   `json:"hardware,omitempty"`
    Instances    []InstanceState `json:"instances,omitempty"`
}

type HelloAckPayload struct {
    ServerTimeMS int64 `json:"server_time_ms"`
    LastEventSeq int64 `json:"last_event_seq"` // Agent 从此游标之后补发离线期间落盘的事件
}

type HeartbeatPayload struct {
    UptimeSec float64 `json:"uptime_sec"`
}

type TelemetryPayload struct {
    BootID      string                 `json:"boot_id"`
    SampleAgeMS int64                  `json:"sample_age_ms"`
    System      SystemMetrics          `json:"system"`
    Mining      []MinerInstanceMetrics `json:"mining"`
}

type SystemMetrics struct {
    UptimeSec    *float64        `json:"uptime_sec,omitempty"`
    CPUPct       *float64        `json:"cpu_pct,omitempty"`
    CPUTempC     *float64        `json:"cpu_temp_c,omitempty"`
    CPUPowerW    *float64        `json:"cpu_power_w,omitempty"`
    CPUPackages  []PackagePower  `json:"cpu_packages,omitempty"`
    Load         []float64       `json:"load,omitempty"`
    MemoryTotalB *uint64         `json:"memory_total_b,omitempty"`
    MemoryUsedB  *uint64         `json:"memory_used_b,omitempty"`
    LogicalCPUs  int             `json:"logical_cpus"`
    Addresses    []string        `json:"addresses,omitempty"`
    GPUDrivers   map[string]string `json:"gpu_drivers,omitempty"`
    GPUs         []GPUMetrics    `json:"gpus,omitempty"`
}

type PackagePower struct {
    Index  int      `json:"index"`
    PowerW *float64 `json:"power_w,omitempty"`
}

type GPUMetrics struct {
    ID          string   `json:"id"`
    Bus         *int     `json:"bus,omitempty"`
    Vendor      string   `json:"vendor,omitempty"`
    Model       string   `json:"model,omitempty"`
    TempC       *float64 `json:"temp_c,omitempty"`
    MemTempC    *float64 `json:"mem_temp_c,omitempty"`
    FanPct      *float64 `json:"fan_pct,omitempty"`
    PowerW      *float64 `json:"power_w,omitempty"`
    PowerLimitW *float64 `json:"power_limit_w,omitempty"`
    UtilPct     *float64 `json:"util_pct,omitempty"`
    CoreMHz     *int     `json:"core_mhz,omitempty"`
    MemMHz      *int     `json:"mem_mhz,omitempty"`
    CoreMV      *int     `json:"core_mv,omitempty"`
    VRAMMB      *int     `json:"vram_mb,omitempty"`
}

type MinerInstanceMetrics struct {
    Instance       string       `json:"instance"`
    BootID         string       `json:"boot_id"`
    SampleAgeMS    int64        `json:"sample_age_ms"`
    Desired        string       `json:"desired"` // "running" | "stopped"
    Phase          string       `json:"phase"`   // "stopped"|"starting"|"running"|"stopping"|"switching"|"faulted"
    ProcessAlive   bool         `json:"process_alive"`
    SheetID        string       `json:"sheet_id,omitempty"`
    SheetName      string       `json:"sheet_name,omitempty"`
    MinerName      string       `json:"miner_name,omitempty"`
    PackageVersion string       `json:"package_version,omitempty"`
    ConfiguredCoin string       `json:"configured_coin,omitempty"`
    ConfiguredAlgo string       `json:"configured_algo,omitempty"`
    Pool           string       `json:"pool,omitempty"`
    Stats          *MinerStats  `json:"stats,omitempty"`
    Error          string       `json:"error,omitempty"`
}

type MinerStats struct {
    Version    string       `json:"version,omitempty"`
    Coin       string       `json:"coin,omitempty"`
    Algorithm  string       `json:"algorithm,omitempty"`
    Device     string       `json:"device,omitempty"` // "cpu" | "gpu"
    HashrateHS *float64     `json:"hashrate_hs,omitempty"`
    GPUHS      []GPURate    `json:"gpu_hs,omitempty"`
    Accepted   *int64       `json:"accepted,omitempty"`
    Rejected   *int64       `json:"rejected,omitempty"`
    Connected  *bool        `json:"connected,omitempty"`
    UptimeSec  *float64     `json:"uptime_sec,omitempty"`
}

type GPURate struct {
    Bus *int    `json:"bus,omitempty"`
    HS  float64 `json:"hs"`
}

type EventRecord struct {
    ID       string         `json:"id"`
    Seq      int64          `json:"seq"` // Agent 持久化单调递增计数器（绝不用墙钟 time_ns）
    BootID   string         `json:"boot_id"`
    AgeMS    int64          `json:"age_ms"`
    Level    string         `json:"level"`
    Code     string         `json:"code"`
    Instance string         `json:"instance,omitempty"`
    Params   map[string]any `json:"params,omitempty"`
}

type OpDispatch struct {
    OperationID string          `json:"operation_id"`
    Kind        string          `json:"kind"` // "apply"|"miner"|"command"|"adopt"|"upgrade_agent"
    Payload     json.RawMessage `json:"payload"`
}

type OpResult struct {
    OperationID string          `json:"operation_id"`
    Status      string          `json:"status"` // "succeeded"|"failed"|"cancelled"|"unknown"
    Output      string          `json:"output"`
    Truncated   bool            `json:"truncated"`
    Result      json.RawMessage `json:"result,omitempty"`
    Error       string          `json:"error,omitempty"`
}
```

### 4.3 Agent 零中断自升级流程

1. 主控编译产物托管于 `/downloads/agent/oasis-agent-linux-{amd64,arm64}`，附带 SHA-256。
2. 管理员发起 `upgrade_agent` 作业 → Agent 下载新二进制至 `/opt/oasis/bin/oasis-agent.next` 并校验 SHA-256。
3. 原子 `os.Rename` 覆盖 `/opt/oasis/bin/oasis-agent`，向主控返回 `op.result = succeeded`。
4. Agent 触发自身优雅退出（`KillMode=process`，**挖矿子进程保持运行不断流**）→ systemd 1 秒内拉起新版 Agent。
5. 新版 Agent 启动后通过本地状态文件重连并接管存活矿工进程，5 秒宽限期内重连主控，**无离线误报、无算力跌落**。

---

## 5. Go Agent 矿机端详细设计

### 5.1 矿机文件系统与单一 Systemd 单元

```text
/opt/oasis/bin/oasis-agent            # 单二进制（CGO_ENABLED=0，零 python/screen/curl 依赖）
/etc/oasis/agent.json                 # 权限 0600：{server_url, agent_token, tls_pin_sha256, machine_id}
/run/oasis/agent.sock                 # 本地 Unix Socket（oasis-agent attach <inst> 使用）
/var/lib/oasis/
├── event_seq                         # 持久化单调递增事件序号（fsync）
├── events.jsonl                      # 离线事件缓冲队列（上限 5 MiB 滚动）
├── cache/                            # 安装包缓存 {sha256}.tar + url-index.json
├── instances/<name>/
│   ├── state.json                    # 原子 fsync 状态文件
│   ├── versions/<ver>/               # 已解压包（不含临时 unpack/）
│   └── logs/                         # 16 MiB 滚动日志（current.log / prev.log）
└── operations/<op_id>/               # 幂等操作记录（30 天后瘦身保留摘要）
```

**废除 v1 脆弱的双单元（`rigdeck-restore` + `rigdeck-watchdog`）**，统一为单个 `oasis-agent.service`：

```ini
[Unit]
Description=Oasis Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=/opt/oasis/bin/oasis-agent run
Restart=always
RestartSec=2
KillMode=process
OOMScoreAdjust=-500

[Install]
WantedBy=multi-user.target
```

启动时执行崩溃安全恢复（**逐实例 `recover`/隔离错误**，单实例异常绝不影响其他实例）：
1. 读取并清理所有遗留 `.part` 下载临时文件；
2. 对处于 `Switching` 状态的实例执行幂等回滚或确认；
3. 对 `Desired == running && Phase != faulted` 且当前未存活的实例启动矿工；
4. 若检测到矿工仍在运行（例如刚完成 Agent 自升级），直接按 `pid + start_time` 校验归属并接管监控。

### 5.2 显式实例状态机

```mermaid
stateDiagram-v2
    [*] --> Stopped
    Stopped --> Starting: start / apply / boot recover
    Starting --> Running: 进程启动成功
    Starting --> Faulted: 启动异常且耗尽重试预算
    Running --> Stopping: stop（持久化 Desired=stopped）
    Running --> Switching: apply 切换版本
    Running --> Faulted: 连续崩溃耗尽重试预算 / 看门狗超限
    Stopping --> Stopped: 进程组彻底退出
    Switching --> Running: 新版本验证通过
    Switching --> Stopped: 切换失败且无旧版本（必须清空 switching）
    Switching --> Running: 切换失败自动回滚旧版本（必须清空 switching）
    Faulted --> Starting: 人工 start / restart
```

> **防 v1 陷阱规则**：
> - `restart` **不再**把 `maintenance=true` 持久化到磁盘导致崩溃后永久失联；改由内存态操作互斥锁（`per-instance mutex`）控制，进程若在重启途中被杀，开机恢复会自动按 `Desired=running` 拉起。
> - 回滚无论成功与否、无论新旧实例，**统一经过状态机函数清空 `switching`、`supervisor_start`、`child_start`**，严禁绕过锁直写 `state.json`。

### 5.3 原生 PTY 托管与零孤儿进程组管理

- 使用 `creack/pty` 启动矿工并设置 `cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}`，彻底摆脱 GNU `screen` 的退出竞态与未授权会话报错。
- **停止流程**（严格同步等待）：
  1. 持久化 `Desired` 目标与 `Phase = Stopping`；
  2. 向 PTY 写入 `Ctrl+C (0x03)` 并向 `-pgid` 发 `SIGINT`；
  3. 最多等待 10s；超时发 `syscall.Kill(-pgid, syscall.SIGTERM)` 等待 5s；再超时发 `syscall.Kill(-pgid, syscall.SIGKILL)` 并确认进程组清空（可选挂载 cgroup v2 子树彻底兜底）；
  4. 忽略 `syscall.ESRCH`，确认退出后再写 `Phase = Stopped`。
- **日志管理**（根治 v1 每 10s 8 MiB `truncate` 狂写）：
  - PTY 输出由 Agent 统一读取，同时写入 **256 KiB 内存 Ring Buffer**（支持秒级查看/推流）和 **O_APPEND 滚动文件**（达 16 MiB 轮转为 `prev.log` 并重开新文件）。
  - 矿机本地通过 `sudo oasis-agent attach <instance>` 连接 `/run/oasis/agent.sock` 直通实时 PTY。

### 5.4 纯 Go 安装包下载器

- 内置 `x509` 系统根证书 + 兜底内置根证书（不依赖目标机 `ca-certificates`）。
- 支持 `context.Context` 秒级取消（哪怕正在下载 512 MiB 安装包也能瞬间中断）。
- 下载前调用 `syscall.Statfs` 校验剩余磁盘空间（至少预留包体积 3 倍或 ≥1 GiB）。
- 写入 `.download.<uuid>.part`，流式计算 SHA-256，校验通过后 `fsync` + `os.Rename` 至 `cache/<sha256>.tar`。
- 命中缓存时调用 `os.Chtimes` 更新 `mtime`，防止刚命中的包被并发 GC 删掉。
- 未固定 SHA-256 的 URL 支持 `ETag` / `If-Modified-Since` 协商，避免 `/releases/latest/` 永久陈旧。
- 解压完毕后**立即删除临时 `unpack/` 目录**，杜绝 v1 每个版本占用 2 倍磁盘。
- Tar 解包严格防 Zip Slip（拒绝 `..`、绝对路径、符号链接/设备节点），目录权限强制 `| 0o700`。

### 5.5 矿工适配器与统计归一化（全部支持多矿池 Failover）

| 适配器 | 命令行 / 多矿池 Failover | 统计来源与解析防错要点 |
|---|---|---|
| `xmrig` | 依次追加多组 `--url <u_i> --user <wal> --pass <pw>` + `--http-enabled --http-host=127.0.0.1 --http-port=<port>` | HTTP `GET /2/summary`；使用强类型 struct + 指针字段防 `null` 崩溃 |
| `srbminer` | 支持多矿池（`--pool <u1>!<u2>...` 或对应多池参数）+ `--api-enable --api-port <port> --disable-gpu` | HTTP `GET /`；嵌套指针防 `shares: null` / `pool: null` |
| `cpuminer-opt` | 保留全部备用池参数（或主池 + 校验）+ `--api-bind=127.0.0.1:<port>` | TCP `summary`：设 deadline + `io.LimitReader(64KiB)` **读至 EOF**（避免单次 `recv` 截断）；严格 `strconv.ParseFloat/ParseInt` 转数值 |
| `hive-custom` | 通过轻量辅助子命令进入独立 Linux Mount Namespace（`CLONE_NEWNS`），绑定实例私有 `/hive` 与 `/var/log/miner` | **禁止**强制 `set -e`；`h-stats.sh` 在独立子 shell 中执行（防止第三方脚本 `exit 0` 中断采集）；编码前过滤 `NaN` / `Inf` 为 `null` |

- **模板变量展开**：使用**单遍扫描器**替换 `%WAL%`、`%WORKER_NAME%`、`%COIN%`、`%URL%`、`%POOL%`、`%URL_HOST%`、`%URL_PORT%`（防止值中含占位符被二次展开），使用 `net/url` + `net.SplitHostPort` 正确解析 IPv6 与带路径 URL。
- **端口与 `hive-custom` 冲突检查**：基于**目标部署集合**计算冲突，而不是检查即将被停止的旧实例，彻底修复切换不同名实例时报错端口占用的 Bug。

### 5.6 单调时钟 Watchdog、非阻塞 GC 与系统采集

- **Watchdog**：`warmup`、`bad_since`、`cooldown`、`restart_window`、`host_reboot_cooldown` 全部基于 Go `time.Time`（内置单调时钟）。每次启动实例必须重置 `bad_since`；`allow_host_reboot` 同时覆盖 `stats_invalid` / `pool_disconnected` / `low_hashrate` 以及**反复崩溃进入 `Faulted` 的情况**。
- **非阻塞 GC**：每小时清理一次，跳过当前版本、上一回退版本以及**内存锁中正在执行的 `apply` 引用的包**；永远不再被遗留的非终态 `command`/`reboot` 操作永久锁死。同时清理过期 `.part` 文件与 >30 天操作大输出。
- **系统采集容错**：
  - `/proc/stat` 采样记录 `boot_id`，跨重启重置基线，CPU% 严格 clamp 到 `[0, 100]`。
  - 缓存文件读取遇到 `JSONDecodeError` / 0 字节文件直接忽略重建，永不瘫痪采集。
  - `nvidia-smi` / `amdgpu` sysfs 使用 `*float64` 解析，保留合法的 `0.0°C` / `0.0W`；单块 GPU 读取失败不影响其他 GPU。

---

## 6. 主控核心服务、API 契约与安全设计

### 6.1 核心 REST / SSE / WS 端点清单（OpenAPI 3.1 单一真相源）

| 分组 | 方法与路径 | 说明 |
|---|---|---|
| **鉴权（Web）** | `POST /api/v1/auth/login` · `POST /api/v1/auth/logout` · `GET /api/v1/auth/me` | `HttpOnly; SameSite=Strict` Cookie + `X-CSRF-Token` |
| **鉴权（App）** | `POST /api/v1/auth/device/login` · `POST /api/v1/auth/device/refresh` · `GET /api/v1/auth/devices` · `DELETE /api/v1/auth/devices/{id}` · `PUT /api/v1/auth/devices/current/push-token` | 15m Access Token + 30d 轮换 Refresh Token，支持单设备踢下线与绑定 APNs/FCM Token |
| **API Token** | `GET /api/v1/tokens` · `POST /api/v1/tokens` · `DELETE /api/v1/tokens/{id}` | MCP / 脚本用，不存在 ID 返回 404 不写虚假审计 |
| **机器与装机** | `GET/POST /api/v1/machines` · `PUT/DELETE /api/v1/machines/{id}` · `POST /api/v1/machines/batch` · `POST /api/v1/machines/{id}/test` · `POST /api/v1/ssh/host-keys` | `PUT` 严格 `WHERE id=$1 AND version=$2`（不复活已删记录）；删除有在途任务返回 409 |
| **遥测与实时流** | `GET /api/v1/telemetry` · `GET /api/v1/machines/{id}/history` · `GET /api/v1/stream` (SSE) | 响应均包含 `machine_status`（`online`, `offline_since`, `last_online_at`）及 `sensor_count`；`X-Oasis-Time` 响应头校时 |
| **消息与日志** | `GET /api/v1/machines/{id}/messages` · `POST /api/v1/machines/{id}/messages/dismiss` · `GET /api/v1/machines/{id}/instances/{inst}/log` | 支持 `unread=true` 与结构化 `code + params` |
| **终端** | `GET /api/v1/machines/{id}/terminal` (WebSocket) | **优先走 AgentHub 复用长连接**，急救模式可选 `?mode=ssh`；使用首帧鉴权或短效 Ticket，**禁止在 URL 查询参数传 CSRF** |
| **币种/钱包/飞行表** | `GET/POST /api/v1/coins` · `GET/POST /api/v1/wallets` · `PUT/DELETE .../{id}` · `GET/POST /api/v1/flight-sheets` · `PUT/DELETE /api/v1/flight-sheets/{id}` · `GET /api/v1/adapters` | 彻底移除废弃的 `POST /api/v1/packages` 与 `pools`/`miners` 目录接口；保存飞行表无论有无绑定机器均执行完整编译校验 |
| **作业调度** | `GET/POST /api/v1/jobs` · `GET /api/v1/jobs/{id}` · `POST /api/v1/jobs/{id}/cancel` (202) · `POST /api/v1/job-targets/{id}/resolve` (204) | 严格匹配 OpenAPI 状态码；支持一次入队 ≥256 台（自动分块或放宽至 512） |
| **BMC 与 BIOS** | `GET /api/v1/machines/{id}/bmc/{kind}` · `GET /api/v1/machines/{id}/bios` | 电源动作与 BIOS 读写一律走异步 Job |
| **告警与审计** | `GET/PUT /api/v1/alerts/rules` · `GET /api/v1/alerts/deliveries` · `POST /api/v1/alerts/test` · `GET /api/v1/audit` | 支持一键发送测试推送验证 APNs/FCM 链路 |
| **Agent 接入** | `GET /api/v1/agent/connect` (WSS) · `GET /downloads/agent/{file}` | 供矿机 Agent 拨号与自升级拉取 |
| **MCP** | `POST /mcp` (Streamable HTTP) | Bearer Token 鉴权，内部错误脱敏记录日志 |

### 6.2 关键子系统工程规范

1. **作业调度引擎（`internal/jobs`）**：
   - 使用 `UNNEST` 批量插入 `job_targets` 与 `deployment_versions`；取消全局单一 advisory lock，仅在抢占瞬间使用 `FOR UPDATE SKIP LOCKED` + `machine_locks` 唯一约束。
   - **独立 Lease Reaper Goroutine**：每 5 秒扫描过期租约，绝不被 worker 满载饿死。
   - **优雅停机**：收到 `SIGTERM` 后停止领取新任务，等待在途任务完成数据库结果落库（默认宽限 20 秒），严禁粗暴 `abort`。
   - **灰度恢复闭环**：`ordinal=0` 处于 `unknown` 后若经人工/自动对账变为 `succeeded`，自动将因灰度暂停的 `blocked` 目标恢复为 `queued` 继续执行。
   - **取消闭环**：每目标仅发送一次 `op.cancel`（`cancelSent` 标志），取消网络错误仅记日志不覆写目标状态为 `unknown`。
2. **SSH 引导与应急执行器（`internal/fleet`）**：
   - 连接池按 `machine_id + host + port + user + host_key + cred_hash` 实施 **single-flight** 建连。
   - `connect` / `open_session` / `exec` / `data` / `eof` / `wait` 全链路绑定 `context.WithTimeout`；任意通道失败立即驱逐并关闭旧连接。
   - 统一 sudo 执行封装（消灭 v1 三处重复实现）：废弃易被 Ubuntu 15m 时间戳误导的 5 分钟 `sudo_modes` 缓存；校验 `sudo_password` 不含 `\r`/`\n`；支持显式清空已存密码。
3. **BMC & 纯 Go SUM BIOS（`internal/bmc`）**：
   - **Redfish**：使用 `errgroup` 限制单机并发 ≤ 4，整次采集总超时 30s，单个传感器 404 容错跳过，TLS `http.Client` 使用有界 LRU 缓存（区分 `nil` 与自定义 CA）。摘要返回 `sensor_count` 解决 v1 `/bmc` 显示 `0 项` Bug。
   - **IPMI**：严格校验 host/username 不以 `-` 开头，仅采纳 `> 0 Watts` 的 DCMI 瞬时功耗读数。
   - **SUM BIOS**：使用纯 Go `encoding/xml` 解析与生成最小变更 XML；**先**解析 `QueryProductKey` 许可证（`SFT-OOB-LIC` / `SFT-DCMS-SINGLE`），**再**对日志/输出做密码脱敏（且空密码跳过 replace）；`rollback.xml` 支持保留厂商原始十六进制/越界默认值；定时清理 >30 天操作目录。
4. **安全基线**：
   - 登录用户不存在时仍执行一次虚拟 Argon2id 哈希，消除用户名枚举时序差。
   - 加密凭据格式 `v1:<base64(nonce|ciphertext)>`，绑定 `AAD = machine_id + ":" + column`。
   - MCP `flight_sheet_save` 工具描述明确写明：**“若飞行表已绑定运行中矿机，保存会自动触发灰度下发与矿工重启。”**

---

## 7. 告警聚合与 iOS APNs / Android FCM 系统级推送设计

### 7.1 防推送风暴管线

```mermaid
flowchart LR
    Src["事件源: machine.offline / machine.online / miner.faulted / gpu.overheat"]
    Deb["防抖延迟器\n(离线默认等待 20s，期间恢复即取消)"]
    Agg["批量聚合窗口\n(8s 滑窗按 user + code + group 合并)"]
    Filt["规则过滤\n(冷却期 / 免打扰时段 / 前台抑制)"]
    APNs["APNs HTTP/2\n(.p8 ES256 JWT)"]
    FCM["FCM HTTP v1\n(OAuth2 + 可选代理)"]
    DB[("alert_deliveries")]

    Src --> Deb --> Agg --> Filt
    Filt --> APNs --> DB
    Filt --> FCM --> DB
```

**聚合示例**：
- 单台离线：`矿机 rig-01 已离线` — `最后在线 19:28 · 断联超过 20 秒，点击查看详情`
- 整条电闸跳闸（48 台同时离线）：合并为 1 条 `批量离线告警：A区 共 48 台矿机离线` — `包含 rig-01、rig-02 等 48 台，点击查看离线列表`
- 恢复上线：`矿机 rig-01 已恢复上线` — `本次共离线 12 分 34 秒`

### 7.2 双通道配置与国内网络兜底

- **iOS APNs**：环境变量配置 `APNS_KEY_ID`、`APNS_TEAM_ID`、`APNS_BUNDLE_ID`、`APNS_PRIVATE_KEY_PATH`（`.p8`）。请求头 `apns-push-type: alert`，载荷 `interruption-level: "time-sensitive"`（高危离线可穿透专注模式）。
- **Android FCM**：配置 `FCM_PROJECT_ID`、`FCM_CREDENTIALS_FILE`（Service Account JSON），使用高优先级 `android.priority: "HIGH"` 保证息屏即时唤醒。
- **代理与中继预留**：原生读取 `OASIS_PUSH_PROXY`（支持 `http://` / `https://` / `socks5://`），解决国内矿场无法直连 Google FCM 的问题；同时抽象 `PushSender` 接口，未来上架商店时可零改动接入无状态 Push Relay。

### 7.3 推送载荷格式（供 Flutter 深链跳转）

```json
{
  "type": "machine_offline",
  "count": 1,
  "machine_id": "550e8400-e29b-41d4-a716-446655440000",
  "group": "A区",
  "offline_since": "2026-12-22T11:28:15Z",
  "route": "/machines/550e8400-e29b-41d4-a716-446655440000"
}
```
> 批量告警时 `count > 1` 且 `route` 指向 `/fleet?filter=offline&group=A区`。

---

## 8. Flutter 双端 App 与 Web 控制台架构规范

### 8.1 Flutter 双端 App（`apps/mobile/`）

```text
apps/mobile/lib/
├── core/
│   ├── cert_pinning/    # 自签名证书 SHA-256 指纹首次确认并固定（TOFU）
│   ├── clock/           # serverClockProvider（1s 单调 Tick，由 X-Oasis-Time 校准）
│   ├── network/         # Dio 客户端 + QueuedInterceptorsWrapper 无感刷新 Access Token + SSE 客户端
│   ├── push/            # firebase_messaging + flutter_local_notifications + 深链分发
│   └── storage/         # flutter_secure_storage（多服务器列表与 Refresh Token）
├── api/generated/       # 从主控 OpenAPI 3.1 自动生成的强类型 Dart SDK
├── features/
│   ├── servers/         # 多矿场/多主控切换、TLS 指纹确认、登录页
│   ├── fleet/           # 总览 KPI、离线/告警筛选、卡片实时跳动“已离线 Xm Xs”
│   ├── machine/         # 详情、GPU 温度方块、最后硬件快照、矿工启停、飞行表切换、BMC 电源
│   ├── logs_terminal/   # 只读日志 + xterm.dart 交互终端（底部带 ESC/TAB/CTRL/方向键快捷栏）
│   └── alerts/          # 告警规则配置（离线阈值/免打扰/测试推送）、推送历史
└── main.dart            # GoRouter + ProviderScope + 全局 ErrorWidget
```

**关键移动端交互原则**：
1. **前台实时流、后台系统推**：App 在前台时维持 `/api/v1/stream` SSE 更新，抑制重复本地弹窗；切后台或进程被杀由 APNs/FCM 接管，点击通知按 `payload.route` 深链直达。
2. **离线时长永不冻结**：所有卡片与详情页统一订阅 `serverClockProvider` 计算 `now - offlineSince`，不依赖重新请求 API 刷新秒数。
3. **无并发刷新风暴**：`Dio` 使用 `QueuedInterceptorsWrapper`，多个请求同时遇到 `401` 时仅触发一次 `/auth/device/refresh`，其余排队等待新 Token 后自动重放。

### 8.2 Web 控制台（`apps/web/`）重构要点

从 v1 迁移 Web UI 时，重点根治以下已知问题：
- 新建 `features/fleet/model.ts` 作为唯一遥测派生层（统一在线判定、GPU 算力映射、温度分级阈值、时长格式化），彻底删除模块级 `rowCache`。
- 引入 `useNow(1000)` 驱动新鲜度与离线计时，结合 SSE `/api/v1/stream` 消除全量双重 10 秒轮询。
- 用 `crypto.randomUUID?.() ?? fallbackUuid()` 兼容局域网 `http://192.168.x.x` 非安全上下文；根节点包裹 `ErrorBoundary`。
- `Chart` 组件拆分“初始化 ECharts + ResizeObserver（仅挂载一次）”与“增量 `setOption`（数据变更时）”，消除 10 秒重建闪烁。
- 废弃全局 `invalidateQueries()`，全部改为精准 `queryKey` 失效；修复 `MinerDialog` 漏读 `extra_text`、列表筛选不清理 `selected` 与越界 `page`、`SettingsPage` 令牌防双击。
- `styles.css` 按功能模块拆分，清理死样式与 `:root` / `!important` 特异性 hack。

---

## 9. v1 历史 Bug 防复发核对清单

| 分类 | v1 缺陷 | v2 根治保障 |
|---|---|---|
| 离线/遥测 | [ ] SSH 失败每 10s 覆写 `latest_observations` 抹掉离线时间与硬件 | 独立 `machine_status` 表，离线只改连接态，不覆写快照 |
| 离线/遥测 | [ ] 仅矿机重连后才能从事件反推离线时长 | `AgentHub` 断连 5s / 心跳超时 15s 当秒写 `offline_since` 与事件 |
| 离线/遥测 | [ ] `rowCache` + 无时钟 tick 导致在线状态与 `ago()` 冻结 | SSE 推送 + 全局 `1s` 时钟驱动时长计算 |
| 离线/遥测 | [ ] `/bmc` 因 `summary=true` 过滤非瓦特传感器显示 `0 项` | `machine_status` / summary 显式携带 `sensor_count` |
| 离线/遥测 | [ ] `runtime_version` 被 SQL `metric_values()` 误删 | 独立列 `machine_status.agent_version` |
| 后端/DB | [ ] 双 `is_controller=true` 导致电源任务永久死锁 | DB 唯一部分索引 `machines_single_controller_idx` |
| 后端/DB | [ ] `PUT` upsert 复活已删飞行表并导致幂等键永久 409 | 严格 `UPDATE ... WHERE id=$1 AND version=$2` |
| 后端/DB | [ ] 软删除机器名永久占用、移除 BMC 残留 `bmc_secret` | 部分唯一索引 `WHERE deleted_at IS NULL` + 显式置 `NULL` |
| 后端/DB | [ ] `import_package` SSRF 漏洞与遗留包上传死代码 | 彻底删除主控包下载/上传接口，统一矿机自下载 |
| 后端/DB | [ ] `SshExecutor` 不驱逐死连接、`exec/data/eof` 无超时 | single-flight 连接池 + 全链路 `context` 超时 + 失败即驱逐 |
| 后端/DB | [ ] WS 终端 `timeout` drop `JoinHandle` 泄漏、DB 抖动踢全员 | `context` 取消 + `errgroup` 等待退出；仅 `401` 断开终端 |
| 后端/DB | [ ] worker 满载饿死 `expire_leases`、停机强杀在途任务 | 独立 Lease Reaper + `SIGTERM` 优雅排空 |
| 后端/DB | [ ] `finish_with_retry` 失败覆写为 `unknown` 锁机 | 保留原终态重试策略，不以空 `unknown` 覆盖已知结果 |
| 后端/DB | [ ] 取消任务每 2s 狂发 SSH、下载阶段无法取消 | `cancelSent` 防重 + AgentHub `context` 中断下载 |
| 后端/DB | [ ] `sudo_modes` 5 分钟缓存冲突、`sudo_password` 校验绕过 | 统一 sudo 层、去除假阳性缓存、校验换行符并支持清空 |
| 后端/DB | [ ] 灰度目标 0 对账成功后其余 `blocked` 永不解除 | 对账转 `succeeded` 时自动将 `blocked` 恢复为 `queued` |
| 后端/DB | [ ] 批量添加 >128 台 `bootstrap` 必败 | `jobs` 单次支持 ≥256 台（自动分块或上限 512） |
| 后端/DB | [ ] 分区使用会话时区而非 UTC、`jobs` 缺索引 | `AT TIME ZONE 'UTC'` 分区 + `jobs_status_idx`/`created_idx` |
| 后端/DB | [ ] `adapters` 丢弃备用矿池、IPv6 URL 解析错误、多遍展开 | 多矿池完整传递 + `net.SplitHostPort` + 单遍模板展开 |
| 后端/DB | [ ] MCP `flight_sheet_save` 错误描述、OpenAPI 202/204 写反 | Huma v2 自动生成 OpenAPI；修正 MCP 工具描述与错误脱敏 |
| Agent | [ ] 非终态 `command`/`reboot` 永久锁死 GC | GC 仅跳过内存锁活跃引用的包，清理 `.part` |
| Agent | [ ] 非 `fsync` 缓存断电变 0 字节永久崩溃遥测 | 读取损坏自动重建 + 原子 `fsync` 状态文件 |
| Agent | [ ] `screen` 退出竞态与 `h-run.sh` 孤儿进程 | 原生 `creack/pty` + `Setpgid` + 进程组彻底回收 |
| Agent | [ ] `restart()` 崩溃永久卡死 `maintenance=True` | 移除磁盘 `maintenance` 陷阱，改用内存互斥锁 |
| Agent | [ ] `rigdeck-restore` 缺 `KillMode=process` 连坐杀矿工 | 合并为单服务 `oasis-agent.service`，`KillMode=process` + 逐实例容错 |
| Agent | [ ] 回滚不清空 `switching`、不加锁写状态 | 统一状态机方法加锁转移并清空临时字段 |
| Agent | [ ] 替换不同名实例时端口与 `hive-custom` 冲突 | 按目标部署集合校验端口与冲突 |
| Agent | [ ] `prepare()` 遗留 `unpack/` 导致 2 倍磁盘占用 | 解压完立即删除 `unpack/` |
| Agent | [ ] `seq=time_ns()` NTP 回拨丢事件、墙钟 Watchdog | 持久化递增整型 `seq` + Go 内置单调时钟 |
| Agent | [ ] 原地 `truncate` 日志致 69 GB/天狂写与 NUL 空洞 | 内存 Ring Buffer + 16 MiB `O_APPEND` 滚动日志 |
| Agent | [ ] `null` 抛异常、`NaN` 破 JSON、`hive-custom` `set -e` | 强类型指针结构体、`NaN/Inf` 清洗、子 shell 兼容执行 |
| BMC/BIOS | [ ] `bios-sum.py` 密码脱敏破坏 License、hex 阻断回滚 XML | 先解析 License 后脱敏；回滚 XML 保留原值；定期清理 |
| 部署/前端 | [ ] `build.sh` 原地清空 live `dist`、`ExecStartPre` 触发编译 | `dist.next` 原子切换；运行与编译彻底解耦 |
| 部署/前端 | [ ] `crypto.randomUUID` 在局域网 HTTP 白屏、ECharts 重建 | fallback UUID + `ErrorBoundary` + 持久 ECharts 实例 |

---

## 10. 分阶段实施路线图与新工作区开工指南

### M1 — 工程骨架与数据底座
- [ ] 初始化 `oasis` Go Module、`Makefile`、`.golangci.yml` 与 CI（`go test -race ./...` + `sqlc vet`）。
- [ ] 落地 `0001_init.sql` 全部表、部分唯一索引与 UTC 分区函数；配置 `sqlc.yaml` 生成 `internal/store/db`。
- [ ] 实现 `internal/vault`（Argon2id + 虚拟哈希 + AES-256-GCM AAD/版本前缀）。
- [ ] 实现 `internal/auth`（Web Cookie+CSRF、App Access+Refresh Device Session、API Token）与 Huma v2 `openapi.json` 导出。
- **验收标准**：`migrate` / `create-admin` / `openapi` 可执行；Web 与 App 登录、刷新轮换、单设备踢下线、CSRF 校验集成测试全绿。

### M2 — Go Agent 核心与秒级离线闭环
- [ ] 定义 `pkg/protocol` 全部消息帧与共享结构体。
- [ ] 实现 `cmd/agent`：单服务 `KillMode=process` 恢复流程、显式状态机、`creack/pty` + `Setpgid` 进程组托管、滚动日志 + 本地 `attach` Socket、纯 Go 下载器、系统/GPU/RAPL 采集器、单调时钟 Watchdog、非阻塞 GC。
- [ ] 实现 `internal/agenthub`：WSS 接入、Token 认证、5s 断连宽限 / 15s 心跳超时状态机、事件补发游标、`machine_status` 原子更新。
- [ ] 实现 `internal/fleet`：机器 CRUD、SSH 批量指纹探测、SSH 一键安装/升级 Agent（`CGO_ENABLED=0` 静态包分发）。
- **验收标准**：隔离 Linux 容器/测试机部署 Agent 后，`kill -9` 或断网可在 ≤15s 内把 `machine_status.online` 切为 `false`、`offline_since` 精确落库、保留最后硬件快照；恢复后事件携带精确 `offline_duration_sec`；Agent 自升级过程矿工 PID 不中断。

### M3 — 业务全功能迁移
- [ ] 实现 `coins` / `wallets` / `flight_sheets` + 4 个适配器（含多矿池 Failover、`hive-custom` Mount Namespace、`net.SplitHostPort` IPv6 安全展开）。
- [ ] 实现 `internal/jobs`：无全局大锁调度器、`UNNEST` 批量入队、独立 Lease Reaper、灰度对账自动解除 `blocked`、单次取消与 `SIGTERM` 优雅停机。
- [ ] 实现 `internal/bmc`（Redfish 限并发/容错 + IPMI lanplus/DCMI + 纯 Go SUM BIOS XML）。
- [ ] 实现 `internal/stream`（SSE `/api/v1/stream`）、WS 终端多路复用（AgentHub 优先 + SSH 急救）与 MCP Streamable HTTP 服务。
- **验收标准**：所有 REST 与 MCP 工具共享鉴权与审计；模拟 10 台矿机并发 `apply`/故障/取消/重启主控无死锁、无 `unknown` 误锁；`hive-custom` 示例与 Redfish TLS fixture 全绿。

### M4 — 告警聚合与 APNs / FCM 系统级推送
- [ ] 实现 `alert_rules`、`alert_deliveries` CRUD 与 `/api/v1/alerts/test`。
- [ ] 实现 `internal/notify`：20s 离线防抖、8s 批量聚合防风暴、免打扰时段与冷却过滤。
- [ ] 接入 APNs HTTP/2（`.p8` JWT、`time-sensitive`）与 FCM HTTP v1（OAuth2、`HIGH` 优先级、`OASIS_PUSH_PROXY`）。
- **验收标准**：单台离线 20s 后触发 1 条单机推送；模拟 50 台同时离线合并为 1 条批量推送；10s 闪断不触发推送。

### M5 — Flutter 双端 App、Web 控制台适配与原子部署
- [ ] 使用 `openapi.json` 生成 TypeScript 与 Dart 强类型客户端。
- [ ] 构建 `apps/mobile/`（Flutter）：多主控管理与 TOFU 证书指纹确认、Token 自动刷新、矿场总览、全局 1s 离线计时、矿机详情与操作、日志与 `xterm` 终端、APNs/FCM 锁屏推送深链。
- [ ] 迁移并瘦身 `apps/web/`：统一 `model.ts`、SSE 增量更新、去重轮询、持久化 ECharts、HTTP 安全 UUID、`ErrorBoundary`、CSS 模块化。
- [ ] 接入 `docs/oasis-brand/` 矢量 SVG 品牌套件（Web Favicon/横版字标、Flutter `flutter_launcher_icons` iOS/Android 自适应图标与通知栏单色剪影 `oasis-notification-mono.svg`）。
- [ ] 完成 `deploy/build-release.sh`（原子 `dist.next` 切换）与 `deploy/install.sh` 幂等安装验证。
- **验收标准**：iOS 与 Android 真机可收到锁屏离线弹窗并点击直达矿机详情页；断网期间 Web 与 App 均实时跳动“已离线 Xm Xs”且硬件信息完整可见。

---

### 新工作区首条开工指令模板（可直接复制使用）

新建文件夹 `oasis/`，将本文档放至 `docs/architecture-and-plan.md`、将 `docs/oasis-brand/` 一并复制后，在新工作区发送以下指令即可开始 M1：

```text
请仔细阅读 docs/architecture-and-plan.md，我们将严格按照文档设计从零构建 Oasis（绿洲）。
现在请开始执行 Milestone M1（工程骨架与数据底座）：
1. 初始化 Go Module（go 1.24+）、推荐目录结构、Makefile、.golangci.yml。
2. 编写 internal/store/migrations/0001_init.sql（完全遵循第 3 节 DDL，含 UTC 分区与部分唯一索引）及 sqlc.yaml 和基础 queries/*.sql。
3. 实现 internal/domain 基础错误码与状态枚举、internal/vault（Argon2id + AES-256-GCM AAD/v1: 前缀）、internal/auth（Web Cookie+CSRF、App Access+Refresh Device Session、API Token）。
4. 搭建 cmd/server（支持 serve / migrate / create-admin / generate-key / openapi）并集成 Huma v2 自动导出 openapi.json。
完成后请运行 go test -race ./... 和编译检查并汇报结果。
```
