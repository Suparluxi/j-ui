# J-UI

[简体中文](README.md) · [English](README.en.md) · [更新日志](CHANGELOG.md)

**一屏掌控个人海外基础设施与 sing-box 代理。**

J-UI v2.0 是一个轻量级、自托管的个人海外基础设施控制台：它将 **sing-box 代理节点管理**、**万能 UA 自适应订阅**、**多机纯探针与流量账本**、**业务心跳监控** 以及 **Telegram / Webhook 主动告警** 全部收敛进一屏锁定视口的单页工作台。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/readme/dashboard-dark.png">
  <img alt="J-UI v2.0 单页控制台" src="docs/images/readme/dashboard-light.png">
</picture>

## 核心特性

### 1. 单屏三列控制台

采用 12 列三行锁定视口桌面布局，集中呈现流量与订阅、我的节点、服务器机群、业务心跳、分流与出口、实时网络趋势与运行动态七大模块。支持浅色 / 深色双主题与中英双语即时切换，无抽屉、无多层跳转；窄屏与移动端自动转为紧凑卡片流，所有操作按钮遵循默认无边框规范。

### 2. 9 种入站协议，自动生成安全配置

一键创建常用的 **Reality + Hysteria2** 组合，也可单独配置 **TUIC、Trojan、gRPC-Reality、AnyTLS、AnyTLS-Reality、VLESS-WS** 与 **固定域名 Argo**。端口、UUID、密码、密钥、证书与推荐参数均由系统自动生成，同时保留按需微调能力。每次变更都会执行 `sing-box check`、原子替换与健康检查，失败自动回滚。

![节点创建流程](docs/images/readme/node-workflow.svg)

### 3. 万能 UA 自适应订阅与浏览器状态页

只需一条 `/sub/{token}` 订阅地址，系统会根据客户端 `User-Agent` 自动返回 **Clash / Mihomo YAML**、**sing-box JSON**、**Shadowrocket**、**v2rayN** 或 **Base64** 格式（仍完整兼容 `?format=` 与 `?profile=global` 参数），并下发标准 `Subscription-Userinfo`、`Profile-Title` 与 `Vary` 响应头，客户端原生展示本月已用流量与重置日期。

直接在浏览器中打开订阅链接时，会渲染带严格 per-request **CSP nonce** 与暗色模式适配的只读状态页，展示流量进度、重置日期、可用节点数、一键复制与各客户端格式直链。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/readme/sub-status-dark.png">
  <img alt="J-UI 浏览器订阅状态页" src="docs/images/readme/sub-status-light.png" width="460">
</picture>

### 4. 多机纯探针与流量账本

首页「服务器机群」通过独立零依赖的 **`j-ui-agent`**（仅使用 Go 标准库编译，常驻内存约 **5–8 MB**）以 **单向 HTTPS 主动上报** 方式接入其他 VPS。统一展示在线状态、CPU / 内存 / 磁盘、实时网速、跨重启月度流量（支持账单重置日、计费模式、月配额与一键校准）、到期倒计时及远端 `systemd` 服务状态。

> **安全边界说明**：「服务器机群」坚持**纯探针 + 资产账本**定位——主控不保存任何被控机 SSH 私钥，被控机无需开放额外入站端口，也不提供远程命令下发或 Web SSH。

### 5. 业务心跳与主动告警推送

- **业务心跳监控**：支持 **HTTPS**（自动提取 TLS 证书剩余天数，≤ 7 天降级预警）、**TCP** 与本机/远程 **`systemd`** 探针，后台并发调度，异常项自动置顶，支持手动立即检测。
- **Telegram Bot 与 HMAC 签名 Webhook**：系统设置内置「告警通知」页签，覆盖 5 类核心事件（业务心跳故障/恢复、TLS 证书临期/续签、远程服务器离线/恢复、月流量达 80% / 95%、静态代理出口探活失败/恢复）。支持冷却时间去重、等级升级即时提醒、恢复秒推以及「发送测试通知」连通性校验。

### 6. 静态代理隔离出口与 AI 落地分流

- **静态代理出口**：节点可绑定手动 SOCKS5 / HTTP CONNECT 上游代理，创建前自动核验真实出口 IP 并加密保存凭据；上游异常时保持阻断，绝不静默回退到 VPS 原生出口。
- **AI 落地机分流**：支持配置独立落地机，通过 Reality 第二跳按规则集分流指定目标流量。
- **原生出站策略与分流规则**：支持 `prefer_ipv4`（默认）、`ipv4_only` 与 `as_is` 策略减少双栈 IPv6 漂移；可在面板维护强制直连 / 代理域名与代理通道 QUIC 开关，并实时预览 Clash YAML。

![隔离出口与落地分流](docs/images/readme/residential-exit.svg)

### 7. 固定域名 Argo 备用入口

J-UI 集成固定域名 Cloudflare Tunnel，不依赖重启后易变的临时域名。提供受限 API Token 与自有子域名后，系统自动创建 Tunnel、DNS、回源规则与本机服务并完成公网端到端核验，作为公网直连入口异常时的备用通道。

[固定域名 Argo 图文教程](docs/argo-quickstart.zh-CN.md)

![Argo 固定域名连接](docs/images/argo/traffic-flow.svg)

## 架构与资源占用

| 组件 | 定位 | 典型常驻内存 | 网络方向 | 权限与隔离 |
| --- | --- | --- | --- | --- |
| **主控 `j-ui` + `sing-box 1.14.6`** | 管理面板、订阅服务、代理核心、SQLite 持久化与心跳调度 | **实测约 14 MB**（适用 1C 512M 机器） | 入站仅需面板（HTTPS）与节点端口 | Cookie + CSRF、受限文件权限、`sing-box check` 原子回滚 |
| **探针 `j-ui-agent`** | 被控机指标与 `systemd` 状态采集上报 | **cgroup 实测约 5.6 MB**（零第三方依赖） | **单向出站 HTTPS**（无需入站端口） | Bearer Token 仅存 SHA-256 哈希、systemd 沙箱限额（32M / 10% CPU） |

> **`v2.0.0` 双机生产实测**：在 1C 512M 主控机上由 `v1.2.0` 原地升级至 `v2.0.0`（约 11s 完成，原有节点与同机服务持续在线，`j-ui` RSS 约 **14.3 MB**）；远程 Linux 被控机运行 `j-ui-agent 2.0.0` 每 15s 单向 HTTPS 上报，systemd cgroup 实测内存约 **5.6 MB**（上限 `32 MB`），面板已正常亮绿灯并实时展示系统资源与流量。

### 设计边界（刻意不做）

为了保证低配置 VPS 的长期稳定与最小攻击面，J-UI v2.0 明确**不做**：

- 不保存被控机 SSH 私钥，不提供 Web SSH、远程终端或远程命令下发；
- 不在磁盘持久化秒级/分钟级高频监控历史曲线（避免写爆小容量硬盘）；
- 不面向多租户计费或公共机场分发场景。

## 运行环境

- Debian 11 / 12 或 Ubuntu 22.04 / 24.04
- Linux `amd64` 或 `arm64`
- systemd；主控建议至少 **1 核 CPU、512 MB 内存**

Release 归档内置并校验指定的 `sing-box` 稳定版本（`1.14.6`），同时提供独立打包的 `j-ui-agent` 二进制。升级失败时自动恢复旧核心与配置。

## 安装指南

### 安装主控（J-UI Hub）

以 `root` 运行：

```bash
curl -fsSL https://raw.githubusercontent.com/Suparluxi/j-ui/main/scripts/install.sh -o /tmp/j-ui-install.sh && bash /tmp/j-ui-install.sh
```

安装器会完成依赖、sing-box、systemd、防火墙与数据初始化，并引导配置语言、公网 IPv4、节点起始端口、SSL、管理员账号密码及可选 BBR + FQ，最后输出管理地址与初始登录信息。

### 接入被控机（`j-ui-agent`）

在面板「服务器机群」添加服务器后，复制一键安装命令并在目标 VPS 以 `sudo` 执行（也可指定 `--version` 或卸载）：

```bash
curl -fsSL https://github.com/Suparluxi/j-ui/releases/latest/download/j-ui-agent-install.sh | sudo bash -s -- --hub-url https://panel.example.com --token <agent-token>
sudo bash install-agent.sh --uninstall
```

### 可选：配置固定域名 Argo

```bash
j-ui argo
```

## 管理命令

```text
j-ui                 打开交互式管理菜单
j-ui status          查看服务状态
j-ui info            查看面板、核心与网络信息
j-ui log             查看面板与 sing-box 日志
j-ui restart         重启面板，不重启服务器
j-ui reset-password  重置管理员密码
j-ui ssl             申请或更新节点证书
j-ui argo            配置固定域名 Argo
j-ui backup [路径]   创建备份
j-ui restore <备份>  恢复备份
j-ui update          更新 J-UI
j-ui uninstall       卸载 J-UI
```

卸载时可选择保留数据库与配置，或完整清除 J-UI 管理的程序、服务、配置、密钥、运行数据与备份。

## 安全设计

- Session Cookie 启用 `HttpOnly` 与 `SameSite=Strict`，状态修改强制校验 CSRF Header。
- 登录失败按来源 IP 限速，修改密码后立即撤销全部历史会话。
- 数据库、实例密钥、环境文件、备份及 Tunnel Token 使用受限权限（`0600` / `0700`）。
- 静态代理凭据、Telegram Bot Token 与 Webhook 密钥经实例密钥加密存储，绝不写入日志或向前端回显明文。
- Agent Token 仅在创建或重置时明文展示一次，数据库仅存 **SHA-256 哈希**；`/api/v1/agent/report` 按来源 IP + Token 限流。
- Webhook 支持 `X-JUI-Signature-256` **HMAC-SHA256** 签名并拒绝 HTTP 重定向（防 SSRF 跳转与密钥泄露）。
- 浏览器访问 `/sub/{token}` 返回的只读状态页使用每请求 **CSP nonce** 与 `X-Robots-Tag: noindex, nofollow`，禁止 `unsafe-inline`。
- 调用 `systemctl` 等特权命令一律使用固定参数数组并做严格名称校验，禁止任何 shell 拼接。
- 正式部署请启用 HTTPS 并限制云防火墙访问范围；备份包含实例密钥与加密凭据，请妥善保管。

## 开发与测试

```bash
npm --prefix web install
npm --prefix web test
npm --prefix web run build
npm --prefix web run test:e2e
go test ./...
go vet ./...
bash -n scripts/*.sh
```

在无 `sing-box` 或无 `root` 的开发环境中运行服务端时，可设置临时 `JUI_DATA_DIR`、`JUI_CONFIG_DIR` 与 `JUI_ENGINE_MODE=mock`。贡献规范见 [AGENTS.md](AGENTS.md)。

## 许可证与使用边界

J-UI 采用 [MIT License](LICENSE) 开源发布。你可以自由使用、修改、分发和再许可 J-UI，但须保留版权与许可声明。第三方组件继续适用各自的许可证，详见[第三方软件声明](THIRD_PARTY_NOTICES.md)。

J-UI 仅用于管理使用者自行控制或已获明确授权的服务器，不提供公共节点或托管代理服务。请勿用于未授权访问、攻击、欺诈、规避平台规则或其他违法活动。完整条款见[法律与使用声明](LEGAL_NOTICE.md)。

Copyright © 2026–2027 J-UI contributors.
