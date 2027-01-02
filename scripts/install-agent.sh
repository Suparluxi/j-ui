#!/usr/bin/env bash
# J-UI 轻量 Agent 一键安装 / 卸载脚本（仅使用 Go 标准库编译的 j-ui-agent）
set -Eeuo pipefail

readonly repository="${JUI_GITHUB_REPOSITORY:-Suparluxi/j-ui}"
readonly service_name="j-ui-agent.service"
readonly binary_path="/usr/local/bin/j-ui-agent"
readonly config_dir="/etc/j-ui-agent"
readonly env_file="${config_dir}/agent.env"
readonly unit_path="/etc/systemd/system/${service_name}"
readonly lock_path="/run/lock/j-ui-agent.lock"

hub_url="${JUI_AGENT_HUB_URL:-}"
token="${JUI_AGENT_TOKEN:-}"
version="${JUI_AGENT_VERSION:-}"
uninstall=0
temporary_directory=""

usage() {
  cat <<'EOF'
Usage: install-agent.sh --hub-url <url> --token <token> [--version <ver>] [--uninstall]
  --hub-url <url>    J-UI 主控地址，例如 https://sg.example.com:8443
  --token <token>    在 J-UI 面板创建的 Agent Token
  --version <ver>    指定版本，例如 2.0.0（默认最新 Release）
  --uninstall        卸载 j-ui-agent 与 systemd 服务
EOF
}

fail() {
  printf 'j-ui-agent: %s\n' "$1" >&2
  exit 1
}

cleanup() {
  if [[ -n "$temporary_directory" && -d "$temporary_directory" ]]; then
    rm -rf -- "$temporary_directory"
  fi
}
trap cleanup EXIT

while [[ $# -gt 0 ]]; do
  case "$1" in
    --hub-url)
      [[ $# -ge 2 ]] || fail "--hub-url 缺少参数"
      hub_url="$2"
      shift 2
      ;;
    --token)
      [[ $# -ge 2 ]] || fail "--token 缺少参数"
      token="$2"
      shift 2
      ;;
    --version)
      [[ $# -ge 2 ]] || fail "--version 缺少参数"
      version="$2"
      shift 2
      ;;
    --uninstall)
      uninstall=1
      shift
      ;;
    --help|-h)
      usage
      exit 0
      ;;
    *)
      fail "未知参数：$1"
      ;;
  esac
done

if [[ ${EUID:-$(id -u)} -ne 0 ]]; then
  fail "请使用 root 用户运行安装脚本（sudo）"
fi
if [[ ! "$repository" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]]; then
  fail "JUI_GITHUB_REPOSITORY 无效"
fi

if [[ $uninstall -eq 1 ]]; then
  if command -v systemctl >/dev/null 2>&1; then
    systemctl disable --now "$service_name" >/dev/null 2>&1 || true
  fi
  rm -f -- "$unit_path" "$binary_path"
  rm -rf -- "$config_dir"
  if command -v systemctl >/dev/null 2>&1; then
    systemctl daemon-reload >/dev/null 2>&1 || true
  fi
  printf 'j-ui-agent 已卸载。\n'
  exit 0
fi

if [[ ! "$hub_url" =~ ^https?://[^[:space:]\"\']+$ ]]; then
  fail "--hub-url 必须是 http:// 或 https:// 地址"
fi
if [[ -z "$token" || ! "$token" =~ ^[A-Za-z0-9._~+/=-]+$ ]]; then
  fail "--token 缺失或包含无效字符"
fi
hub_url="${hub_url%/}"

case "$(uname -m)" in
  x86_64|amd64) architecture="amd64" ;;
  aarch64|arm64) architecture="arm64" ;;
  *) fail "仅支持 amd64 和 arm64 架构" ;;
esac

if ! command -v curl >/dev/null 2>&1 || ! command -v tar >/dev/null 2>&1 ||
  ! command -v sha256sum >/dev/null 2>&1 || ! command -v jq >/dev/null 2>&1; then
  if command -v apt-get >/dev/null 2>&1; then
    apt-get update -qq
    DEBIAN_FRONTEND=noninteractive apt-get install -y -qq ca-certificates curl tar coreutils jq >/dev/null
  else
    fail "缺少依赖：需要 curl、tar、sha256sum 和 jq"
  fi
fi

exec 9>"$lock_path"
if command -v flock >/dev/null 2>&1 && ! flock -n 9; then
  fail "已有其他 j-ui-agent 安装或卸载操作正在运行"
fi

version="${version#v}"
if [[ -z "$version" ]]; then
  version="$(curl -fsSL "https://api.github.com/repos/${repository}/releases/latest" |
    jq -r '.tag_name // empty' | sed -n 's/^v//p' | head -n 1)"
fi
if [[ -z "$version" ]]; then
  fail "无法确定最新的 j-ui-agent 版本，请通过 --version 指定"
fi
if [[ ! "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+([.-][0-9A-Za-z.-]+)?$ ]]; then
  fail "版本号无效：${version}"
fi

release_base="${JUI_RELEASE_BASE:-https://github.com/${repository}/releases/download/v${version}}"
archive="j-ui-agent_${version}_linux_${architecture}.tar.gz"
temporary_directory="$(mktemp -d /tmp/j-ui-agent-install.XXXXXX)"

curl -fsSL "${release_base}/${archive}" -o "${temporary_directory}/${archive}" ||
  fail "未找到发布文件 ${archive}"
curl -fsSL "${release_base}/checksums.txt" -o "${temporary_directory}/checksums.txt" ||
  fail "未找到发布文件 checksums.txt"
if ! grep -q " ${archive}\$" "${temporary_directory}/checksums.txt"; then
  fail "checksums.txt 中缺少 ${archive}"
fi
(
  cd "$temporary_directory"
  grep " ${archive}\$" checksums.txt | sha256sum --check --status
) || fail "${archive} SHA-256 校验失败"

tar -xzf "${temporary_directory}/${archive}" -C "${temporary_directory}"
if [[ ! -f "${temporary_directory}/j-ui-agent" ]]; then
  fail "发布包缺少 j-ui-agent 二进制"
fi
if [[ ! -f "${temporary_directory}/deploy/j-ui-agent.service" ]]; then
  fail "发布包缺少 deploy/j-ui-agent.service"
fi

install -d -m 0755 /usr/local/bin
install -m 0755 "${temporary_directory}/j-ui-agent" "$binary_path"
install -m 0644 "${temporary_directory}/deploy/j-ui-agent.service" "$unit_path"

install -d -m 0700 "$config_dir"
(
  umask 077
  printf 'JUI_AGENT_HUB_URL=%s\nJUI_AGENT_TOKEN=%s\n' "$hub_url" "$token" > "$env_file"
)
chmod 0600 "$env_file"

systemctl daemon-reload
systemctl enable "$service_name" >/dev/null
systemctl restart "$service_name"
sleep 1
if ! systemctl is-active --quiet "$service_name"; then
  journalctl -u "$service_name" -n 20 --no-pager >&2 || true
  fail "j-ui-agent 未能正常启动，请检查上面的日志"
fi
printf 'j-ui-agent %s 已安装并启动，正在向 %s 上报。\n' "$version" "$hub_url"
