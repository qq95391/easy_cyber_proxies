# 账号与分池

本文说明独立账号（`data/accounts.json`）与分池（池内节点子集）的绑定规则、会话用户名的归属方式、池内节点全部不可用时的回落策略，以及常见问题的排查方法。

适用版本：支持 `pool_routing` API 与分池 `fallback` 的版本。旧的 `pool.user_pools`（写入 `config.yaml`）已停用，见文末「与旧配置的关系」。

## 概览

- **一用户单池**：每个账号最多绑定一个分池，不填则使用默认池（全部节点）。
- **分池 = 节点白名单**：分池只决定「该账号能选哪些节点」，不改变池调度模式（`pool.mode`）、健康阈值、熔断与冷却。
- **变更热生效**：增删改用户/分池立即作用于新连接，不重建核心、不打断在途连接。
- **会话不例外**：账号使用 `账号.会话ID` 接入时，仍然按**账号**归属分池，不会因为多了会话后缀而获得全部节点。

## 数据与配置

### 存储

- 文件：`data/accounts.json`（与 `config.yaml` 同目录）。
- 密码只保存 bcrypt 哈希，接口不回显、日志不记录、导出不包含。

### 用户字段

| 字段 | 说明 |
|---|---|
| `username` | 登录名，也是分池归属的键；建议不含 `.`（含 `.` 仍可用，见下文） |
| `password` | 明文仅用于写入，落盘为哈希 |
| `pool` | 绑定分池名；空 = 默认池（全部节点） |
| `enabled` | 停用后认证直接失败 |
| `expires_at` | 到期后认证失败，留空表示不过期 |
| `max_sessions` / `max_conns` | 会话数 / 并发连接上限，0 表示不限 |
| `note` | 备注 |

### 分池字段

| 字段 | 说明 |
|---|---|
| `name` | 分池名，用户通过 `pool` 引用 |
| `nodes[]` | 节点 **tag** 白名单；留空表示全部节点 |
| `fallback` | 池内节点全不可用时的行为：`none` / `default_pool` / `direct` |
| `enabled` | 停用后不发布该池规则，池内用户**回落到全部节点**（页面会提示） |
| `note` | 备注 |

节点 tag 以「节点配置」页显示的 tag 为准。订阅或测绘刷新后 tag 变化会导致白名单失效，表现为该池没有可用成员（见「排障」）。

## 会话用户名如何归属分池

主入口的会话格式是 `用户名.会话ID`，例如：

```text
http://alice.task_01:密码@proxy.example:2323
```

- 认证时匹配到账号 `alice`，会话 ID 为 `task_01`。
- **分池按 `alice` 匹配**，与 `task_01` 无关；同一账号的不同会话共享同一分池。
- 密码使用**账号密码**，不是 `listener.password`。旧版全局凭据仍可继续使用，但走全局凭据时按 `listener.username` 归属分池。
- 会话 ID 规则、TTL 与绑定行为见 [会话路由使用指南](./session-routing.md)。

会话绑定的节点必须仍在分池内：如果绑定节点被移出白名单（改池、改节点 tag），下一次请求会忽略该绑定并重新在池内选择，不会借用池外节点。

## 分池回落策略

`fallback` 只在**该分池自己的节点全部不可用**（全部被拉黑/冷却/熔断，或白名单里的 tag 一个都不存在）时触发；平时不会跨池借节点。

| 策略 | 行为 | 适用场景 |
|---|---|---|
| `none`（默认） | 报错 `user pool "xxx" has no available member`，连接失败 | 严格隔离，宁可失败也不越界 |
| `default_pool` | 借用任意健康节点（不受该池白名单限制） | 池内节点临时全挂，希望业务不断 |
| `direct` | 绕过所有节点直连，**使用宿主真实出口 IP** | 仅限排障/兜底；会泄露真实 IP |

补充说明：

- `default_pool` 借用节点后会正常建立会话绑定；池恢复后，下一次请求发现绑定在池外会重新选回池内节点。
- `direct` 不写入节点绑定，会话保持未绑定状态；池恢复后自动回到池内节点。
- 直连与节点无关，因此不参与健康统计、熔断与黑名单。
- 与全局 `pool.fallback` 区分：后者用于「整个池一个可用节点都没有」时的构建期兜底（例如首次部署没有节点），不按用户生效。

## 生效前提与自检

分池要真正生效，以下条件必须同时成立：

1. **主入口配置了用户名**（`listener.username` 非空）。为空时入口是匿名代理，账号认证与分池都不会生效。
2. **命名会话开启**（`sticky.session_enabled: true`，默认开启）。关闭后入口退回内置 mixed 监听，账号凭据无法使用。
3. **分池处于启用状态**，且池内节点的 tag 与实际节点一致。
4. **账号处于启用/未到期状态**，密码正确。
5. 客户端连接的是**主入口端口**（默认 `2323`）。扩展节点的每节点独立端口、GeoIP 独立入口、旧来源 IP 粘性端口都不经过账号分池。

「用户与分池」页在主入口用户名缺失或命名会话关闭时会显示红色提示条；分池停用时状态列显示「停用 · 该池用户回落全部节点」。`GET /api/accounts` 的 `pool_routing` 字段也返回同样的判定结果，可用于外部监控。

## 观测与核对

- **访问日志**：`user` 字段是完整用户名（含 `.会话ID`），`node` 字段是实际使用的节点 tag；对比池白名单即可确认是否越界。
- **指标**：`/api/metrics` 的节点维度计数、`proxy_requests_total` 等按节点统计。
- **会话绑定**：`GET /api/proxy-sessions` 查看每个会话当前绑定的节点；`DELETE /api/proxy-sessions/{name}` 重置单个绑定。
- **分池命中**：`/api/accounts` 返回 `pool_routing.active`；`pool_routing.reason` 说明未生效原因。

快速核对出口（同一会话连续两次应落在同一节点）：

```bash
curl --proxy 'http://alice.task_01:密码@proxy.example:2323' https://ifconfig.me
curl --proxy 'http://alice.task_01:密码@proxy.example:2323' https://ifconfig.me
```

再用另一会话 ID 对比；若多个会话都出现池外 IP，优先检查白名单 tag 是否匹配、分池是否被停用。

## 排障

### 页面显示已绑定，但出口出现分池外的 IP

按顺序检查：

1. 是否用 `账号.会话ID` 接入：旧版本存在会话请求按完整用户名匹配分池的问题，升级后应修复；升级前建立的池外会话绑定会在下一次请求被忽略并重选。
2. 连接的是否主入口端口（不是某节点的独立端口）。
3. `listener.username` 是否为空（匿名入口）。
4. `sticky.session_enabled` 是否为 `false`。
5. 分池 `nodes` 里的 tag 是否与节点列表一致（区分大小写）。
6. 分池是否被停用（停用 = 该池用户使用全部节点）。
7. `fallback` 是否为 `default_pool`/`direct`，且当时池内节点确实全部不可用。

### 连不上，日志报 `user pool "xxx" has no available member`

说明池内节点全部不可用，且 `fallback=none`。检查节点健康状态；临时恢复可把该池改为 `default_pool`，或启用至少一个可用节点。

### 修改节点 tag 后用户全部改用其它节点

分池保存的是 tag 快照。tag 变化后白名单失效，池内没有可用成员：`fallback=none` 会直接失败，`default_pool` 会借用全部节点。修改 tag 后请同步更新分池节点子集。

### 会话绑定显示的是池外节点

多为修复前遗留的绑定。下一次请求会自动忽略并重绑到池内节点；也可以在执行 `DELETE /api/proxy-sessions/{name}` 后立即重建。

## API

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/accounts` | 用户、分池、审计与 `pool_routing` 状态 |
| POST / PUT / DELETE | `/api/accounts/users[/{name}]` | 用户 CRUD |
| POST / PUT / DELETE | `/api/accounts/pools[/{name}]` | 分池 CRUD |
| GET | `/api/proxy-sessions` | 会话绑定列表 |
| DELETE | `/api/proxy-sessions/{name}` | 重置单个绑定 |

所有写操作经过管理面认证；变更立即生效并写入审计记录。

## 与旧配置的关系

`pool.user_pools`（在 `config.yaml` 里按用户名绑定节点子集）已停用：`PUT /api/pool/user-pools` 返回 `410 Gone`，`GET` 返回空的弃用响应。请改用「用户与分池」页维护 `data/accounts.json`。

## 相关文档

- [会话路由使用指南](./session-routing.md)：会话 ID 规则、绑定生命周期、常见认证错误。
- [测绘抓取与验证流水线](./extension-pipeline.md)：候选节点如何验证后入池。
- [排障：配置持久化](./troubleshooting-persistence.md)
