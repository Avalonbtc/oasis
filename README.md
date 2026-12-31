<div align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/oasis-brand/oasis-logo-horizontal-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="docs/oasis-brand/oasis-logo-horizontal-light.svg">
    <img alt="Oasis" src="docs/oasis-brand/oasis-logo-horizontal-dark.svg" width="240">
  </picture>
  <p><strong>自托管 Ubuntu 原生矿机集群与带外硬件（BMC / BIOS）统一控制平台</strong></p>
  <p>对齐 HiveOS 核心控制体验 · 零停机纳管与升级 · IPMI / Redfish / Supermicro SUM · Web &amp; Flutter 双端 App · MCP 自动化</p>
</div>

---

## 核心特性

- **矿场与集群控制（HiveOS 对齐）**：多矿场（Farm）管理、币种与钱包联动、飞行表（Flight Sheets）编排与金丝雀灰度下发、超频模板、Autofan 温控、Cron 定时任务、活动时间线。
- **Ubuntu 原生 Agent（无需重装镜像）**：直接运行于现有 Ubuntu 主机，支持 **HiveOS custom 矿工包格式**、多实例托管、`KillMode=process` 零停机升级，以及对存量挖矿进程的**零停机纳管（adopt）**。
- **服务器级带外硬件管理（BMC / BIOS）**：
  - 支持 **IPMI**（`ipmitool exec -` 单会话合并采集 + DCMI 24h 负缓存）与 **Redfish**（TLS 缓存与并发限流），提供电源控制与分页传感器监控。
  - 集成 **Supermicro SUM 2.15.0** 真实硬件 BIOS 读写：授权预检、菜单去重、`Option / Numeric` 强校验、`ISO-8859-1` XML 解析、修改前自动生成 `rollback.xml` 并保留 `pending` 意图（绝不自动重启）。
- **极致性能与低存储占用**：
  - 在线遥测内存叠加、`2s` 预序列化 gzip 快照缓存 + `singleflight` + `ETag/304`、鉴权 `10s` 内存缓存。
  - **SSE `telemetry.delta` 5s 实时直推**（前端原地更新缓存，0 额外 HTTP 轮询）。
  - **事件驱动任务调度**（空闲 `job_targets` 0 轮询扫描）+ 异步提交批量写入（`synchronous_commit = off`）。
  - **小时级压缩块存储 `metric_blocks`**（gzip 紧凑元组 + `EXTERNAL` + BRIN 索引 + 滚动分区自动回收），长期运行体积保持轻量。
- **实时终端与日志**：复用 Agent WSS 的**二进制帧 WebSocket PTY 终端**（支持多机同步广播输入与 SSH 兜底），以及断线/升级后保留的实例实时日志。
- **多币种全矿场历史曲线**：新增 `GET /api/v1/telemetry/history`（直接聚合既有 `metric_blocks`，零额外磁盘占用，带 `30s TTL + singleflight` 缓存），Web 与移动端总览均支持 `1H / 6H / 24H / 7D` 交互曲线与多币种（如 CPU `XMR` + GPU `PRL`）自动分段切换。
- **双端移动端与告警推送**：Flutter iOS/Android 瑞士极简奢华风设计（默认跟随系统浅/深色主题与自适应启动页，纯总览看板、GPU 细线表、完整**钱包与飞行表新建/编辑/删除** CRUD、iOS 仅支持 iPhone 并合规适配 App Store 审核），支持 TOFU 证书指纹锁定、长效滑动会话（跨 Isolate 排他文件锁防刷新竞态）、只读 `viewer` 角色隔离、APNs / FCM 云推送、Android 前台常驻监控兜底，以及基于 GitHub Releases + Cloudflare Worker 的 **Android 在线自动更新**（含自动变更日志与 SHA-256 校验）。
- **安全设计**：Argon2id 密码哈希、AES-GCM 凭证分域加密（AAD 绑定）、Web HttpOnly Cookie + CSRF 防护、WebSocket Origin 校验、Refresh Token 重放检测吊销、可信代理 `X-Forwarded-For` 限流。
- **内置 MCP 接口**：提供 `/mcp` Streamable HTTP 端点（`oat_` Bearer API Token 鉴权）。

---

## 仓库结构

```text
.
├── cmd/
│   ├── server/          # 控制平面服务端（API、SSE、AgentHub、调度器、BMC/SUM、静态 Web 托管）
│   └── agent/           # Ubuntu 矿机端 Agent（WSS 长连接、矿工托管、遥测、PTY、自升级）
├── internal/
│   ├── agent/           # Agent 核心（supervisor、hive custom、ringlog、oc、watchdog、sysinfo）
│   ├── agenthub/        # Agent WSS 会话管理、内存遥测、小时块缓冲与批量刷盘
│   ├── api/             # Huma v2 OpenAPI 3.1 REST、SSE、WebSocket 终端、MCP
│   ├── auth/            # 双轨鉴权（Web Cookie / 设备 JWT+Refresh / API Token）与内存缓存
│   ├── bmc/             # IPMI、Redfish、Supermicro SUM 2.15.0 BIOS 读写
│   ├── fleet/           # 矿场、矿机、超频模板、SSH 池与零接触 Bootstrap
│   ├── flights/         # 钱包、币种、飞行表与矿工配置编译器
│   ├── jobs/            # 异步任务调度器（SKIP LOCKED + machine_locks）、租约回收、BMC 自愈
│   ├── maintenance/     # 分区维护、5m 聚合、BMC 变化阈值采集
│   ├── notify/          # 告警防抖/聚合引擎与 APNs / FCM 推送
│   ├── schedules/       # Cron 定时任务服务（带内存缓存）
│   ├── store/           # PostgreSQL 连接池、迁移（0001–0015）、sqlc 查询、metric_blocks 编解码
│   ├── stream/          # SSE 实时广播 Hub
│   └── vault/           # Argon2id、AES-GCM、安全随机令牌工具
├── pkg/protocol/        # Server <-> Agent 通信协议与二进制 PTY 帧编解码
├── apps/
│   ├── web/             # React 19 + Vite + TypeScript + TanStack Query + 自托管币种 Logo
│   └── mobile/          # Flutter iOS / Android 应用
├── deploy/              # systemd 服务模板、install.sh、build-release.sh、Caddyfile 模板
└── docs/                # 架构文档与品牌素材
```

---

## 环境要求

- **控制平面**：Linux（推荐 Ubuntu 22.04+）、PostgreSQL 16+（推荐 18）、Go 1.24+
- **Web 构建**：Node.js 20+、npm
- **可选组件**：
  - `ipmitool`（启用 IPMI BMC 监控与电源控制）
  - Supermicro Update Manager（`sum`，启用真实硬件 BIOS 读写）
- **移动端构建**：Flutter 3.x（或直接使用 GitHub Actions `.github/workflows/mobile-build.yml`）

---

## 快速部署

### 1. 构建发布包

```bash
# 构建服务端、Agent（linux/amd64）与 Web 前端
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o bin/oasis-server ./cmd/server
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o bin/oasis-agent-linux-amd64 ./cmd/agent
cd apps/web && npm ci && npm run build
```

或使用打包脚本：`bash deploy/build-release.sh`。

### 2. 安装控制平面服务

```bash
sudo bash deploy/install.sh
```

脚本会创建系统用户 `oasis`、初始化 `/etc/oasis/server.env`（自动生成 `OASIS_MASTER_KEY`）、安装 `oasis-server.service`。编辑 `/etc/oasis/server.env` 填写数据库连接串后，执行迁移与创建管理员：

```bash
set -a; source /etc/oasis/server.env; set +a
sudo -E -u oasis /opt/oasis/current/bin/oasis-server migrate
sudo -E -u oasis /opt/oasis/current/bin/oasis-server create-admin -username admin -password 'CHANGE_ME'
# 可选：创建只读监控 / App Store 审核账号（viewer 角色，服务端 403 拦截所有写操作/终端/Token/MCP）
sudo -E -u oasis /opt/oasis/current/bin/oasis-server create-viewer -username reviewer -password 'CHANGE_ME'
sudo systemctl enable --now oasis-server.service
```

### 3. 接入 Ubuntu 矿机 Agent

在 Web 管理端通过 **SSH 一键 Bootstrap** 接入，或在目标矿机使用矿场 Farm Hash 运行安装脚本：

```bash
curl -fsSL "https://your-controller.example.com/install.sh" | sudo bash -s -- \
  --server "https://your-controller.example.com" \
  --farm-hash "YOUR_FARM_HASH"
```

---

## 环境变量说明

| 变量 | 必填 | 默认值 | 说明 |
| --- | :---: | --- | --- |
| `OASIS_LISTEN_ADDR` | 否 | `:8080` | 控制平面 HTTP 监听地址 |
| `OASIS_DATABASE_URL` | 是 | — | PostgreSQL 连接串，例如 `postgres://oasis:CHANGE_ME@127.0.0.1:5432/oasis?sslmode=disable` |
| `OASIS_MASTER_KEY` | 是 | — | 64 位十六进制主密钥（可用 `oasis-server generate-key` 生成） |
| `OASIS_AGENT_BIN_DIR` | 否 | — | Agent 二进制下载目录（提供 `/downloads/agent/*`） |
| `OASIS_WEB_DIST_DIR` | 否 | — | Web 构建产物目录（`apps/web/dist`） |
| `OASIS_INSECURE_COOKIE` | 否 | `false` | 仅本地 HTTP 调试时设为 `true` |
| `OASIS_TRUST_PROXY` | 否 | `false` | 位于反向代理 / Cloudflare 隧道后时设为 `true` |
| `OASIS_SUM_PATH` | 否 | `/opt/oasis/tools/sum/sum` | Supermicro SUM 二进制路径 |
| `OASIS_SUM_WORK_DIR` | 否 | `/var/lib/oasis/sum` | SUM XML / 日志与回滚文件目录（自动保留 30 天） |
| `OASIS_RAW_RETENTION_HOURS` | 否 | `24` | 原始指标分区保留小时数 |
| `OASIS_MINUTE_RETENTION_DAYS` | 否 | `14` | 5 分钟聚合数据保留天数 |
| `OASIS_PUSH_RELAY_URL` | 否 | 官方 Worker Relay 地址 | 自建主控默认通过无状态 Cloudflare Worker Push Relay 转发熄屏推送（搭配官方 App 开箱即用，不暴露任何私有主控）；设为 `disabled` 可禁用 |
| `OASIS_PUSH_RELAY_SERVER` | 否 | `false` | 设为 `true` 时在当前主控暴露 `/api/v1/push-relay/*`（仅转发，不落库） |
| `OASIS_PUSH_RELAY_TOKEN` | 否 | — | 可选：Push Relay Bearer 鉴权令牌 |
| `APNS_KEY_ID` / `APNS_TEAM_ID` / `APNS_BUNDLE_ID` / `APNS_PRIVATE_KEY_PATH` | 否 | — | 可选：iOS APNs HTTP/2 直连推送配置 |
| `FCM_PROJECT_ID` / `FCM_CREDENTIALS_FILE` | 否 | — | 可选：Android FCM HTTP v1 直连推送配置 |
| `OASIS_PUSH_PROXY` | 否 | — | 可选：推送出站代理（如 `socks5://127.0.0.1:1080`） |

---

## 本地开发与测试

```bash
# Go 全量竞态测试
make test-race

# 导出 OpenAPI 3.1 Schema 并重新生成前端 TS 类型
make openapi
make web-codegen

# Web 类型检查、单测与生产构建
cd apps/web
npm run typecheck
npm test
npm run build
```

移动端打包可通过 GitHub Actions 手动触发 `.github/workflows/mobile-build.yml`（支持 Android `arm64-v8a` 直装 Release APK 自动生成变更日志与 manifest、iOS 仅 iPhone 签名 IPA 及配置 Secrets 后的 TestFlight 上传）。

---

## 更多文档

- 架构与设计说明：[docs/architecture-and-plan.md](docs/architecture-and-plan.md)
- 隐私政策（中英文）：[docs/privacy-policy.md](docs/privacy-policy.md)
- App Store 审核备注模板：[docs/app-store-review-notes.md](docs/app-store-review-notes.md)
- 品牌图标资源说明：[docs/oasis-brand/README.md](docs/oasis-brand/README.md)
- OpenAPI 规范：[openapi.json](openapi.json)
