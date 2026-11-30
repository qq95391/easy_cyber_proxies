# 测绘抓取与验证流水线

本文说明网络空间测绘 / 免费代理池的候选如何被抓取、去重、验证并热更新到运行池，重点解释「已测节点黑名单」「后台降载」和「启动顺序」三块行为，以及如何据此调参和排障。

## 总览

一轮抓取到入池的流程：

```text
来源抓取（provider，并发 2）
   ↓ 合并各来源结果，按端点 ip:port 归并
端点去重（同一 ip:port 只保留一个代表）
   ↓
查黑名单 → 命中则跳过；再用 recheck_interval 内的旧结论直接复用
   ↓ 未命中/已过期
分批验证（每批 5 个，批间 200ms，并发 6，限速 240 次/分）
   ↓ 成功入池 / 失败写入黑名单
热更新到运行池（不重建核心、不断开在途连接）
```

- 全部关闭时（`extension.enabled: false`）不抓取、不验证。
- `verification.enabled: false` 时候选不验证直接入池，黑名单与结论复用也不会产生。
- 人工触发（`POST /api/ext/refresh`、配置页「立即抓取并验证」）走同一流水线，但**不受活跃连接让路限制**。

## 端点归并与去重

候选的验证键是**规范化的 `host:port`**，不是完整 URI：

- 协议、用户名/密码、显示名（`#fragment`）、查询参数都不参与身份。
- 支持 URL 形式（`http(s)://`、`socks5://`、`trojan://`、`vless://`、`hysteria2://` 等）、`vmess://` 的 base64 JSON、`ss://` 的两种写法。
- IP 字面量会规范化（IPv6 压缩形式、`[::1]` 与 `::1` 合并），域名统一小写。
- 无法解析出 host/port 的 URI 退回按完整节点身份处理，不会被丢弃。

同一端点在**一轮内只验证一次**，组内所有 URI 继承同一结论（入池或拒绝），因此池里仍保留这些重复条目，只是不再重复拨号。

> 取舍：如果同一端口上同时存在可用的 HTTP 与 SOCKS5 条目，其中一个代表验证失败会把该端点所有条目一起拒绝。需要区分时，请让节点使用不同端口。

## 已测节点黑名单

被拒绝的端点进入黑名单，TTL 内不再抓取后重测。TTL **按拒绝原因区分**：

| 原因 | 配置项 | 默认 | 说明 |
|---|---|---|---|
| 连接超时 | `verification.blacklist_timeout` | `10m` | 节点可能只是临时拥塞 |
| 不可达 | `verification.blacklist_unreachable` | `6h` | 拒绝连接、路由不可达等 |
| 分数低于准入线 | `verification.blacklist_score` | `1h` | 能连通但质量不达标 |
| 硬拒绝 | `verification.blacklist_hard` | `24h` | 不真实、疑似 MITM、其他 |

- 填 `0s` 表示该原因**不拉黑**，下一轮立即重测；不填或留空使用默认值。
- `blacklist_persist: true`（默认）时落盘到 `data/ext_tested.json`，进程重启后仍然生效；设为 `false` 只保存在内存。
- 文件为原子写入（临时文件 + rename），权限 `0600`；启动时加载并清理过期项，条目上限 2 万（超出时淘汰最早过期的）。
- 黑名单只作用于自动抓取验证链路；「节点配置」页的手动/严格验证不受影响。
- 同一端点验证通过后会从黑名单移除。

重启后的实际效果：

- 首次部署没有黑名单，全部候选都要测；死节点多时这一轮会明显变慢（见「启动顺序」）。
- 之后的黑名单在 TTL 内，重启可跳过这些端点；超过 TTL 会重新测一次。

## 结论复用与调度

- 调度器每分钟检查一次各来源是否到期（`mapping.interval` 默认 6h，`freepool.interval` 默认 5m）。
- **没有来源真正抓取到新数据时跳过整轮验证**：之前的行为是每分钟把上次的候选集重新全量验证一遍，属于纯后台负载，现已移除。
- 即使有来源抓取，若某端点在 `verification.recheck_interval`（默认 10m）内已有结论，也直接复用，不重新拨号；周期复检（recheck）到点后仍会重新验证入池节点。
- 抓取失败的来源按 `1m → 2m → 4m … → 1h` 指数退避，且每轮 stdout 会输出 `refresh skipped: provider xxx failed: ...`。

## 后台降载

验证与探测都和真实代理流量共用出口带宽，默认值都偏保守：

| 项目 | 配置项 | 默认 | 范围 |
|---|---|---|---|
| 来源抓取并发 | `mapping.concurrency` / `freepool.concurrency` | 取两者较小值，默认 2 | 1–8（内部上限 8） |
| 验证并发 | `verification.concurrency` | 6 | 1–256 |
| 验证限速 | `verification.rate_limit_per_min` | 240 次/分 | 1–100000 |
| 每批验证数 | `verification.batch_size` | 5 | 1–1000 |
| 批间间隔 | `verification.batch_interval` | 200ms | `0s` 表示不留间隔 |
| 健康探测并发 | `management.probe_concurrency` | 8 | 2–1024 |

分批的含义：每批最多同时发起 `batch_size` 个验证（实际并发还受 `concurrency` 限制），**等这一批全部结束后**再等 `batch_interval` 进入下一批。慢节点会占住本批的名额，因此死节点多时总耗时约等于「批数 × 单节点超时」。

### 活跃连接让路

后台任务在代理繁忙时主动让路，避免抢占带宽与端口：

| 项目 | 配置项 | 默认 | 行为 |
|---|---|---|---|
| 抓取/验证让路阈值 | `verification.active_connection_limit` | 100 | 活跃代理连接达到阈值时**跳过本轮**，保留现有入池结果，下一分钟再试 |
| 健康探测让路阈值 | `management.probe_active_limit` | 100 | 达到阈值时先等最多 60s 找空窗，仍忙则跳过本轮，下个周期再试 |

- 只统计真实客户端的上游连接（池内拨号），不含验证与探测自身的拨号。
- 填 `0` 关闭对应让路。
- 手动「立即抓取并验证」不受抓取/验证让路限制；后台健康探测的让路对手动批量探测同样生效。

### 配置保存后的刷新

保存扩展配置不再立刻全量刷新，而是合并为 **30 秒后的一次**后台刷新（仍受让路与黑名单约束），连续调参不会叠加重试风暴。

## 启动顺序

```text
加载配置
  ↓
读取 extension_nodes.txt（上次验证通过的节点）参与首次建面
  ↓
启动管理面板 + 代理监听（秒级可用）
  ↓
后台执行首轮抓取 + 验证，完成后热更新
```

- 管理面板与代理入口**不再等待**首轮抓取/验证；上游很慢或死节点很多时，UI 仍是秒级可用。
- 首次部署且没有任何节点（无缓存、无内联/订阅节点）时，会同步执行一次**最多 2 分钟**的引导轮，避免「零节点导致构建失败」；拿到多少节点就先建多少。
- GeoIP 下载、最终建面发生在 UI 启动之后，只影响代理就绪时间，不影响面板。
- 行为变化：重启后先用缓存节点服务，新验证结果稍后热更新，期间节点集可能短暂偏旧。

## 调参建议

| 场景 | 建议 |
|---|---|
| 带宽紧张、在线连接多 | 降低 `verification.concurrency`（如 3）、`rate_limit_per_min`（如 120），提高 `batch_interval`（如 500ms）；必要时调低两个让路阈值（如 50） |
| 节点数量多、希望更快完成首轮 | 提高 `batch_size`（如 10–20）与 `concurrency`，`batch_interval` 保持 200ms 左右 |
| 死节点多、首轮太慢 | 降低 `verification.retries`（如 1）与 `timeout`（如 4s）；把 `blacklist_unreachable` 调大（如 24h）减少重启重测 |
| 首轮就需要完整验证 | 接受较长启动时间，或改用缓存预热（先跑一次完整刷新生成 `extension_nodes.txt`） |
| 同一端口多协议被误伤 | 拆分端口，或关闭 `blacklist_persist` 并缩短 TTL |

## 观测与排障

### 日志

每轮结束输出一行（stdout 与日志面板同时可见）：

```text
[extension] refresh done candidates=300 sources=fofa:300,free:0 admitted=19 admitted_by=fofa:19 deduped=0 rejected=timeout:18,unreachable:263
```

| 字段 | 含义 |
|---|---|
| `candidates` | 本轮参与验证的候选数（已完成端点归并） |
| `sources` | 各来源本轮的节点数（缓存来源也会计入） |
| `admitted` | 通过验证并入池的数量 |
| `deduped` | 来源结果合并时被去重的数量 |
| `rejected` | 拒绝原因分布；`cached_*` 表示命中黑名单跳过，`duplicate_endpoint` 表示端点归并 |

没有新数据或来源失败时输出：

```text
[extension] refresh skipped: provider mapping:fofa failed: ...
```

### API

- `GET /api/ext/status`：`candidates`、`admitted`、`blacklisted`、`outcomes`（每个来源的抓取状态）、`verification`（生效配置）。
- `GET /api/ext/rejects`：最近 200 条逐节点拒绝详情。
- `POST /api/ext/refresh`：立即抓取并验证（不受让路限制）。

### 常见问题

**启动很快但节点很少**

正常：首轮在后台跑，完成后自动热更新。看 `refresh done` 的 `admitted`，或 `/api/ext/status` 的 `last_refresh`。

**重启后仍然很慢**

检查 `data/ext_tested.json` 是否存在、`blacklist_persist` 是否为 `true`、TTL 是否已过期（默认不可达 6h）。首次部署本来就没有黑名单。

**同一节点反复被验证**

- 端口/协议写法变化不影响端点键，但**端口不同就是不同端点**；
- 检查 `blacklist_timeout` 是否为 `0s`（等于关闭该原因的拉黑）；
- 手动严格验证不读写该黑名单。

**入池数量骤减**

看 `refresh done` 的 `rejected` 分布与 `/api/ext/rejects`；常见原因是目标站点对验证出口返回 403/429，或 `min_score` 调高。

**分池用户突然全部走默认池**

分池节点的 tag 不在新一轮结果里（订阅刷新改名）或全部被黑名单拉黑；此时按分池 `fallback` 处理，见 [账号与分池](./account-pools.md)。

## 配置速查

```yaml
extension:
  enabled: true
  cache_file: extension_nodes.txt      # 验证通过节点的缓存，参与启动首建面

  mapping:
    concurrency: 2                     # 与 freepool 取较小值作为抓取并发

  verification:
    enabled: true
    concurrency: 6
    batch_size: 5
    batch_interval: 200ms
    rate_limit_per_min: 240
    timeout: 8s
    retries: 3
    recheck_interval: 10m
    active_connection_limit: 100       # 0 = 不让路
    blacklist_timeout: 10m
    blacklist_unreachable: 6h
    blacklist_score: 1h
    blacklist_hard: 24h
    blacklist_persist: true

management:
  probe_concurrency: 8
  probe_active_limit: 100              # 0 = 不让路
```

## 相关文档

- [账号与分池](./account-pools.md)
- [会话路由使用指南](./session-routing.md)
- [配置持久化排障](./troubleshooting-persistence.md)
