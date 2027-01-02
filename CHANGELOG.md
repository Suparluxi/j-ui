# 更新日志（Changelog）

本文件记录 J-UI 的版本变更历史，版本号遵循语义化版本规范。

## [v2.1.0] - 2027-01-02

### 新增
- **VPS 详细信息弹窗与服务商官网直达**：点击首页「服务器机群」中任意服务器（含本机主控与远程被控机）名称区域即可打开 VPS 详细信息弹窗，实时展示 CPU/内存/磁盘/网速、服务商名称、**「打开官网 ↗」**直达链接（仅允许 `http://`/`https://`，`target="_blank" rel="noopener noreferrer"`）、公网地址与 IPv4/IPv6 一键复制、CPU 型号与核数、内核/架构/虚拟化、月度与历史累计流量、关联 `systemd` 服务及业务心跳。
- **本机与远程服务商元信息持久化**：SQLite schema 迁移至 **v13**（幂等迁移），为 `remote_servers` 新增 `provider`、`provider_url` 字段并同步升级备份校验上限；新增 `GET/PUT /api/v1/fleet/local` 维护本机主控的服务商、官网链接、到期日与备注。
- **硬件与网络参数自动采集**：主控端 `internal/monitor` 与远程探针 `j-ui-agent` 同步自动采集 `cpuModel`、`cpuCores`、`virtualization`（DMI + cgroup）、`ipv4`、`ipv6`，无需手动填写硬件规格。

### 性能优化
- **首屏 1-RTT 聚合加载**：新增 `GET /api/v1/bootstrap`（`Cache-Control: no-store`），将首屏语言、登录态与仪表盘 14 项数据合并为单次请求，大幅降低高延迟/Cloudflare 代理链路下的首屏加载等待。
- **HTTP Gzip 压缩与静态资源强缓存**：新增池化 `gzip` 响应压缩中间件（自动跳过 SSE `/api/v1/events`、备份归档与 `HEAD`/`Range` 请求并补充 `Vary: Accept-Encoding`）；对 Vite 哈希资源 `/assets/*` 下发 `Cache-Control: public, max-age=31536000, immutable`，`index.html` 保持 `no-store`。
- **249 面国旗按需拆包**：主包仅同步内联 24 个常见 VPS 地区国旗，其余 225 面冷门国旗拆为独立懒加载 chunk（展开国家选择器或渲染冷门地区时按需加载），主 JS 体积从 `461.5 kB` 降至 `321.15 kB`（gzip `102.49 kB`）。

## [v2.0.1] - 2027-01-02

### 修复与优化
- **补全全部 249 个国家/地区 SVG 国旗**：接入 MIT 许可、零传递依赖的 `country-flag-icons@1.6.22`（`country-flag-icons/string/3x2`），消除 `GM`、`GN`、`GP`、`GQ`、`GS` 等 170 个地区的灰色地球占位回退；异常输入（空值、未知代码及原型/模块键）安全回退至 3:2 地球图标。
- **比例与视觉细节优化**：保留每面旗帜原始 `viewBox` 并统一为标准 3:2 尺寸（`18px × 12px`），补充暗色模式边框与背景对比度，调整下拉框左侧内边距（`40px` → `42px`）以保持图标与文字间距一致。
- **清理遗留资源与声明**：移除不再使用的旧版 `TwemojiCountryFlags.woff2` 及遗留 SVG/声明文件，清除 `DropdownField.vue` 中失效字体引用，并将 `THIRD_PARTY_NOTICES.md` 更新为 `country-flag-icons`（MIT License）。
- **测试覆盖**：新增 `CountryFlag.test.ts` 校验全部 249 个代码无回退、无 `style`/`id`/`url(#...)`/`<script>`/`<text>`（兼容 CSP 与无 DOM ID 冲突）及异常键安全回退；强化 `web/e2e/smoke.mjs` 断言全部 249 项均无回退且 `GM`/`GN`/`GP`/`GQ`/`GS` 渲染内联 SVG。

## [v2.0.0] - 2027-01-02

### 重大升级与全新界面（Major UI Overhaul）
- **锁定视口单页控制台**：重构为 12 列三行桌面端单页工作台（流量与订阅、我的节点、服务器机群、业务心跳、分流与出口、实时网络趋势、运行动态），浅色 / 深色双主题统一设计令牌（覆盖节点配置弹窗、AI 落地分流、系统设置与国家 SVG 国旗图标），桌面端无需整页杂乱滚动，窄屏与移动端自动切换为卡片流布局。

### 新增
- **多机纯探针与资产账本（Multi-Node Probe & Fleet Ledger）**：保持安全优先的**纯探针定位**——采用单向 HTTPS 主动上报，主控不保存任何被控机 SSH 私钥、被控机无需开放额外入站端口、无远程控制面或命令下发。
  - 新增仅依赖 Go 标准库的零依赖独立二进制 **`j-ui-agent`**（常驻内存约 5–8 MB），采集 CPU、负载、内存、磁盘、主公网网卡流量与主控下发的 `watchUnits`（`systemd` 状态），失败时指数退避（15s → 30s → 60s）且日志绝不输出 Token；同步提供 `deploy/j-ui-agent.service`、`scripts/install-agent.sh` 及 GitHub Release 双端打包。
  - 首页「服务器机群」统一展示本机与远程节点在线状态、系统资源、跨重启月度流量与一次性校准、实时网速、到期倒计时与远程服务状态。
  - 新增 `POST /api/v1/agent/report`（Bearer Token 鉴权、数据库仅存 SHA-256 哈希、按来源 IP + Token 限流）、全套 `/api/v1/fleet/*` 管理接口及 SSE `event: fleet` 实时推送。
- **业务心跳监控（Service Heartbeats）**：支持 `http`（含 HTTPS TLS 证书剩余天数提取与 ≤ 7 天降级预警）、`tcp` 与本机/远程 `systemd` 探针，后台 10s 调度、最大并发 4，支持手动立即检测与异常项置顶。
- **主动告警推送引擎（Telegram Bot + 签名 Webhook）**：系统设置新增「告警通知」页签，覆盖 5 类核心事件（业务心跳故障/恢复、TLS 证书 ≤ 7 天预警与续签恢复、远程服务器离线/恢复、月流量达 80%/95%、静态代理出口探活失败/恢复）。凭据经实例密钥加密存储且绝不回显或写入日志；支持 `X-JUI-Signature-256` HMAC-SHA256 验签与重定向拒绝、冷却去重、warning → critical 升级提醒、恢复秒推及「发送测试通知」连通性校验。
- **万能订阅 User-Agent 自适应与浏览器状态页**：`GET /sub/{token}` 在未指定 `?format=` 或传 `?format=auto` 时按客户端 `User-Agent` 自动返回 Clash/Mihomo YAML、sing-box JSON、Shadowrocket、v2rayN 或 Base64（保留 `?format=` 100% 向后兼容），下发标准 `Subscription-Userinfo`、`Profile-Title` 与 `Vary` 响应头；直接在浏览器打开订阅地址时渲染带每请求 CSP nonce 与暗色模式适配的只读状态页（展示本月流量进度、重置日、可用节点数、一键复制与指定格式下载）。

### 优化
- **流量与订阅卡片 / 二维码弹窗**：默认首选新增「自动 / Auto」万能订阅项，保留 Clash 分流、Clash 全局、小火箭、v2rayN、sing-box 五种显式快捷入口及实时 YAML 预览。
- **设置弹窗与交互细节**：操作按钮保持默认无边框规范，节点表单与 AI 落地分流弹窗全面接入统一设计变量，国家选择器升级为内联 SVG 国旗。

### 数据库与升级说明
- SQLite schema 迁移至 **v12**，新增 `remote_servers` 与 `service_monitors` 表；告警配置经加密存放在 `system_settings`（无需额外建表）；备份/恢复校验上限同步升至 v12。
- 支持从 `v1.2.0` 平滑升级，原有节点、订阅 Token 与历史流量累计自动保留。

### 发版与实测验证
- **`v2.0.0` Release 已发布**：包含 `j-ui` 与 `j-ui-agent` 的 `linux/amd64` / `linux/arm64` 归档及一键安装脚本，完整通过 GitHub Actions 前端构建/单测/Playwright E2E、Go 单测、`sing-box 1.14.6` 与 `Mihomo 1.19.29` 配置校验及 `arm64` 冒烟校验。
- **双机生产环境实测**：在一台 1C 512M 低配主控机上由 `v1.2.0` 原地平滑升级至 `v2.0.0`（耗时约 11s，原有节点与同机服务保持在线，主控 `j-ui` 常驻内存约 **14.3 MB**），并在远程 Linux 被控机部署 `j-ui-agent 2.0.0`（单向出站 HTTPS 每 15s 稳定上报，systemd cgroup 实测内存约 **5.6 MB**，上限 `32 MB`），面板实时展示在线状态、系统资源与流量。

## [v1.2.0] - 2026-12-30

### 重大变更
- **彻底移除 VPNGate 模块**：删除低稳定性、高风控的免费 VPNGate 公共隧道模块（含 `internal/vpngate`、`internal/netns`、`internal/socksbridge`、`internal/tundns`、相关 API/UI 以及安装脚本中的 `openvpn` 依赖），数据库迁移 v11 自动清理历史临时记录；保留并优化**静态 SOCKS5 / HTTP 代理出口**与 **AI 落地机分流**功能。

### 新增
- **持久化月度流量监控与校准**：基于 `/proc/net/route` 自动识别主公网网卡，每分钟增量落盘 SQLite（服务退出前强制刷盘），跨 VPS 重启不丢失统计；支持配置账单重置日（1-28 日）、计费方式（双向 / 仅出站 / 取大值）、月度配额进度条，以及填入服务商后台数值进行一键基线校准（`GET/PUT /api/v1/settings/traffic`）。
- **原生出站 IPv4/IPv6 策略切换**：新增 `prefer_ipv4`（默认）、`ipv4_only` 与 `as_is` 策略（`GET/PUT /api/v1/settings/outbound-strategy`），基于 `sing-box 1.14` 原生 `domain_resolver` 仅作用于 `native` 出站，避免双栈 IPv6 漂移导致平台风控。
- **订阅自定义分流规则与 YAML 预览**：新增 `GET/PUT /api/v1/settings/subscription-rules`，支持在面板直接维护强制直连域名、强制代理域名与代理通道 QUIC 开关，并自动同步至 Clash `rules`、`fake-ip-filter` 与 `nameserver-policy`；订阅链接弹窗新增 Clash 配置实时预览与一键复制。

### 优化
- **界面与移动端体验**：保持原有日/夜间视觉风格与无边框按钮规范，精简系统状态卡片与静态代理出口模块（新增单行出口检测按钮与地理/ASN 展示），优化窄屏移动端弹窗与流量卡片排版。

## [v1.1.15] - 2026-12-30

### 变更与修复
- **Clash / Mihomo 订阅**：在 `split` 与 `global` 订阅模板中显式添加 `GLOBAL` 策略组，默认首项指向 `PROXY`（其后依次为 `AUTO`、各节点与 `DIRECT`），避免客户端切换全局模式时落入 Mihomo 自动生成的 `GLOBAL -> DIRECT` 默认直连行为。
- **测试**：为订阅单测补充 `GLOBAL` 策略组存在性及默认项指向 `PROXY` 的断言校验。

## [v1.1.14] - 2026-12-23

### 修复
- **Clash 分流模板**：移除会误伤国内应用 HTTPDNS 与 SDK 的 `GEOSITE,category-ads-all,REJECT` 规则，并为字节系国内常用域名补充直连规则，修复部分国内桌面/移动应用联网异常问题。

## [v1.1.13] - 2026-12-11

### 修复
- **Clash 分流模板**：将 Google Play 与 `google-cn` 相关域名及解析路由至代理，修复规则模式下 Google Play 下载速度异常问题。

## [v1.1.12] - 2026-12-05

### 修复
- **证书续签**：`scripts/ssl.sh` 改用 `certbot --deploy-hook`，仅在证书实际续签成功后重载服务，避免每 12 小时定时检查无条件重启 `sing-box`。
- **Clash 分流模板**：将代理通道 QUIC（UDP 443）拦截策略由 `REJECT-DROP` 改为即时 `REJECT`，缩短客户端回退 TCP/HTTPS 时的连接等待时间。

## [v1.1.11] - 2026-11-30

### 修复
- **自更新脚本**：修复 `scripts/update.sh` 跨 `sing-box` 版本升级时的版本校验逻辑，从目标版本发布归档读取期望的 `sing-box` 版本号。

## [v1.1.10] - 2026-11-30

### 新增
- **Clash / Mihomo 订阅**：新增防 DNS 泄露分流订阅模板（支持 TUN 严格路由、AI 与境外域名优先代理及国内直连分流），并在面板支持订阅模式切换。

## [v1.1.9] - 2026-11-30

### 优化与升级
- 优化网络栈与协议默认参数。
- 内置 `sing-box` 核心升级至 `1.14.6`。

## [v1.1.8] - 2026-10-31

### 升级
- 内置 `sing-box` 核心升级至 `1.14.4`。

## [v1.1.7] - 2026-09-30

### 修复
- 优化升级流程，在更新期间保持代理服务在线。
