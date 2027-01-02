package subscription

import (
	"context"
	"strings"

	"github.com/Suparluxi/j-ui/internal/secure"
)

const (
	FormatAuto = "auto"
	FormatHTML = "html"
)

// StatusSummary 是浏览器直接打开万能订阅链接时展示的只读摘要，绝不含凭据与管理路径。
type StatusSummary struct {
	ServerName string
	Language   string
	NodeCount  int
	Protocols  []string
}

// DetectClientFormat 按 User-Agent 与 Accept 头自动识别订阅输出格式。
// 当无法匹配特定客户端或为空请求头时回退至 base64，兼容既有调用方。
func DetectClientFormat(userAgent, accept string) (format string, isBrowser bool) {
	ua := strings.ToLower(strings.TrimSpace(userAgent))
	acceptLower := strings.ToLower(strings.TrimSpace(accept))

	// 1. Clash / Mihomo 系列
	for _, marker := range []string{
		"clash", "mihomo", "stash", "flclash", "verge", "nyanpasu", "metacubex", "koala-clash",
	} {
		if strings.Contains(ua, marker) {
			return "clash", false
		}
	}

	// 2. sing-box 系列（SFA/SFI/SFM/SFT 必须按词边界匹配，避免误匹配 safari）
	for _, marker := range []string{
		"sing-box", "singbox", "hiddify", "karing", "nekobox", "nekoray",
	} {
		if strings.Contains(ua, marker) {
			return "singbox", false
		}
	}
	if hasExactToken(ua, "sfa", "sfi", "sfm", "sft") {
		return "singbox", false
	}

	// 3. Shadowrocket
	if strings.Contains(ua, "shadowrocket") {
		return "shadowrocket", false
	}

	// 4. v2rayN
	if strings.Contains(ua, "v2rayn") {
		return "v2rayn", false
	}

	// 5. 其他已知代理客户端与命令行工具
	for _, marker := range []string{
		"v2ray", "v2box", "streisand", "foxray", "matsuri", "sagernet",
		"passwall", "loon", "surge", "quantumult",
		"curl/", "wget/", "go-http-client",
	} {
		if strings.Contains(ua, marker) {
			return "base64", false
		}
	}

	// 6. 浏览器打开（仅当明确接受 text/html）
	if strings.Contains(acceptLower, "text/html") {
		for _, marker := range []string{"mozilla/", "chrome/", "safari/", "firefox/", "edg/"} {
			if strings.Contains(ua, marker) {
				return FormatHTML, true
			}
		}
	}

	return "base64", false
}

func hasExactToken(value string, targets ...string) bool {
	tokens := strings.FieldsFunc(value, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	})
	for _, token := range tokens {
		for _, target := range targets {
			if token == target {
				return true
			}
		}
	}
	return false
}

// StatusSummary 校验订阅 token 并返回不含任何敏感凭据的节点概览。
func (s *Service) StatusSummary(ctx context.Context, token string) (StatusSummary, error) {
	user, err := s.store.UserByTokenHash(ctx, secure.HashToken(token))
	if err != nil {
		return StatusSummary{}, err
	}
	serverName, _ := s.store.Setting(ctx, "server_name")
	serverName = strings.TrimSpace(serverName)
	if serverName == "" {
		serverName = "J-UI"
	}
	language, _ := s.store.Setting(ctx, "ui_language")
	language = strings.TrimSpace(language)
	if language != "en" {
		language = "zh-CN"
	}
	summary := StatusSummary{
		ServerName: serverName,
		Language:   language,
		Protocols:  []string{},
	}
	publicHost, err := s.store.Setting(ctx, "public_host")
	if err != nil || strings.TrimSpace(publicHost) == "" {
		return summary, nil
	}
	items, err := s.items(ctx, user.ID, publicHost)
	if err != nil {
		return summary, nil
	}
	summary.NodeCount = len(items)
	seen := make(map[string]bool)
	for _, item := range items {
		proto := strings.TrimSpace(item.node.Protocol)
		if proto == "" || seen[proto] {
			continue
		}
		seen[proto] = true
		summary.Protocols = append(summary.Protocols, proto)
	}
	return summary, nil
}
