# J-UI

[简体中文](README.md) · [English](README.en.md)

**Easy subscription. Simple control.**

J-UI is a lightweight, self-hosted sing-box management panel for a single Linux VPS. It focuses on what individual users need most—node creation, subscriptions, monitoring, and upstream exits—automating complex settings without removing advanced control.

![J-UI overview](docs/images/readme/overview.en.svg)

## Why J-UI

### Choose a protocol instead of writing configuration from scratch

Create common Reality, Hysteria2, and TUIC nodes together, or configure Trojan, gRPC-Reality, AnyTLS, AnyTLS-Reality, VLESS-WS, and fixed-domain Argo individually. J-UI generates ports, UUIDs, passwords, keys, certificates, and recommended settings while keeping advanced options available.

![Node creation workflow](docs/images/readme/node-workflow.en.svg)

### One subscription for your everyday clients

Export standard Base64, v2rayN, Shadowrocket, Mihomo/Clash YAML, and sing-box JSON subscriptions with matching QR codes. There is no need to rebuild the same node list for every client.

### Persistent monthly traffic and native outbound IP strategy

The dashboard brings CPU, memory, disk, reboot-safe monthly traffic on the primary interface, uptime, node, and sing-box status together. Traffic counters persist to SQLite every minute with configurable billing reset day, billing mode, monthly quota, and one-click calibration. Native outbound resolution supports `prefer_ipv4` (default), `ipv4_only`, and `as_is` to prevent dual-stack IPv6 drift. Every change passes `sing-box check`, atomic replacement, and health checks with automatic rollback.

### Fixed-domain Argo as a backup entry

J-UI uses a fixed-domain Cloudflare Tunnel instead of a temporary address that may change after restart. With a restricted API Token and a user-owned subdomain, it creates the Tunnel, DNS record, origin rules, and local service, then performs an end-to-end public check. This provides an authorized backup path when the public entry to user-owned infrastructure is unavailable.

[Illustrated Argo guide](docs/argo-quickstart.en.md) · [中文图文教程](docs/argo-quickstart.zh-CN.md)

![Fixed-domain Argo path](docs/images/argo/traffic-flow.en.svg)

### Static proxy exits and landing routing

Nodes can bind to a manual SOCKS5 or HTTP CONNECT upstream proxy (such as a static residential or dedicated exit) with pre-creation exit IP verification and encrypted credentials. Bound exits fail closed without falling back to the native VPS route. Dedicated landing routing is also available for targeted rule sets.

![Isolated upstream exit](docs/images/readme/residential-exit.en.svg)

## Requirements

- Debian 11/12 or Ubuntu 22.04/24.04
- Linux `amd64` or `arm64`
- systemd; at least 1 CPU core and 512 MB RAM recommended

Release packages bundle and verify the designated stable sing-box version. Failed upgrades restore the previous core and configuration.

## Installation

Run as `root` on the VPS:

```bash
curl -fsSL https://raw.githubusercontent.com/Suparluxi/j-ui/main/scripts/install.sh -o /tmp/j-ui-install.sh && bash /tmp/j-ui-install.sh
```

The installer sets up dependencies, sing-box, systemd, firewall rules, and initial data before guiding you through language, public IPv4 address, starting node port, SSL, administrator credentials, and optional BBR + FQ. The final summary prints the management URL and login details.

Argo is optional and not required during the base installation. Configure it later with:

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

The uninstaller can preserve the database and configuration or remove all J-UI-managed programs, services, configuration, keys, runtime data, and backups.

## Security Design

- Session cookies use HttpOnly and SameSite=Strict; state-changing requests require a CSRF header.
- Login failures are rate-limited by source IP, and password changes revoke all sessions.
- Database, instance key, environment files, backups, and Tunnel tokens use restricted file permissions.
- Cloudflare API Tokens are used only during setup and are not stored in the database or logs.
- Production deployments should enable HTTPS and restrict cloud firewall or security-group access.
- Backups contain credentials and the instance key and must be treated as sensitive data.

## Development and Testing

```bash
npm --prefix web install
npm --prefix web run build
npm --prefix web test
npm --prefix web run test:e2e
go test ./...
go vet ./...
```

See [AGENTS.md](AGENTS.md) for contribution guidelines.

## License and Acceptable Use

J-UI is released as open-source software under the [MIT License](LICENSE). You may use, modify, distribute, and relicense J-UI, provided that the copyright and license notices are preserved. Third-party components remain subject to their respective licenses; see [Third-Party Notices](THIRD_PARTY_NOTICES.md).

J-UI is intended only for servers controlled by the user or explicitly authorized for their use. It does not provide public nodes or a hosted proxy service. Do not use it for unauthorized access, attacks, fraud, evasion of platform rules, or any other unlawful activity. See the [Legal and Acceptable Use Notice](LEGAL_NOTICE.md).

Copyright © 2026 J-UI contributors.
