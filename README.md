# Easy Proxies（二开版）

基于 [sing-box](https://github.com/SagerNet/sing-box) 的多协议代理池：一个共享入口 + 每节点独立端口同时提供服务，内置健康探测、三态熔断、调用方零感知改道、独立账号与分池、结构化分级日志与管理面板。

> 本仓库是 `jasonwong1991/easy_proxies` 的二开分支，在原版基础上重构了运行拓扑、验证模型、账号体系与可观测性。原版文档中的 `mode` 多选一、`pool.user_pools` 配置方式已在本分支废弃，详见[升级与破坏性变更](#升级与破坏性变更)。

---

## 特性

| 能力 | 说明 |
|---|---|
| **多协议** | VMess / VLESS / Trojan / Shadowsocks / Hysteria2 / TUIC / AnyTLS / SOCKS5 / HTTP(S)。`ssr://`、`hysteria://` 可被解析但不参与构建 |
| **双栈拓扑** | 共享 pool 入口（默认 2323）+ 每节点独立端口（默认 24000 起）同时启动，无需切换模式 |
| **零感知改道** | 拨号阶段失败自动换节点，全部改道在 `switch_budget`（默认 3s）内完成；超时才向调用方报错 |
| **三态熔断** | 每节点 Closed / Open / HalfOpen，连续失败达阈值后跳过，半开探测自动恢复 |
| **会话粘性** | `用户名.会话ID` 固定到单一上游节点，支持 TTL 与容量上限 |
| **独立账号** | 每用户独立凭据（bcrypt），一用户单池，支持启停、到期、会话/并发配额、凭据轮换，变更热生效 |
| **分层验证** | 后台 `generate_204` 保活；全维度严格验证（出口 IP / 匿名度 / 真实性 / MITM / 延迟 / 带宽）由人工按需触发 |
| **多来源接入** | 内联节点、`nodes.txt`、订阅、网络空间测绘（FOFA / Hunter / Quake / 自定义）、免费代理池（proxy_pool） |
| **节点管理** | WebUI 增删改、按协议动态表单、Clash YAML 批量导入 + 解析预览 + 事务式批量添加 |
| **可观测** | 改道数、切换耗时 P95/P99、感知失败率、重载断连；结构化日志支持级别/类别/关键字检索，并记录访问目标域名/IP |
| **管理面板** | 监控看板 / 用户与分池 / 会话路由 / 节点配置 / 诊断分析 / 控制台日志 / 系统设置 |

---

## 文档

| 文档 | 内容 |
|---|---|
| [账号与分池](docs/account-pools.md) | 会话用户名如何归属分池、`none/default_pool/direct` 回落语义、生效前提与排障 |
| [测绘抓取与验证流水线](docs/extension-pipeline.md) | 端点 `ip:port` 去重、已测节点黑名单、后台降载与活跃连接让路、启动顺序与调参 |
| [会话路由使用指南](docs/session-routing.md) | `用户名.会话ID`、绑定生命周期、常见认证错误 |
| [配置持久化排障](docs/troubleshooting-persistence.md) | `data/` 目录、权限与持久化问题 |
| [发布记录](docs/releases/) | 各版本变更说明 |

---

## 快速开始

### 前置条件

- Docker 24+ 与 Docker Compose v2
- 2 GB 以上可用内存（节点数多时按需增加）
- 需要拉取镜像与 Go 依赖的网络环境

### Docker Compose 部署

```bash
git clone <your-fork-url> easy_proxies
cd easy_proxies
cp .env.example .env      # 按需填写端口、面板密码、测绘密钥
docker compose up -d --build
```

启动后：

| 端口 | 用途 |
|---|---|
| `32323` → 容器 `2323` | 共享 pool 入口（HTTP + SOCKS5，同一端口多协议） |
| `9091` | 管理面板与 `/api/*` |
| `24000-24200` | 每节点独立端口，**默认不映射到宿主机**（容器内验证与管理面使用；需要宿主机直连时取消 `docker-compose.yml` 中该行的注释） |
| `5010` | 内置 `proxy_pool` 的 API（`/get/` `/all/` `/count/`） |

首次启动时：若 `data/config.yaml` 不存在，`entrypoint.sh` 会从镜像内 `config.example.yaml` 生成；`data/` 与 `logs/` 通过 volume 持久化。

### 本地构建（可选）

```bash
go build ./...
go test ./... -count=1
node --test scripts/test-ui.mjs    # 前端 fixture
```

要求 Go 1.26.10 及以上（见 `go.mod`）。

---

## 运行拓扑：固定双栈

```
客户端 ──► 共享入口 2323（HTTP/SOCKS5，池内调度）
        └► 节点端口 24000+（每节点一个，直连该节点）

两条路径同时存在，互不影响；共享入口仍走健康加权/会话粘性/熔断/改道。
```

- `mode` 字段已从配置移除，写了也会被忽略。
- 每个节点固定占用一个端口：节点数超过可用端口范围时启动会失败，需调大 `multi_port.base_port` 或减少节点。
- 共享入口是主链路；per-node 端口用于「指定出口」与严格验证，不需要时可不映射到宿主机。

---

## 配置说明

完整示例见 `config.example.yaml`，生产配置放在 `data/config.yaml`。

### 入口与端口

| 字段 | 默认 | 说明 |
|---|---|---|
| `listener.address` / `port` | `0.0.0.0:2323` | 共享入口，HTTP 与 SOCKS5 同端口 |
| `listener.username` / `password` | — | 兼容用的全局凭据；独立账号启用后仍可作为旧客户端凭据 |
| `listener.idle_timeout` | `20m` | 握手完成后双向零字节持续空闲多久关闭连接；`0` 关闭该机制。只回收完全静默的连接 |
| `multi_port.address` | `0.0.0.0` | per-node 监听地址 |
| `multi_port.base_port` | `24000` | per-node 起始端口，按节点数顺延 |
| `multi_port.username` / `password` | — | per-node 入口默认凭据 |

### 池调度与零感知

| 字段 | 默认 | 说明 |
|---|---|---|
| `pool.mode` | `sequential` | `sequential` / `random` / `balance` / `latency` |
| `pool.retry_enabled` / `retry_attempts` | `true` / `3` | 首次拨号失败后自动换节点重试 |
| `pool.failure_threshold` | `3` | 连续失败到该值进入黑名单 |
| `pool.blacklist_duration` | `24h` | 黑名单时长，可通过 API 手动释放 |
| `pool.transient_cooldown` | `60s` | 超时/重置/503 的短冷却 |
| `pool.rate_limit_cooldown` | `60s` | 429 限流的冷却 |
| `pool.switch_budget` | `3s` | **一次请求内所有改道的总预算** |
| `pool.dial_timeout` | 预算的一半（≤2s） | 单次拨号超时；留空时自动取 `switch_budget/2` 且最多 2s，保证慢节点失败后仍能改道 |
| `pool.health_interval` | `5m` | 后台 `generate_204` 探测周期 |
| `pool.enable_circuit_breaker` | `true` | 每节点三态熔断 |
| `pool.fallback` | `none` | 池内全不可用时：`none` / `default_pool` / `direct` |
| `pool.blacklist_failed_pin` | `true` | 会话绑定节点拨号失败时立即拉黑 |

> `fallback: direct` 会让流量**绕过代理、使用真实出口 IP**，仅在无可用节点时作为兜底。管理面板在选中该项时会显示红色警告。

> `switch_budget` 是整次请求的改道总预算。单次拨号默认最多占用其一半（且不超过 2s），第一个节点卡死时仍能换到下一个节点。预算耗尽后请求返回 `dial via <node> exceeded switch budget`，该节点仍会被记为超时并进入短冷却；只有**调用方主动取消**才不会记录节点失败。日志中 `attempt=1` 且 `elapsed` 接近预算，说明首个节点拖满了预算。

> 健康探测标记为不可用（`available=false`）或首次检查尚未完成的节点会**降权**：调度时排在可用节点之后，仅当全部候选都不可用时才使用；它们不会因此被排除或拉黑。健康节点在本次请求内失败后，会自动回退到降权节点；命名会话的绑定若落在降权节点上，下一次选择会迁移到可用节点。

### 会话路由与粘性

- 主入口支持 `用户名.会话ID` 形式固定上游节点：`http://wang.account01:1234@host:2323`。
- 使用独立账号时会话密码为**账号密码**，分池按**账号**归属（不是带后缀的完整用户名），详见[账号与分池](docs/account-pools.md)。
- `sticky.session_enabled`（默认 `true`）、`session_ttl`（默认 `24h`）、`max_sessions`（默认 `10000`）。
- `sticky.enabled` / `port` 只控制旧的「来源 IP 粘性端口」，与命名会话相互独立。
- 已建立的连接不会迁移，已发送的请求不会因 HTTP 业务错误自动重放。

### 管理面板

| 字段 | 默认 | 说明 |
|---|---|---|
| `management.enabled` | `true` | 是否启用面板 |
| `management.listen` | `0.0.0.0:9091` | 面板与 API 监听地址 |
| `management.password` | 空 | 为空则不需要登录（**生产务必设置**） |
| `management.probe_target` | `http://cp.cloudflare.com/generate_204` | 健康探测目标 |

### 地域划分（GeoIP）

节点地域由 GeoLite2-Country 国家库按**服务器地址**判定，与协议无关：

- 从 URI 提取 host：支持 `vless / trojan / hysteria2 / tuic / anytls / http(s) / socks5` 的 URL 形式、`vmess://` base64 JSON（`add` 字段）、`ss://` 两种写法。
- 域名先做 DNS 解析（3 秒超时，同域名合并查询，结果缓存 15 分钟），取第一个 IP 查国家。
- 分桶：`JP / KR / US / HK / TW / SG` 单列，`CN` 单列，其余已解析国家统一为 `overseas`（境外）；**无法判定**归入 `other`，界面显示「未知」。
- 归入「未知」的情况：`geoip.enabled: false`、数据库缺失或下载失败、域名解析失败/超时、内网或保留地址、`ssr://`（解析器不支持）。
- 开启 `geoip.enabled` 后，`cn` 与 `overseas` 同时作为分区路由目标：HTTP 路径 `/cn/`、`/overseas/` 或请求头 `X-Easyproxy-Region`，与 `/jp/` 等一致。
- **地域解析默认使用系统 DNS**（Docker 内通常是 `127.0.0.11` 内嵌解析器）。可用 `geoip.dns_server` / `geoip.dns_port` / `geoip.dns_fallback` 指定自己的解析器：只接受 IP（可带端口），主服务器失败后按顺序尝试备用服务器，全部失败时该节点按「未知」处理（失败结果负缓存 1 分钟）。该设置**只影响地域标签**，节点连接、订阅与测绘抓取仍使用系统 DNS。
- 注意：域名指向 CDN 时，地域跟随**解析到的 IP**，可能与节点实际出口国家不同。

### 扩展来源与验证（`extension`）

默认全部关闭，需显式启用。

```yaml
extension:
  enabled: true
  outbound_proxy: "http://127.0.0.1:7897"   # 来源出站代理，留空直连
  cache_file: extension_nodes.txt

  mapping:            # 网络空间测绘：fofa / hunter / quake / 自定义 provider
    enabled: false
    interval: 6h
    concurrency: 2    # 来源抓取并发（与 freepool 取较小值，上限 8）
    presets:
      - platform: fofa
        enabled: true
        key_env: FOFA_KEY          # 只写环境变量名，明文放 .env
        query: 'protocol=="socks5" && country="CN"'
        size: 300

  freepool:           # 免费代理池：内置抓取器 或 外部 proxy_pool
    enabled: false
    interval: 10m
    external_api:
      enabled: true
      base_url: "http://proxy-pool:5010"   # 容器内用服务名，不要用宿主 IP
      get_path: "/get/"                    # 必须 /get/；/all/ 返回数组，当前解析器不支持
      batch: 20

  verification:       # 候选验证（抓取后自动执行，按准入分数线决定是否入池）
    enabled: true
    echo_ip_url: "https://httpbin.org/ip"
    min_score: 40
    timeout: 8s
    concurrency: 6      # 验证并发（后台任务，默认 6）
    batch_size: 5       # 每批验证数量
    batch_interval: 200ms
    active_connection_limit: 100   # 活跃连接达到该值时暂停本轮抓取/验证，0 = 不启用
    retries: 3
    recheck_interval: 10m
    max_failures: 3
    blacklist_timeout: 10m         # 已测节点黑名单（按 ip:port 去重）
    blacklist_unreachable: 6h
    blacklist_score: 1h
    blacklist_hard: 24h
    blacklist_persist: true        # 落盘，重启后仍生效
    authenticity:
      action: reject      # reject / mark / downgrade
    mitm:
      action: reject
```

候选节点按**端点 `ip:port`** 归并后验证：同一端点一轮只验证一次，组内 URI 共享结论。被拒端点进入分原因黑名单（默认超时 `10m`、不可达 `6h`、低分 `1h`、硬拒 `24h`），默认落盘 `data/ext_tested.json`，重启后仍然生效。后台验证按批发送，活跃连接达到阈值时自动让路；启动时先用 `extension_nodes.txt` 缓存建面，管理面板与代理入口不再等待首轮抓取验证。参数含义、调参与排障见[测绘抓取与验证流水线](docs/extension-pipeline.md)。

### 节点来源

三种方式可混用：

1. `subscriptions:` 订阅链接（支持 http(s)、本地文件、`inline:<base64>`）
2. `nodes_file: nodes.txt` 每行一个 URI
3. `nodes:` 直接内联

支持的 URI 形式：

```
vmess://base64_json
vless://uuid@host:port?security=tls&type=ws&path=/x#name
trojan://password@host:port?sni=x#name
ss://base64(method:password)@host:port#name
hy2://password@host:port#name
tuic://uuid:password@host:443#name
anytls://password@host:443#name
socks5://[user:pass@]host:port#name
http(s)://[user:pass@]host:port#name
```

---

## 验证模型（重要）

| 层 | 触发 | 方式 | 是否影响入池 | 是否重载核心 |
|---|---|---|---|---|
| **L1 入池准入** | 添加/抓取 | `generate_204` 健康探测 | 不通过则不入池 | 新增节点需重载 |
| **L2 后台保活** | 周期 `health_interval` | `generate_204` | 连续失败按黑名单/冷却处理 | 否 |
| **L3 严格验证** | **人工触发** | 全维度评分（出口 IP、匿名度、真实性、MITM、延迟、带宽） | **默认只标记，不剔除** | 否 |

- L3 入口：诊断分析页「验证全部」/ 节点详情「严格验证」，或 `POST /api/nodes/verify`。
- 自动抓取的候选按端点 `ip:port` 去重；被拒绝的端点进入**已测节点黑名单**，默认超时 10 分钟、不可达 6 小时、低分 1 小时、MITM/真实性 24 小时，并落盘 `data/ext_tested.json`，重启后仍生效。TTL 内不会重复验证；`0s` 表示该原因不拉黑。详见[测绘抓取与验证流水线](docs/extension-pipeline.md)。
- 抓取失败的来源按 1m→2m→…→1h 指数退避重试，不会在每个调度周期重复拉取。
- 非 HTTP/SOCKS 协议通过 per-node 端口落地后验证；未分配端口时返回 `skipped`，不会伪造结果。
- 结果写入 `data/node_quality.json`，重启保留，可在诊断页点击行展开查看。

---

## 账号与分池

- 存储：`data/accounts.json`，**凭据只存 bcrypt 哈希**，不回显、不写日志、不入导出。
- 关系：**一用户单池**；用户不填分池则使用默认池（全部节点）。
- 会话：`账号.会话ID` 按**账号**归属分池（不是带后缀的完整用户名），密码使用账号密码；同一账号的不同会话共享同一分池。
- 热生效：增删改立即作用于新连接，不重建核心、不打断在途连接。
- 字段：`username`、`password`、`display_name`、`pool`、`enabled`、`expires_at`、`max_sessions`、`max_conns`、`note`、`credential_version`。
- 分池字段：`name`、`nodes[]`（留空 = 全部）、`fallback`（`none` / `default_pool` / `direct`）、`enabled`、`note`。
- 删除分池前需先迁移池内用户；删除用户不影响在途连接。

分池 `fallback` 只在该池**自己的节点全部不可用**时生效，平时不会跨池借节点：

| 策略 | 行为 |
|---|---|
| `none`（默认） | 报错 `user pool "xxx" has no available member`，宁可失败也不越界 |
| `default_pool` | 借用任意健康节点；池恢复后下一次请求自动选回池内节点 |
| `direct` | 绕过所有节点直连，**使用宿主真实出口 IP**，仅作排障兜底 |

生效前提：主入口配置了用户名、`sticky.session_enabled` 保持开启、分池处于启用状态、池内节点 tag 与实际节点一致，且客户端连接的是主入口端口。条件不满足时「用户与分池」页会给出提示。完整语义、自检步骤与排障见[账号与分池](docs/account-pools.md)。

> 旧的 `pool.user_pools`（按用户名绑定节点子集、写入 `config.yaml`）**已停用**：`PUT /api/pool/user-pools` 返回 `410 Gone`，`GET` 返回空的弃用响应。请改用「用户与分池」页。

---

## 可观测性

### 指标

`GET /api/metrics?window=1m|5m|1h`，`GET /api/metrics/stream`（SSE）。

| 指标 | 含义 |
|---|---|
| `reroute_total` / `reroute_rate` | 改道次数 / 改道率（换到不同节点才计） |
| `reroute_avg_ms` / `reroute_p95_ms` / `reroute_p99_ms` | 切换耗时（只统计改道成功样本） |
| `client_visible_failure_rate` | 业务侧感知失败率（零感知核心验收指标） |
| `circuit_transitions` / `node_evictions` / `node_recoveries` | 熔断迁移、摘除、恢复 |
| `reload_disconnected_conns` | 重载导致的连接中断数（目标 0） |
| `degrades` / `queue_depth` | 降级次数、排队深度 |
| `verify_inflight` / `verify_dial_abandoned` / `verify_dial_harvested` | 严格验证的进行中拨号、被放弃拨号、已回收 socket |
| `open_fds` | 进程当前文件描述符数（Linux 读取 `/proc/self/fd`；超过 4096 会打印告警） |

面板提供 1m/5m/1h 窗口切换、改道趋势与耗时分布曲线、改道/熔断事件流。

### 最近请求耗时

- 看板「最近请求耗时」面板每 2 秒刷新最近 60 条 TCP 拨号请求，用堆叠条展示耗时分段：
  - **路由**：候选选择（分池过滤、降权过滤、轮询/随机/最小连接）；
  - **代理**：上游连接建立与协议握手（含 HTTP CONNECT / SOCKS 握手）；
  - **排队**：全池冷却时的等待（每次最多 6×50ms）；
  - **首字节**：连接建立后到从上游读到第一个数据字节；
  - **其它**：其余开销（预算/调度等）。
- 首次字节之前的记录显示「等待首字节」；失败请求显示「失败」并在悬停中给出错误与每次尝试的明细。
- `GET /api/requests/timings?limit=100` 返回原始记录（`select_ms` / `dial_ms` / `wait_ms` / `first_byte_ms` / `total_ms`、`attempts[]`、`error`）。
- 记录保存在内存环形缓冲（默认 200 条），重启清空；UDP 拨号与健康探测不计入。

### 日志

- 控制台日志页支持**级别（DEBUG/INFO/WARN/ERROR）+ 类别 + 关键字**检索。
- 类别：`refresh`（来源抓取结果，失败 WARN、成功明细 DEBUG）、`verify`（每轮校验汇总 INFO，逐节点准入/拒绝 DEBUG，MITM/真实性拒绝 WARN）、`access`（访问目标）、`reroute`、`circuit`。
- 每轮抓取输出两条 INFO 汇总：

```
[INFO][verify] verify done candidates=314 dialed=302 admitted=2 rejected=300 cached=12 elapsed=18.4s
[INFO][refresh] refresh done candidates=314 sources=fofa:300,free:15 admitted=2 admitted_by=fofa:2,free:0 deduped=1 rejected=score_below_min:180,timeout:90,mitm:25,authenticity:17
```

- 访问日志一条连接一行：客户端 IP、用户名/会话、目标域名或 IP:端口、协议、选中节点、结果、耗时；失败时附带 `attempt`、`elapsed` 与脱敏后的 `reason`。节点列为 `-` 表示**在选择阶段就没有选中任何节点**（用户池无可用成员、节点全部拉黑等），原因见同一行的 `reason=`。
- 连接生命周期日志（类别 `conn`）：
  - `connection open`（DEBUG）：`conn_id`、`goroutine`、`peer`、`active`、`total`
  - `connection closed` / `connection idle`（INFO / WARN）：同上，附 `duration_ms`、`idle_ms`
  - 每 60 秒一条汇总（INFO）：`connections active=N total=M`，可直接看当前连接数与累计连接总数
- 缓冲区有界（约 2000 条）并滚动覆盖，不落盘；`log_level` 控制默认阈值。
- 日志中的 URL 会自动剥离 query（避免密钥泄露），但**目标域名按原样记录**。

---

## WebUI

| 页面 | 内容 |
|---|---|
| 监控看板 | 节点表（成功率、熔断状态、改道数、摘除/恢复）、零感知指标卡、事件流、曲线、节点删除/探测/拉黑 |
| 用户与分池 | 分池 CRUD、用户 CRUD（配额/到期/启停/改密）、变更审计 |
| 会话路由 | 命名会话绑定与释放、扩展来源访问记录；旧分池入口已迁移 |
| 节点配置 | 添加（URI / 按协议表单）、批量导入（Clash YAML / URL 列表 + 预览）、编辑、删除、重载核心 |
| 诊断分析 | 节点质量分析（点击行展开全维度结果）、严格验证、GeoIP/稳定性图表 |
| 控制台日志 | 结构化日志检索 + 原始控制台视图 |
| 系统设置 | 监听、池、零感知参数、GeoIP、订阅、日志等 |

---

## API 摘要

所有管理接口沿用面板登录鉴权（`/api/auth`）。

| 方法 | 路径 | 用途 |
|---|---|---|
| GET/POST | `/api/nodes/config` | 列出 / 新增节点 |
| PUT/DELETE | `/api/nodes/config/{name}` | 修改 / 删除节点 |
| POST | `/api/nodes/config/batch` | 批量添加（失败回滚） |
| POST | `/api/nodes/config/batch-delete` | 按名称或无效条件批量删除，支持 `dry_run` 预览 |
| GET | `/api/ext/rejects` | 最近的逐节点验证拒绝明细（含原因、分数、错误） |
| POST | `/api/nodes/preview` | 解析 Clash YAML 或 URL 列表并预览去重结果 |
| GET | `/api/nodes/quality` | 严格验证质量档案 |
| POST | `/api/nodes/verify` | 触发严格验证（单节点 / 批量 / `{"all":true}`） |
| POST | `/api/nodes/probe-all` | 全量健康探测 |
| POST | `/api/nodes/{tag}/probe` | 单节点探测 |
| POST | `/api/nodes/{tag}/release` \| `/blacklist` | 手动解封 / 拉黑 |
| GET/POST/PUT/DELETE | `/api/accounts[/users\|/pools]` | 账号与分池 CRUD |
| GET | `/api/pool/user-pools` | 旧分池只读兼容（已弃用） |
| GET | `/api/metrics`、`/api/metrics/stream` | 指标快照 / SSE |
| GET | `/api/logs?level=&category=&q=` | 结构化日志 |
| GET | `/api/debug` | 诊断快照（含质量结果） |
| GET/PUT | `/api/settings` | 读取 / 保存核心设置（需重载生效） |
| POST | `/api/reload` | 重载核心 |
| GET | `/api/export` | 导出代理链接 |
| GET | `/api/ext/status` \| `/api/ext/config` \| `/api/ext/refresh` | 扩展来源状态 / 配置 / 手动刷新 |

---

## 常用运维

```bash
# 查看状态
docker compose ps
docker logs --tail 100 easy_proxies_ext

# 修改 pool/sticky/management 等核心设置后
# 面板点「重载核心」，或：
curl -X POST http://127.0.0.1:9091/api/reload

# 改 data/config.yaml 后同样需要重载
# 账号、分池、日志级别不需要重载
```

| 场景 | 是否重载 | 是否断连 |
|---|---|---|
| 账号 / 分池增删改 | 否 | 否 |
| 节点增删改 | 是（手动） | 是，在途连接会断 |
| 订阅刷新且节点集合不变 | 否（自动跳过） | 否 |
| 订阅刷新且节点集合变化 | 是 | 是 |
| 严格验证 / 健康探测 | 否 | 否 |
| 日志级别、面板设置 | 否 | 否 |

---

## 升级与破坏性变更

升级到本分支时请注意：

1. **`mode` 字段已移除**，固定双栈；旧配置里的 `mode:` 会被静默忽略。
2. **每个节点占用独立端口**（默认 24000 起），节点数超过端口范围会启动失败；宿主机默认不映射该范围。
3. **`pool.user_pools` 已停用**，`PUT` 返回 410；分池迁移到「用户与分池」页（`accounts.json`）。
4. **严格验证改为人工触发**，入池门槛仅为 `generate_204` 健康探测。
5. **删除订阅/扩展来源的节点不持久**，下次刷新会重新出现。
6. `pool.fallback: direct` 会使用真实出口 IP，请确认安全边界后再启用。
7. **启动改为缓存首发**：`extension_nodes.txt` 参与首次建面，首轮抓取与验证在后台完成并热更新；首次部署且没有任何节点时最多等待 2 分钟引导轮。
8. **后台任务默认值下调**：验证并发 6、限速 240 次/分、探测并发 8，并新增活跃连接让路；已测节点黑名单按端点落盘 `data/ext_tested.json`，默认不可达 6 小时。

---

## 排障

| 现象 | 常见原因 |
|---|---|
| 免费池节点未入池 | `extension.freepool.enabled` 或 `external_api.enabled` 为 `false`；`base_url` 写成宿主 IP（容器内应为 `http://proxy-pool:5010`）；`get_path` 写成 `/all/`（当前只支持 `/get/`）；严格验证分数未达标 |
| 启动报 `config.nodes cannot be empty` | 没有任何可用节点（无缓存、无内联/订阅），且首次引导轮 2 分钟仍未验证出节点，同时 `pool.fallback` 不是 `direct` |
| 启动报端口分配失败 | 节点数超过 `multi_port.base_port` 起的可用端口范围 |
| 面板秒开但入池节点很少 | 正常：扩展首轮在后台验证，完成后自动热更新；查看日志 `refresh done` 的 `admitted` 与 `/api/ext/status` |
| 面板能打开但代理不可用 | 节点全部处于黑名单/冷却；查看 `/api/debug` 与「池内全不可用」日志 |
| 严格验证大量 `skipped` | 非 HTTP/SOCKS 协议需要 per-node 端口，检查双栈是否正常分配端口 |
| 订阅刷新后配置回退 | 订阅刷新会以订阅结果为准；需要固定的节点请用内联或 `nodes.txt` |

---

## 安全说明

- 面板密码为空时管理接口无鉴权，**生产环境必须设置 `management.password`**。
- 代理凭据与测绘 API Key 只通过 `.env` 注入，仓库与日志中不出现明文。
- `data/` 内含 `config.yaml`、`accounts.json`、`node_quality.json`、`nodes.txt`，请勿提交到版本库。
- 日志会记录访问目标域名（按设计不脱敏），敏感业务请自行评估。
- `skip_cert_verify: true` 会关闭上游证书校验，仅建议排障时临时使用。

---

## 开发与测试

```bash
gofmt -l internal cmd
go vet ./...
go test ./... -count=1
go test -race ./... -count=1          # 需要 C 编译器
node --test scripts/test-ui.mjs       # 前端 fixture（无需浏览器）
```

- 前端是单文件原生 JS（`internal/monitor/assets/index.html`），通过 `go:embed` 打包。
- 新增行为请先补合同测试，再改路由/刷新语义。

## 致谢

- [sing-box](https://github.com/SagerNet/sing-box)：代理内核
- [jasonwong1991/easy_proxies](https://github.com/jasonwong1991/easy_proxies)：原始项目
- [jhao104/proxy_pool](https://github.com/jhao104/proxy_pool)：免费代理池组件
