# J-UI

[简体中文](README.md) · [English](README.en.md) · [Changelog](CHANGELOG.md)

**Your personal overseas infrastructure and sing-box console in a single screen.**

J-UI v2.0 is a lightweight, self-hosted console for personal servers. It brings **sing-box node management**, **UA-adaptive universal subscriptions**, a **pure one-way multi-VPS probe & billing ledger**, **business service heartbeats**, and **active Telegram / Webhook alerts** into one locked-viewport single-page workspace.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/readme/dashboard-en-dark.png">
  <img alt="J-UI v2.0 single-page console" src="docs/images/readme/dashboard-en-light.png">
</picture>

## Core Features

### 1. Single-Screen 3-Column Console

A locked-viewport 12-column, 3-row desktop grid consolidates **Traffic & Subscription**, **My Nodes**, **Server Fleet**, **Service Heartbeats**, **Routing & Exits**, **Live Network Trend**, and **Activity** into one place. Switch seamlessly between light/dark themes and English/Chinese with no drawers or deep page nesting. Narrow and mobile screens automatically reflow into compact cards, and action buttons stay borderless by default.

### 2. Nine Inbound Protocols with Safe Defaults

Create **Reality + Hysteria2** together in one click, or configure **TUIC, Trojan, gRPC-Reality, AnyTLS, AnyTLS-Reality, VLESS-WS**, and **fixed-domain Argo** individually. Ports, UUIDs, passwords, keys, certificates, and recommended parameters are auto-generated while remaining editable. Every change runs `sing-box check`, atomic replacement, and health checks with automatic rollback on failure.

![Node creation workflow](docs/images/readme/node-workflow.en.svg)

### 3. Universal UA-Adaptive Subscription & Browser Status Page

A single `/sub/{token}` URL inspects the client's `User-Agent` to return **Clash / Mihomo YAML**, **sing-box JSON**, **Shadowrocket**, **v2rayN**, or **Base64** automatically (explicit `?format=` and `?profile=global` parameters remain 100% supported). Responses include `Subscription-Userinfo`, `Profile-Title`, and `Vary` headers so clients render monthly usage and reset dates natively.

Opening the URL in a web browser renders a read-only status card protected by a per-request **CSP nonce** with automatic dark mode, displaying traffic progress, next reset date, active node count, one-click copy, and direct format links.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/readme/sub-status-en-dark.png">
  <img alt="J-UI browser subscription status page" src="docs/images/readme/sub-status-en-light.png" width="460">
</picture>

### 4. Multi-Node Pure Probe & Billing Ledger

**Server Fleet** connects additional VPS hosts using the standalone, zero-dependency **`j-ui-agent`** (Go standard library only, ~**5–8 MB RSS**) over **one-way outbound HTTPS**. View live online state, CPU / memory / disk, transfer speeds, reboot-safe monthly traffic (custom reset day, billing mode, quota, and one-click calibration), expiry countdowns, and remote `systemd` unit states.

> **Security boundary**: Server Fleet is intentionally a **pure probe + asset ledger**. The hub never stores SSH private keys for managed hosts, managed hosts require no extra inbound ports, and there is no remote command execution or Web SSH.

### 5. Service Heartbeats & Active Alerts

- **Service Heartbeats**: Probe **HTTPS** (extracts TLS certificate days remaining and degrades at ≤ 7 days), **TCP**, and local/remote **`systemd`** units with bounded background concurrency, unhealthy-first sorting, and on-demand manual checks.
- **Telegram Bot & Signed Webhooks**: Configure active notifications under **Settings → Alerts** for 5 core event types (heartbeat down/recovery, TLS cert expiring/renewed, remote server offline/recovery, monthly traffic at 80% / 95%, and static proxy exit failure/recovery). Includes cooldown deduplication, warning-to-critical escalation, instant recovery notices, and a built-in test trigger.

### 6. Fail-Closed Upstream Exits & AI Landing Routing

- **Static Proxy Exits**: Bind inbound nodes to manual SOCKS5 or HTTP CONNECT upstream proxies with pre-creation exit IP verification and encrypted credentials. Bound exits fail closed without silently falling back to the VPS native route.
- **AI Landing Routing**: Route targeted rule sets through a dedicated landing server over a Reality second hop.
- **Native Outbound IP Strategy & Custom Rules**: Toggle `prefer_ipv4` (default), `ipv4_only`, or `as_is` to curb dual-stack IPv6 drift. Manage forced direct/proxy domains and QUIC blocking directly in the UI with live Clash YAML preview.

![Isolated upstream exits and landing routing](docs/images/readme/residential-exit.en.svg)

### 7. Fixed-Domain Argo Backup Entry

J-UI configures a fixed-domain Cloudflare Tunnel instead of volatile temporary URLs. Using a scoped API Token and your own subdomain, it creates the Tunnel, DNS record, origin rules, and local service, then performs an end-to-end public check as a backup entry when direct access is disrupted.

[Illustrated Argo guide](docs/argo-quickstart.en.md) · [中文图文教程](docs/argo-quickstart.zh-CN.md)

![Fixed-domain Argo path](docs/images/argo/traffic-flow.en.svg)

## Architecture & Resource Footprint

| Component | Role | Typical RSS | Network Direction | Isolation |
| --- | --- | --- | --- | --- |
| **Hub (`j-ui` + `sing-box 1.14.6`)** | Web console, subscriptions, proxy core, SQLite state & probe scheduler | **~14 MB measured** (runs comfortably on 1 vCPU / 512 MB) | Inbound panel HTTPS + node ports only | Cookie + CSRF, restricted file perms, atomic `sing-box check` rollback |
| **Agent (`j-ui-agent`)** | Lightweight remote host metrics & `systemd` unit reporter | **~5.6 MB cgroup measured** (Go stdlib only) | **One-way outbound HTTPS** (no inbound port) | SHA-256 hashed Bearer token, systemd sandbox (`32M` cap / `10%` CPU) |

> **`v2.0.0` two-VPS production verification**: Upgraded in place from `v1.2.0` to `v2.0.0` on a `1 vCPU / 512 MB` hub (~11s, existing nodes and co-located services stayed online, `j-ui` RSS **~14.3 MB**). A remote Linux host running `j-ui-agent 2.0.0` reports every 15s over one-way outbound HTTPS at **~5.6 MB** systemd cgroup memory (`32 MB` cap), showing live green status, metrics, and traffic on the dashboard.

### Intentional Non-Goals

To stay reliable on small VPS instances with a minimal attack surface, J-UI v2.0 deliberately does **not** include:

- SSH key storage, Web SSH terminals, or remote command execution on managed hosts;
- High-frequency disk-heavy time-series history storage;
- Multi-tenant billing or public proxy distribution features.

## Requirements

- Debian 11 / 12 or Ubuntu 22.04 / 24.04
- Linux `amd64` or `arm64`
- systemd; at least **1 vCPU and 512 MB RAM** recommended for the hub

Release bundles include and checksum-verify the pinned stable `sing-box` binary (`1.14.6`) alongside standalone `j-ui-agent` packages. Failed upgrades automatically restore the previous core and configuration.

## Installation

### Hub (J-UI)

Run as `root`:

```bash
curl -fsSL https://raw.githubusercontent.com/Suparluxi/j-ui/main/scripts/install.sh -o /tmp/j-ui-install.sh && bash /tmp/j-ui-install.sh
```

The installer sets up dependencies, sing-box, systemd, firewall rules, and initial data, then guides you through language, public IPv4, starting node port, SSL, administrator credentials, and optional BBR + FQ.

### Remote Probe (`j-ui-agent`)

After adding a server in **Server Fleet**, copy the one-click install command and run it with `sudo` on the target host (supports `--version` and `--uninstall`):

```bash
curl -fsSL https://github.com/Suparluxi/j-ui/releases/latest/download/j-ui-agent-install.sh | sudo bash -s -- --hub-url https://panel.example.com --token <agent-token>
sudo bash install-agent.sh --uninstall
```

### Optional: Fixed-Domain Argo

```bash
j-ui argo
```

## Management Commands

```text
j-ui                 Open the interactive management menu
j-ui status          Show service status
j-ui info            Show panel, core, and network information
j-ui log             Show panel and sing-box logs
j-ui restart         Restart the panel, not the server
j-ui reset-password  Reset the administrator password
j-ui ssl             Issue or renew node certificates
j-ui argo            Configure fixed-domain Argo
j-ui backup [path]   Create a backup
j-ui restore <file>  Restore a backup
j-ui update          Update J-UI
j-ui uninstall       Uninstall J-UI
```

The uninstaller can preserve the database and configuration or remove all J-UI-managed binaries, units, config, keys, runtime data, and backups.

## Security Design

- Session cookies set `HttpOnly` and `SameSite=Strict`; state-changing requests require a CSRF header.
- Login failures are rate-limited by source IP, and password changes revoke all active sessions.
- Database, instance key, environment files, backups, and Tunnel tokens use restricted permissions (`0600` / `0700`).
- Static proxy credentials, Telegram Bot Tokens, and Webhook secrets are encrypted at rest with the instance key and never logged or echoed back in plaintext.
- Agent tokens are returned only once on creation or reset and stored exclusively as **SHA-256 hashes**; `/api/v1/agent/report` is rate-limited per IP + token.
- Webhooks sign payloads with `X-JUI-Signature-256` (**HMAC-SHA256**) and refuse HTTP redirects.
- The `/sub/{token}` browser status card uses a per-request **CSP nonce** and `X-Robots-Tag: noindex, nofollow` with no `unsafe-inline`.
- Privileged commands such as `systemctl` always use fixed argument arrays with strict unit-name validation—never shell interpolation.
- Enable HTTPS and restrict firewall access in production. Treat backups as sensitive data because they contain credentials and the instance key.

## Development & Testing

```bash
npm --prefix web install
npm --prefix web test
npm --prefix web run build
npm --prefix web run test:e2e
go test ./...
go vet ./...
bash -n scripts/*.sh
```

Without `sing-box` or root, set temporary `JUI_DATA_DIR`, `JUI_CONFIG_DIR`, and `JUI_ENGINE_MODE=mock`. See [AGENTS.md](AGENTS.md) for repository conventions.

## License & Acceptable Use

J-UI is released under the [MIT License](LICENSE). You may use, modify, distribute, and relicense it while preserving copyright and license notices. Third-party components remain subject to their own licenses; see [Third-Party Notices](THIRD_PARTY_NOTICES.md).

J-UI is intended only for servers controlled by the user or explicitly authorized for their use. It does not provide public nodes or a hosted proxy service. Do not use it for unauthorized access, attacks, fraud, evasion of platform rules, or any unlawful activity. See the [Legal and Acceptable Use Notice](LEGAL_NOTICE.md).

Copyright © 2026–2027 J-UI contributors.
