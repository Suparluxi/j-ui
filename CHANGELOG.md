# 更新日志（Changelog）

本文件记录 J-UI 的版本变更历史，版本号遵循语义化版本规范。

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
