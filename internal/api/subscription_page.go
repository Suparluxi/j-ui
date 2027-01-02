package api

import (
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Suparluxi/j-ui/internal/database"
	"github.com/Suparluxi/j-ui/internal/fleet"
	"github.com/Suparluxi/j-ui/internal/secure"
)

type subscriptionPageData struct {
	Nonce          string
	Lang           string
	Title          string
	ServerName     string
	Badge          string
	Subtitle       string
	CopyLabel      string
	CopiedLabel    string
	CopyFailed     string
	AutoURL        string
	TrafficLabel   string
	TrafficUsed    string
	TrafficQuota   string
	TrafficPercent int
	TrafficClass   string
	ResetText      string
	NodesLabel     string
	NodeCount      int
	Protocols      []string
	NoNodesText    string
	FormatsTitle   string
	FooterNote     string
	Links          []subscriptionFormatLink
}

type subscriptionFormatLink struct {
	Label string
	URL   string
}

var subscriptionPageTmpl = template.Must(template.New("subscription-status").Parse(`<!doctype html>
<html lang="{{.Lang}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="referrer" content="no-referrer">
<title>{{.Title}}</title>
<style nonce="{{.Nonce}}">
:root{
  --bg:#f4f6f9;--card:#ffffff;--border:#e2e8f0;--text:#0f172a;--muted:#64748b;--subtle:#f1f5f9;
  --accent:#2563eb;--accent-soft:#eff6ff;--accent-text:#1d4ed8;--ok:#16a34a;--warn:#d97706;--err:#dc2626;
  --track:#e2e8f0;--btn-bg:#0f172a;--btn-text:#ffffff;--btn-hover:#1e293b;
}
@media (prefers-color-scheme:dark){
  :root{
    --bg:#0b1120;--card:#111827;--border:#1e293b;--text:#f1f5f9;--muted:#94a3b8;--subtle:#1e293b;
    --accent:#60a5fa;--accent-soft:#172554;--accent-text:#93c5fd;--ok:#4ade80;--warn:#fbbf24;--err:#f87171;
    --track:#334155;--btn-bg:#e2e8f0;--btn-text:#0f172a;--btn-hover:#f8fafc;
  }
}
*{box-sizing:border-box}
body{margin:0;min-height:100vh;display:grid;place-items:center;padding:24px 16px;background:var(--bg);color:var(--text);font:14px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC","Microsoft YaHei",sans-serif}
.card{width:min(440px,100%);background:var(--card);border:1px solid var(--border);border-radius:14px;padding:24px;display:flex;flex-direction:column;gap:18px;box-shadow:0 8px 28px rgba(15,23,42,.08)}
.head{display:flex;align-items:flex-start;justify-content:space-between;gap:12px}
.brand{display:flex;align-items:center;gap:10px;min-width:0}
.brand-copy{min-width:0}
.mark{width:34px;height:34px;border-radius:9px;background:var(--btn-bg);color:var(--btn-text);display:grid;place-items:center;font-weight:700;font-size:16px;flex:0 0 34px}
h1{margin:0;font-size:17px;font-weight:600;line-height:1.25;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.sub{margin:2px 0 0;font-size:12px;color:var(--muted)}
.badge{padding:3px 9px;border-radius:999px;background:var(--accent-soft);color:var(--accent-text);font-size:11px;font-weight:600;white-space:nowrap;flex-shrink:0}
.box{background:var(--subtle);border-radius:10px;padding:12px 14px;display:flex;flex-direction:column;gap:8px}
.row{display:flex;align-items:baseline;justify-content:space-between;gap:8px}
.label{font-size:12px;color:var(--muted)}
.metric{font-size:15px;font-weight:600;font-variant-numeric:tabular-nums}
.metric small{font-size:12px;font-weight:400;color:var(--muted)}
.track{height:6px;border-radius:999px;background:var(--track);overflow:hidden}
.fill{width:{{.TrafficPercent}}%;height:100%;border-radius:999px;background:var(--accent)}
.fill.warn{background:var(--warn)}
.fill.err{background:var(--err)}
.meta{font-size:12px;color:var(--muted);font-variant-numeric:tabular-nums}
.chips{display:flex;flex-wrap:wrap;gap:6px}
.chip{padding:2px 8px;border-radius:6px;background:var(--card);border:1px solid var(--border);font-size:11px;color:var(--text);font-weight:500}
.copy-btn{width:100%;height:38px;border:0;border-radius:9px;background:var(--btn-bg);color:var(--btn-text);font:600 13px/1 inherit;cursor:pointer;transition:background .15s ease}
.copy-btn:hover{background:var(--btn-hover)}
.copy-btn:focus-visible{outline:2px solid var(--accent);outline-offset:2px}
.url-box{margin:0;padding:8px 10px;border-radius:8px;border:1px solid var(--border);background:var(--bg);color:var(--muted);font:12px/1.4 ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;word-break:break-all;user-select:all}
.links-head{font-size:12px;color:var(--muted);margin-bottom:6px}
.links{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:6px}
.links a{display:block;text-align:center;padding:6px 4px;border-radius:7px;background:var(--subtle);color:var(--text);font-size:12px;font-weight:500;text-decoration:none;transition:background .15s ease}
.links a:hover{background:var(--border)}
.links a:focus-visible{outline:2px solid var(--accent);outline-offset:1px}
.foot{margin:0;font-size:11px;color:var(--muted);text-align:center}
@media (max-width:420px){.links{grid-template-columns:repeat(2,minmax(0,1fr))}}
</style>
</head>
<body>
<main class="card">
  <div class="head">
    <div class="brand">
      <div class="mark">J</div>
      <div class="brand-copy">
        <h1>{{.ServerName}}</h1>
        <p class="sub">{{.Subtitle}}</p>
      </div>
    </div>
    <span class="badge">{{.Badge}}</span>
  </div>
  <section class="box">
    <div class="row">
      <span class="label">{{.TrafficLabel}}</span>
      <span class="metric">{{.TrafficUsed}} <small>/ {{.TrafficQuota}}</small></span>
    </div>
    <div class="track"><div class="fill {{.TrafficClass}}"></div></div>
    <div class="row meta">
      <span>{{.ResetText}}</span>
      <span>{{.NodesLabel}} {{.NodeCount}}</span>
    </div>
    {{if .Protocols}}
    <div class="chips">{{range .Protocols}}<span class="chip">{{.}}</span>{{end}}</div>
    {{else}}
    <div class="meta">{{.NoNodesText}}</div>
    {{end}}
  </section>
  <button id="copy-sub" class="copy-btn" type="button" data-url="{{.AutoURL}}" data-label="{{.CopyLabel}}" data-copied="{{.CopiedLabel}}" data-failed="{{.CopyFailed}}">{{.CopyLabel}}</button>
  <p class="url-box">{{.AutoURL}}</p>
  <div>
    <div class="links-head">{{.FormatsTitle}}</div>
    <div class="links">
      {{range .Links}}<a href="{{.URL}}">{{.Label}}</a>{{end}}
    </div>
  </div>
  <p class="foot">{{.FooterNote}}</p>
</main>
<script nonce="{{.Nonce}}">
(function(){
  var btn = document.getElementById("copy-sub");
  if (!btn) return;
  btn.addEventListener("click", function(){
    var url = btn.getAttribute("data-url") || location.href.split("?")[0];
    var done = function(){
      btn.textContent = btn.getAttribute("data-copied") || "Copied";
      setTimeout(function(){ btn.textContent = btn.getAttribute("data-label") || "Copy"; }, 1800);
    };
    var fallback = function(){
      try {
        var ta = document.createElement("textarea");
        ta.value = url;
        ta.setAttribute("readonly", "");
        ta.style.position = "fixed";
        ta.style.left = "-9999px";
        document.body.appendChild(ta);
        ta.select();
        var ok = document.execCommand("copy");
        ta.remove();
        if (ok) { done(); return; }
      } catch (e) {}
      btn.textContent = btn.getAttribute("data-failed") || "Copy failed";
    };
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(url).then(done).catch(fallback);
    } else {
      fallback();
    }
  });
})();
</script>
</body>
</html>`))

func (h *Handler) renderSubscriptionHTML(w http.ResponseWriter, r *http.Request, token string) {
	summary, err := h.deps.Subscriptions.StatusSummary(r.Context(), token)
	if err != nil {
		if database.IsNotFound(err) {
			writeError(w, http.StatusNotFound, "not_found", "订阅不存在", nil)
			return
		}
		writeServiceError(w, err)
		return
	}
	nonce, err := secure.RandomHex(16)
	if err != nil {
		writeInternal(w, err)
		return
	}

	isEN := summary.Language == "en"
	usedBytes, quotaBytes, resetDay := uint64(0), uint64(0), 1
	if h.deps.Monitor != nil {
		if snapshot, snapErr := h.deps.Monitor.Snapshot(r.Context()); snapErr == nil {
			usedBytes = snapshot.Network.CycleUsedBytes
			quotaBytes = snapshot.Network.CycleQuotaBytes
			if snapshot.Network.ResetDay >= 1 && snapshot.Network.ResetDay <= 28 {
				resetDay = snapshot.Network.ResetDay
			}
		}
	}
	percent := 0
	trafficClass := ""
	quotaLabel := "∞"
	if quotaBytes > 0 {
		quotaLabel = formatHumanBytes(quotaBytes)
		percent = int(float64(usedBytes) * 100 / float64(quotaBytes))
		if percent > 100 {
			percent = 100
		}
		if percent >= 95 {
			trafficClass = "err"
		} else if percent >= 80 {
			trafficClass = "warn"
		}
	}
	nextReset := fleet.NextResetTime(time.Now(), resetDay).Format("2006-01-02")
	autoPath := "/sub/" + url.PathEscape(token)
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	autoURL := scheme + "://" + r.Host + autoPath

	data := subscriptionPageData{
		Nonce:          nonce,
		Lang:           "zh-CN",
		Title:          summary.ServerName + " · 订阅状态",
		ServerName:     summary.ServerName,
		Badge:          "智能订阅",
		Subtitle:       "一条链接 · 自动适配客户端格式",
		CopyLabel:      "复制万能订阅链接",
		CopiedLabel:    "已复制订阅链接 ✓",
		CopyFailed:     "复制失败，请手动长按下方链接",
		AutoURL:        autoURL,
		TrafficLabel:   "本月已用流量",
		TrafficUsed:    formatHumanBytes(usedBytes),
		TrafficQuota:   quotaLabel,
		TrafficPercent: percent,
		TrafficClass:   trafficClass,
		ResetText:      fmt.Sprintf("下次重置：%s", nextReset),
		NodesLabel:     "可用节点：",
		NodeCount:      summary.NodeCount,
		Protocols:      formatProtocolTags(summary.Protocols),
		NoNodesText:    "当前暂无可导出的启用节点",
		FormatsTitle:   "或手动指定客户端格式",
		FooterNote:     "请妥善保管此订阅链接，勿公开分享 · J-UI",
		Links: []subscriptionFormatLink{
			{Label: "Clash 分流", URL: autoPath + "?format=clash"},
			{Label: "Clash 全局", URL: autoPath + "?format=clash&profile=global"},
			{Label: "sing-box", URL: autoPath + "?format=singbox"},
			{Label: "Shadowrocket", URL: autoPath + "?format=shadowrocket"},
			{Label: "v2rayN", URL: autoPath + "?format=v2rayn"},
			{Label: "Base64", URL: autoPath + "?format=base64"},
		},
	}
	if isEN {
		data.Lang = "en"
		data.Title = summary.ServerName + " · Subscription"
		data.Badge = "Auto Detect"
		data.Subtitle = "One URL adapts automatically to each client"
		data.CopyLabel = "Copy Universal Subscription URL"
		data.CopiedLabel = "Subscription URL copied ✓"
		data.CopyFailed = "Copy failed; select the URL below"
		data.TrafficLabel = "Monthly Traffic"
		data.ResetText = "Next reset: " + nextReset
		data.NodesLabel = "Nodes: "
		data.NoNodesText = "No enabled exportable nodes"
		data.FormatsTitle = "Or download a specific format"
		data.FooterNote = "Keep this URL private · J-UI"
		data.Links[0].Label = "Clash Split"
		data.Links[1].Label = "Clash Global"
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Content-Security-Policy", fmt.Sprintf(
		"default-src 'none'; style-src 'nonce-%s'; script-src 'nonce-%s'; img-src data:; form-action 'none'; frame-ancestors 'none'; base-uri 'none'",
		nonce, nonce,
	))
	w.WriteHeader(http.StatusOK)
	_ = subscriptionPageTmpl.Execute(w, data)
}

func formatProtocolTags(protocols []string) []string {
	labels := map[string]string{
		"vless_reality":      "VLESS-Reality",
		"vless_grpc_reality": "gRPC-Reality",
		"vless_ws_tls":       "VLESS-WS",
		"vless_argo":         "Argo",
		"trojan_tls":         "Trojan-TLS",
		"hysteria2":          "Hysteria2",
		"tuic":               "TUIC",
		"anytls":             "AnyTLS",
		"anytls_reality":     "AnyTLS-Reality",
	}
	out := make([]string, 0, len(protocols))
	for _, proto := range protocols {
		if label, ok := labels[proto]; ok {
			out = append(out, label)
		} else {
			out = append(out, proto)
		}
	}
	return out
}

func formatHumanBytes(bytes uint64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	value := float64(bytes)
	index := 0
	for value >= 1024 && index < len(units)-1 {
		value /= 1024
		index++
	}
	if index == 0 {
		return fmt.Sprintf("%.0f %s", value, units[index])
	}
	return fmt.Sprintf("%.1f %s", value, units[index])
}
