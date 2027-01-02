package api

import (
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Suparluxi/j-ui/internal/auth"
	"github.com/Suparluxi/j-ui/internal/database"
	"github.com/Suparluxi/j-ui/internal/fleet"
	"github.com/Suparluxi/j-ui/internal/model"
	"github.com/Suparluxi/j-ui/internal/monitor"
	nodeservice "github.com/Suparluxi/j-ui/internal/node"
	"github.com/Suparluxi/j-ui/internal/notify"
	"github.com/Suparluxi/j-ui/internal/problem"
	"github.com/Suparluxi/j-ui/internal/secure"
	"github.com/Suparluxi/j-ui/internal/subscription"
)

var Version = "2.1.0"

const countryLookupBaseURL = "https://ip.net.coffee/api/ip/lookup/"

type Dependencies struct {
	Store                  *database.Store
	Auth                   *auth.Service
	Nodes                  *nodeservice.Service
	Subscriptions          *subscription.Service
	Monitor                *monitor.Service
	Fleet                  *fleet.Service
	Notify                 *notify.Service
	MockMode               bool
	VerifyHTTPSIngress     func(context.Context, string) error
	VerifyCloudflareTunnel func(context.Context, string, int) (int, error)
	Backup                 func(context.Context, string) error
	Restart                func(context.Context) error
	Update                 func(context.Context) error
}

type Handler struct {
	frontend      fs.FS
	deps          Dependencies
	mux           *http.ServeMux
	settings      sync.Mutex
	fleetLimit    sync.Mutex
	fleetAttempts map[string][]time.Time
}

type healthResponse struct {
	Status    string    `json:"status"`
	Version   string    `json:"version"`
	StartedAt time.Time `json:"startedAt"`
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
}

type sessionContextKey struct{}

type authenticatedSession struct {
	Token string
	CSRF  string
}

func NewHandler(frontend fs.FS, dependencies ...Dependencies) http.Handler {
	var deps Dependencies
	if len(dependencies) != 0 {
		deps = dependencies[0]
	}
	handler := &Handler{
		frontend: frontend,
		deps:     deps,
		mux:      http.NewServeMux(),
	}
	handler.routes()
	return securityHeaders(gzipMiddleware(validateAPIPathIDs(jsonMethodErrors(handler.mux))))
}

func (h *Handler) routes() {
	startedAt := time.Now().UTC()
	h.mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, healthResponse{Status: "ok", Version: Version, StartedAt: startedAt})
	})
	if h.deps.Store == nil {
		h.mux.Handle("/", http.FileServerFS(h.frontend))
		return
	}

	h.mux.HandleFunc("GET /api/v1/bootstrap", h.bootstrap)
	h.mux.HandleFunc("POST /api/v1/auth/login", h.login)
	h.mux.Handle("GET /api/v1/auth/session", h.requireAuth(http.HandlerFunc(h.session)))
	h.mux.Handle("POST /api/v1/auth/logout", h.requireAuth(http.HandlerFunc(h.logout)))
	h.mux.Handle("POST /api/v1/auth/password", h.requireAuth(http.HandlerFunc(h.changePassword)))

	h.mux.Handle("GET /api/v1/settings/public-host", h.requireAuth(http.HandlerFunc(h.getPublicHost)))
	h.mux.Handle("PUT /api/v1/settings/public-host", h.requireAuth(http.HandlerFunc(h.setPublicHost)))
	h.mux.Handle("GET /api/v1/settings/server-name", h.requireAuth(http.HandlerFunc(h.getServerName)))
	h.mux.Handle("PUT /api/v1/settings/server-name", h.requireAuth(http.HandlerFunc(h.setServerName)))
	h.mux.Handle("GET /api/v1/settings/country", h.requireAuth(http.HandlerFunc(h.getCountry)))
	h.mux.Handle("PUT /api/v1/settings/country", h.requireAuth(http.HandlerFunc(h.setCountry)))
	h.mux.HandleFunc("GET /api/v1/settings/language", h.getLanguage)
	h.mux.Handle("PUT /api/v1/settings/language", h.requireAuth(http.HandlerFunc(h.setLanguage)))
	h.mux.Handle("GET /api/v1/settings/node-start-port", h.requireAuth(http.HandlerFunc(h.getNodeStartPort)))
	h.mux.Handle("PUT /api/v1/settings/node-start-port", h.requireAuth(http.HandlerFunc(h.setNodeStartPort)))
	h.mux.Handle("GET /api/v1/settings/protocol-prerequisites", h.requireAuth(http.HandlerFunc(h.getProtocolPrerequisites)))
	h.mux.Handle("PUT /api/v1/settings/protocol-prerequisites", h.requireAuth(http.HandlerFunc(h.setProtocolPrerequisites)))
	h.mux.Handle("GET /api/v1/settings/traffic", h.requireAuth(http.HandlerFunc(h.getTrafficSettings)))
	h.mux.Handle("PUT /api/v1/settings/traffic", h.requireAuth(http.HandlerFunc(h.setTrafficSettings)))
	h.mux.Handle("GET /api/v1/settings/outbound-strategy", h.requireAuth(http.HandlerFunc(h.getOutboundStrategy)))
	h.mux.Handle("PUT /api/v1/settings/outbound-strategy", h.requireAuth(http.HandlerFunc(h.setOutboundStrategy)))
	h.mux.Handle("GET /api/v1/settings/subscription-rules", h.requireAuth(http.HandlerFunc(h.getSubscriptionRules)))
	h.mux.Handle("PUT /api/v1/settings/subscription-rules", h.requireAuth(http.HandlerFunc(h.setSubscriptionRules)))
	h.mux.Handle("GET /api/v1/settings/alerts", h.requireAuth(http.HandlerFunc(h.getAlertSettings)))
	h.mux.Handle("PUT /api/v1/settings/alerts", h.requireAuth(http.HandlerFunc(h.setAlertSettings)))
	h.mux.Handle("POST /api/v1/settings/alerts/test", h.requireAuth(http.HandlerFunc(h.testAlertSettings)))
	h.mux.Handle("GET /api/v1/nodes", h.requireAuth(http.HandlerFunc(h.listNodes)))
	h.mux.Handle("POST /api/v1/nodes", h.requireAuth(http.HandlerFunc(h.createNode)))
	h.mux.Handle("GET /api/v1/nodes/{id}", h.requireAuth(http.HandlerFunc(h.getNode)))
	h.mux.Handle("PUT /api/v1/nodes/{id}", h.requireAuth(http.HandlerFunc(h.updateNode)))
	h.mux.Handle("DELETE /api/v1/nodes/{id}", h.requireAuth(http.HandlerFunc(h.deleteNode)))
	h.mux.Handle("POST /api/v1/nodes/{id}/enable", h.requireAuth(http.HandlerFunc(h.enableNode)))
	h.mux.Handle("POST /api/v1/nodes/{id}/disable", h.requireAuth(http.HandlerFunc(h.disableNode)))
	h.mux.Handle("POST /api/v1/nodes/{id}/clone", h.requireAuth(http.HandlerFunc(h.cloneNode)))
	h.mux.Handle("GET /api/v1/nodes/{id}/export", h.requireAuth(http.HandlerFunc(h.exportNode)))
	h.mux.Handle("GET /api/v1/nodes/{id}/clients", h.requireAuth(http.HandlerFunc(h.listClients)))
	h.mux.Handle("POST /api/v1/nodes/{id}/clients", h.requireAuth(http.HandlerFunc(h.createClient)))
	h.mux.Handle("PUT /api/v1/nodes/{id}/clients/{clientId}", h.requireAuth(http.HandlerFunc(h.updateClient)))
	h.mux.Handle("DELETE /api/v1/nodes/{id}/clients/{clientId}", h.requireAuth(http.HandlerFunc(h.deleteClient)))
	h.mux.Handle("POST /api/v1/nodes/{id}/clients/{clientId}/reset", h.requireAuth(http.HandlerFunc(h.resetClient)))
	h.mux.Handle("GET /api/v1/nodes/{id}/clients/{clientId}/export", h.requireAuth(http.HandlerFunc(h.exportClient)))
	h.mux.Handle("GET /api/v1/outbounds", h.requireAuth(http.HandlerFunc(h.listOutbounds)))
	h.mux.Handle("POST /api/v1/outbounds", h.requireAuth(http.HandlerFunc(h.createOutbound)))
	h.mux.Handle("PUT /api/v1/outbounds/{id}", h.requireAuth(http.HandlerFunc(h.updateOutbound)))
	h.mux.Handle("DELETE /api/v1/outbounds/{id}", h.requireAuth(http.HandlerFunc(h.deleteOutbound)))
	h.mux.Handle("POST /api/v1/outbounds/{id}/check", h.requireAuth(http.HandlerFunc(h.checkOutbound)))
	h.mux.Handle("GET /api/v1/landing", h.requireAuth(http.HandlerFunc(h.getLanding)))
	h.mux.Handle("GET /api/v1/landing/script", h.requireAuth(http.HandlerFunc(h.getLandingScript)))
	h.mux.Handle("PUT /api/v1/landing", h.requireAuth(http.HandlerFunc(h.setLanding)))
	h.mux.Handle("GET /api/v1/landing/rules", h.requireAuth(http.HandlerFunc(h.getLandingRules)))
	h.mux.Handle("PUT /api/v1/landing/rules", h.requireAuth(http.HandlerFunc(h.setLandingRules)))
	h.mux.Handle("POST /api/v1/landing/rules/refresh", h.requireAuth(http.HandlerFunc(h.refreshLandingRules)))
	h.mux.Handle("POST /api/v1/residential-nodes/manual", h.requireAuth(http.HandlerFunc(h.createManualResidentialNode)))
	h.mux.Handle("DELETE /api/v1/residential-nodes/{id}", h.requireAuth(http.HandlerFunc(h.deleteResidentialNode)))

	h.mux.Handle("GET /api/v1/subscription", h.requireAuth(http.HandlerFunc(h.subscriptionInfo)))
	h.mux.Handle("GET /api/v1/subscription/preview", h.requireAuth(http.HandlerFunc(h.subscriptionPreview)))
	h.mux.Handle("POST /api/v1/subscription/reset", h.requireAuth(http.HandlerFunc(h.resetSubscription)))
	// Use an explicit subtree route and parse the single token segment in the
	// handler. This keeps public subscriptions reachable on deployed systems
	// where wildcard ServeMux routes may otherwise fall through to the SPA.
	h.mux.HandleFunc("GET /sub/", h.renderSubscription)
	// Agent 上报使用 Bearer Token 鉴权，不依赖 Cookie / CSRF。
	h.mux.HandleFunc("POST /api/v1/agent/report", h.agentReport)
	h.mux.Handle("GET /api/v1/fleet/overview", h.requireAuth(http.HandlerFunc(h.fleetOverview)))
	h.mux.Handle("GET /api/v1/fleet/local", h.requireAuth(http.HandlerFunc(h.getFleetLocal)))
	h.mux.Handle("PUT /api/v1/fleet/local", h.requireAuth(http.HandlerFunc(h.updateFleetLocal)))
	h.mux.Handle("POST /api/v1/fleet/servers", h.requireAuth(http.HandlerFunc(h.createFleetServer)))
	h.mux.Handle("PUT /api/v1/fleet/servers/{id}", h.requireAuth(http.HandlerFunc(h.updateFleetServer)))
	h.mux.Handle("DELETE /api/v1/fleet/servers/{id}", h.requireAuth(http.HandlerFunc(h.deleteFleetServer)))
	h.mux.Handle("POST /api/v1/fleet/servers/{id}/rotate-token", h.requireAuth(http.HandlerFunc(h.rotateFleetToken)))
	h.mux.Handle("POST /api/v1/fleet/monitors", h.requireAuth(http.HandlerFunc(h.createFleetMonitor)))
	h.mux.Handle("PUT /api/v1/fleet/monitors/{id}", h.requireAuth(http.HandlerFunc(h.updateFleetMonitor)))
	h.mux.Handle("DELETE /api/v1/fleet/monitors/{id}", h.requireAuth(http.HandlerFunc(h.deleteFleetMonitor)))
	h.mux.Handle("POST /api/v1/fleet/monitors/{id}/check", h.requireAuth(http.HandlerFunc(h.checkFleetMonitor)))

	h.mux.Handle("GET /api/v1/system/status", h.requireAuth(http.HandlerFunc(h.systemStatus)))
	h.mux.Handle("GET /api/v1/system/info", h.requireAuth(http.HandlerFunc(h.systemInfo)))
	h.mux.Handle("GET /api/v1/system/logs", h.requireAuth(http.HandlerFunc(h.systemLogs)))
	h.mux.Handle("POST /api/v1/system/backup", h.requireAuth(http.HandlerFunc(h.systemBackup)))
	h.mux.Handle("POST /api/v1/system/update", h.requireAuth(http.HandlerFunc(h.update)))
	h.mux.Handle("GET /api/v1/events", h.requireAuth(http.HandlerFunc(h.events)))
	h.mux.Handle("POST /api/v1/system/restart", h.requireAuth(http.HandlerFunc(h.restart)))

	h.mux.HandleFunc("GET /", h.frontendFile)
}

func validateAPIPathIDs(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		residentialNodePath := strings.HasPrefix(r.URL.Path, "/api/v1/residential-nodes/") &&
			r.URL.Path != "/api/v1/residential-nodes/manual"
		fleetPath := strings.HasPrefix(r.URL.Path, "/api/v1/fleet/servers/") ||
			strings.HasPrefix(r.URL.Path, "/api/v1/fleet/monitors/")
		if fleetPath {
			parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
			if len(parts) > 4 {
				id, err := strconv.ParseInt(parts[4], 10, 64)
				if err != nil || id < 1 {
					writeError(w, http.StatusBadRequest, "invalid_id", "资源 ID 必须是正整数", nil)
					return
				}
			}
		}
		if strings.HasPrefix(r.URL.Path, "/api/v1/nodes/") ||
			strings.HasPrefix(r.URL.Path, "/api/v1/outbounds/") ||
			residentialNodePath {
			parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
			indices := []int{3}
			if len(parts) > 4 && parts[4] == "clients" && len(parts) > 5 {
				indices = append(indices, 5)
			}
			for _, index := range indices {
				if index >= len(parts) {
					continue
				}
				id, err := strconv.ParseInt(parts[index], 10, 64)
				if err != nil || id < 1 {
					writeError(w, http.StatusBadRequest, "invalid_id", "资源 ID 必须是正整数", nil)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

type methodErrorWriter struct {
	http.ResponseWriter
	replaced bool
}

func (w *methodErrorWriter) WriteHeader(status int) {
	if status != http.StatusMethodNotAllowed && status != http.StatusNotFound {
		w.ResponseWriter.WriteHeader(status)
		return
	}
	w.replaced = true
	value := apiError{Code: "not_found", Message: "接口不存在"}
	if status == http.StatusMethodNotAllowed {
		value = apiError{Code: "method_not_allowed", Message: "请求方法不受支持"}
	}
	writeJSON(w.ResponseWriter, status, value)
}

func (w *methodErrorWriter) Write(content []byte) (int, error) {
	if w.replaced {
		return len(content), nil
	}
	return w.ResponseWriter.Write(content)
}

func (w *methodErrorWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func jsonMethodErrors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") &&
			!strings.HasPrefix(r.URL.Path, "/sub/") {
			next.ServeHTTP(w, r)
			return
		}
		if methods, known := apiAllowedMethods(r.URL.Path); known {
			allowed := false
			for _, method := range methods {
				if r.Method == method || (r.Method == http.MethodHead && method == http.MethodGet) {
					allowed = true
					break
				}
			}
			if !allowed {
				writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不受支持", nil)
				return
			}
		}
		next.ServeHTTP(&methodErrorWriter{ResponseWriter: w}, r)
	})
}

func apiAllowedMethods(path string) ([]string, bool) {
	if strings.HasPrefix(path, "/sub/") {
		return []string{http.MethodGet}, true
	}
	static := map[string][]string{
		"/api/v1/health":                          {http.MethodGet},
		"/api/v1/bootstrap":                       {http.MethodGet},
		"/api/v1/auth/login":                      {http.MethodPost},
		"/api/v1/auth/session":                    {http.MethodGet},
		"/api/v1/auth/logout":                     {http.MethodPost},
		"/api/v1/auth/password":                   {http.MethodPost},
		"/api/v1/settings/public-host":            {http.MethodGet, http.MethodPut},
		"/api/v1/settings/server-name":            {http.MethodGet, http.MethodPut},
		"/api/v1/settings/country":                {http.MethodGet, http.MethodPut},
		"/api/v1/settings/language":               {http.MethodGet, http.MethodPut},
		"/api/v1/settings/node-start-port":        {http.MethodGet, http.MethodPut},
		"/api/v1/settings/protocol-prerequisites": {http.MethodGet, http.MethodPut},
		"/api/v1/settings/traffic":                {http.MethodGet, http.MethodPut},
		"/api/v1/settings/outbound-strategy":      {http.MethodGet, http.MethodPut},
		"/api/v1/settings/subscription-rules":     {http.MethodGet, http.MethodPut},
		"/api/v1/subscription":                    {http.MethodGet},
		"/api/v1/subscription/preview":            {http.MethodGet},
		"/api/v1/subscription/reset":              {http.MethodPost},
		"/api/v1/system/status":                   {http.MethodGet},
		"/api/v1/system/info":                     {http.MethodGet},
		"/api/v1/system/logs":                     {http.MethodGet},
		"/api/v1/system/backup":                   {http.MethodPost},
		"/api/v1/system/update":                   {http.MethodPost},
		"/api/v1/system/restart":                  {http.MethodPost},
		"/api/v1/events":                          {http.MethodGet},
		"/api/v1/residential-nodes/manual":        {http.MethodPost},
		"/api/v1/agent/report":                    {http.MethodPost},
		"/api/v1/fleet/overview":                  {http.MethodGet},
		"/api/v1/fleet/local":                     {http.MethodGet, http.MethodPut},
		"/api/v1/fleet/servers":                   {http.MethodPost},
		"/api/v1/fleet/monitors":                  {http.MethodPost},
	}
	if methods, ok := static[path]; ok {
		return methods, true
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) >= 4 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "fleet" {
		if parts[3] == "servers" {
			switch len(parts) {
			case 5:
				return []string{http.MethodPut, http.MethodDelete}, true
			case 6:
				if parts[5] == "rotate-token" {
					return []string{http.MethodPost}, true
				}
			}
		}
		if parts[3] == "monitors" {
			switch len(parts) {
			case 5:
				return []string{http.MethodPut, http.MethodDelete}, true
			case 6:
				if parts[5] == "check" {
					return []string{http.MethodPost}, true
				}
			}
		}
		return nil, false
	}
	if len(parts) == 4 && parts[0] == "api" && parts[1] == "v1" &&
		parts[2] == "residential-nodes" {
		return []string{http.MethodDelete}, true
	}
	if len(parts) >= 3 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "outbounds" {
		if len(parts) == 3 {
			return []string{http.MethodGet, http.MethodPost}, true
		}
		if len(parts) == 4 {
			return []string{http.MethodPut, http.MethodDelete}, true
		}
		if len(parts) == 5 && parts[4] == "check" {
			return []string{http.MethodPost}, true
		}
		return nil, false
	}
	if len(parts) < 3 || parts[0] != "api" || parts[1] != "v1" || parts[2] != "nodes" {
		return nil, false
	}
	switch len(parts) {
	case 3:
		return []string{http.MethodGet, http.MethodPost}, true
	case 4:
		return []string{http.MethodGet, http.MethodPut, http.MethodDelete}, true
	case 5:
		switch parts[4] {
		case "enable", "disable", "clone":
			return []string{http.MethodPost}, true
		case "export":
			return []string{http.MethodGet}, true
		case "clients":
			return []string{http.MethodGet, http.MethodPost}, true
		}
	case 6:
		if parts[4] == "clients" {
			return []string{http.MethodPut, http.MethodDelete}, true
		}
	case 7:
		if parts[4] == "clients" {
			switch parts[6] {
			case "reset":
				return []string{http.MethodPost}, true
			case "export":
				return []string{http.MethodGet}, true
			}
		}
	}
	return nil, false
}

type bootstrapSession struct {
	Username           string `json:"username"`
	CSRFToken          string `json:"csrfToken"`
	AdminPath          string `json:"adminPath"`
	SetupRequired      bool   `json:"setupRequired"`
	DefaultCredentials bool   `json:"defaultCredentials"`
}

type bootstrapDashboard struct {
	Nodes                 []model.Node              `json:"nodes"`
	Outbounds             []model.Outbound          `json:"outbounds"`
	Status                *monitor.Snapshot         `json:"status,omitempty"`
	Subscription          map[string]string         `json:"subscription,omitempty"`
	SystemInfo            monitor.Info              `json:"systemInfo"`
	ServerName            string                    `json:"serverName"`
	PublicHost            string                    `json:"publicHost"`
	NodePortSettings      *nodeservice.PortSettings `json:"nodePortSettings,omitempty"`
	ProtocolPrerequisites *protocolPrerequisites    `json:"protocolPrerequisites,omitempty"`
	TrafficSettings       *model.TrafficSettings    `json:"trafficSettings,omitempty"`
	OutboundStrategy      string                    `json:"outboundStrategy"`
	SubscriptionRules     *model.SubscriptionRules  `json:"subscriptionRules,omitempty"`
	FleetOverview         *model.FleetOverview      `json:"fleetOverview,omitempty"`
	Landing               *nodeservice.LandingView  `json:"landing,omitempty"`
}

type bootstrapResponse struct {
	Language      string              `json:"language"`
	Authenticated bool                `json:"authenticated"`
	Session       *bootstrapSession   `json:"session,omitempty"`
	Dashboard     *bootstrapDashboard `json:"dashboard,omitempty"`
}

// bootstrap aggregates initial UI state into a single round-trip so high-latency
// links render the login screen or full dashboard without serial waterfall calls.
func (h *Handler) bootstrap(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	w.Header().Set("Cache-Control", "no-store")
	response := bootstrapResponse{
		Language: h.uiLanguage(ctx),
	}
	cookie, err := r.Cookie("jui_session")
	if err != nil || h.deps.Auth == nil {
		writeJSON(w, http.StatusOK, response)
		return
	}
	session, err := h.deps.Auth.Authenticate(ctx, cookie.Value)
	if err != nil {
		writeJSON(w, http.StatusOK, response)
		return
	}
	adminPath, _ := h.deps.Store.Setting(ctx, "admin_path")
	publicHost, _ := h.deps.Store.Setting(ctx, "public_host")
	username, _ := h.deps.Store.AdministratorUsername(ctx)
	response.Authenticated = true
	response.Session = &bootstrapSession{
		Username:           username,
		CSRFToken:          session.CSRFToken,
		AdminPath:          adminPath,
		SetupRequired:      publicHost == "",
		DefaultCredentials: h.defaultCredentials(ctx),
	}
	if response.Session.SetupRequired {
		writeJSON(w, http.StatusOK, response)
		return
	}

	dashboard := &bootstrapDashboard{
		Nodes:      []model.Node{},
		Outbounds:  []model.Outbound{},
		SystemInfo: h.systemInfoPayload(ctx),
		ServerName: h.serverName(ctx),
		PublicHost: publicHost,
	}
	if h.deps.Nodes != nil {
		if nodes, listErr := h.deps.Nodes.List(ctx); listErr == nil && nodes != nil {
			dashboard.Nodes = nodes
		}
		if outbounds, listErr := h.deps.Nodes.ListOutbounds(ctx); listErr == nil && outbounds != nil {
			dashboard.Outbounds = outbounds
		}
		if ports, portErr := h.deps.Nodes.PortSettings(ctx); portErr == nil {
			dashboard.NodePortSettings = &ports
		}
		dashboard.OutboundStrategy = h.deps.Nodes.OutboundStrategy(ctx)
		if landing, landingErr := h.deps.Nodes.Landing(ctx); landingErr == nil {
			dashboard.Landing = &landing
		}
	}
	if h.deps.Monitor != nil {
		if status, statusErr := h.deps.Monitor.Snapshot(ctx); statusErr == nil {
			dashboard.Status = &status
		}
		if traffic, trafficErr := h.deps.Monitor.TrafficSettings(ctx); trafficErr == nil {
			dashboard.TrafficSettings = &traffic
		}
	}
	if h.deps.Subscriptions != nil {
		if sub, subErr := h.subscriptionPayload(ctx); subErr == nil {
			dashboard.Subscription = sub
		}
		rules := h.deps.Subscriptions.SubscriptionRules(ctx)
		dashboard.SubscriptionRules = &rules
	}
	if prereqs, prereqErr := h.protocolPrerequisites(ctx); prereqErr == nil {
		dashboard.ProtocolPrerequisites = &prereqs
	}
	if h.deps.Fleet != nil {
		if overview, fleetErr := h.deps.Fleet.Overview(ctx); fleetErr == nil {
			dashboard.FleetOverview = &overview
		}
	}
	response.Dashboard = dashboard
	writeJSON(w, http.StatusOK, response)
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeError(w, http.StatusForbidden, "origin_rejected", "请求来源不受信任", nil)
		return
	}
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	token, session, err := h.deps.Auth.Login(r.Context(), input.Username, input.Password, sourceIP(r))
	if err != nil {
		status := http.StatusUnauthorized
		code := "invalid_credentials"
		if errors.Is(err, auth.ErrLoginLimited) || h.deps.Auth.Limited(sourceIP(r)) {
			status, code = http.StatusTooManyRequests, "login_limited"
		}
		writeError(w, status, code, "用户名或密码错误", nil)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: "jui_session", Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Expires: session.ExpiresAt, Secure: r.TLS != nil,
	})
	adminPath, _ := h.deps.Store.Setting(r.Context(), "admin_path")
	publicHost, _ := h.deps.Store.Setting(r.Context(), "public_host")
	username, _ := h.deps.Store.AdministratorUsername(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"username": username, "csrfToken": session.CSRFToken,
		"expiresAt": session.ExpiresAt, "adminPath": adminPath,
		"setupRequired":      publicHost == "",
		"defaultCredentials": h.defaultCredentials(r.Context()),
	})
}

func (h *Handler) session(w http.ResponseWriter, r *http.Request) {
	session := r.Context().Value(sessionContextKey{}).(authenticatedSession)
	adminPath, _ := h.deps.Store.Setting(r.Context(), "admin_path")
	publicHost, _ := h.deps.Store.Setting(r.Context(), "public_host")
	username, _ := h.deps.Store.AdministratorUsername(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"username": username, "csrfToken": session.CSRF,
		"adminPath": adminPath, "setupRequired": publicHost == "",
		"defaultCredentials": h.defaultCredentials(r.Context()),
	})
}

func (h *Handler) defaultCredentials(ctx context.Context) bool {
	username, err := h.deps.Store.AdministratorUsername(ctx)
	if err != nil || username != "admin" {
		return false
	}
	hash, err := h.deps.Store.PasswordHash(ctx, username)
	return err == nil && auth.VerifyPassword(hash, "admin")
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	session := r.Context().Value(sessionContextKey{}).(authenticatedSession)
	_ = h.deps.Auth.Logout(r.Context(), session.Token)
	http.SetCookie(w, &http.Cookie{
		Name: "jui_session", Value: "", Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: -1, Secure: r.TLS != nil,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) changePassword(w http.ResponseWriter, r *http.Request) {
	var input struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if err := h.deps.Auth.ChangePassword(r.Context(), input.CurrentPassword, input.NewPassword); err != nil {
		writeError(w, http.StatusBadRequest, "password_rejected", err.Error(), nil)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "jui_session", Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil})
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) getPublicHost(w http.ResponseWriter, r *http.Request) {
	value, _ := h.deps.Store.Setting(r.Context(), "public_host")
	writeJSON(w, http.StatusOK, map[string]string{"publicHost": value})
}

func (h *Handler) setPublicHost(w http.ResponseWriter, r *http.Request) {
	var input struct {
		PublicHost string `json:"publicHost"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	host, err := normalizeHost(input.PublicHost)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_public_host", err.Error(), nil)
		return
	}
	if err := h.deps.Store.SetSetting(r.Context(), "public_host", host); err != nil {
		writeError(w, http.StatusInternalServerError, "setting_failed", "保存公网地址失败", nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"publicHost": host})
}

func (h *Handler) getServerName(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"serverName": h.serverName(r.Context())})
}

func (h *Handler) setServerName(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ServerName string `json:"serverName"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	name, err := normalizeServerName(input.ServerName)
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation_failed", err.Error(), nil)
		return
	}
	if err := h.deps.Store.SetSetting(r.Context(), "server_name", name); err != nil {
		writeError(w, http.StatusInternalServerError, "setting_failed", "保存服务器名称失败", nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"serverName": name})
}

func (h *Handler) serverName(ctx context.Context) string {
	if name, err := h.deps.Store.Setting(ctx, "server_name"); err == nil && strings.TrimSpace(name) != "" {
		return strings.TrimSpace(name)
	}
	return "J-UI"
}

func (h *Handler) getCountry(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"countryCode": h.countryCode(r.Context())})
}

func (h *Handler) setCountry(w http.ResponseWriter, r *http.Request) {
	var input struct {
		CountryCode string `json:"countryCode"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	code, err := normalizeCountryCode(input.CountryCode)
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation_failed", err.Error(), nil)
		return
	}
	if err := h.deps.Store.SetSetting(r.Context(), "country_code", code); err != nil {
		writeError(w, http.StatusInternalServerError, "setting_failed", "保存国家失败", nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"countryCode": code})
}

func (h *Handler) countryCode(ctx context.Context) string {
	if saved, err := h.deps.Store.Setting(ctx, "country_code"); err == nil {
		if code, normalizeErr := normalizeCountryCode(saved); normalizeErr == nil {
			return code
		}
	}
	if code, err := normalizeCountryCode(monitor.SystemInfo().CountryCode); err == nil {
		return code
	}
	if h.deps.MockMode {
		return ""
	}
	ip := h.countryLookupIP(ctx)
	if ip == nil {
		return ""
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, countryLookupBaseURL+ip.String(), nil)
	if err != nil {
		return ""
	}
	client := &http.Client{Timeout: 8 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return ""
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return ""
	}
	var result struct {
		CountryCode string `json:"countryCode"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&result); err != nil {
		return ""
	}
	code, err := normalizeCountryCode(result.CountryCode)
	if err != nil {
		return ""
	}
	_ = h.deps.Store.SetSetting(ctx, "country_code", code)
	return code
}

func (h *Handler) countryLookupIP(ctx context.Context) net.IP {
	if value, err := h.deps.Store.Setting(ctx, "public_host"); err == nil {
		if ip := net.ParseIP(strings.Trim(strings.TrimSpace(value), "[]")); ip != nil {
			return ip
		}
	}
	info := monitor.SystemInfo()
	if ip := net.ParseIP(info.IPv4); ip != nil && !ip.IsPrivate() {
		return ip
	}
	return nil
}

func normalizeCountryCode(value string) (string, error) {
	code := strings.ToUpper(strings.TrimSpace(value))
	if len(code) != 2 || code[0] < 'A' || code[0] > 'Z' || code[1] < 'A' || code[1] > 'Z' {
		return "", errors.New("国家必须使用两位 ISO 代码，例如 JP 或 SG")
	}
	return code, nil
}

func normalizeServerName(value string) (string, error) {
	name := strings.TrimSpace(value)
	if name == "" {
		return "", errors.New("服务器名称不能为空")
	}
	if len([]rune(name)) > 64 {
		return "", errors.New("服务器名称不能超过 64 个字符")
	}
	if strings.Contains(name, "丨") {
		return "", errors.New("服务器名称不能包含节点名称分隔符“丨”")
	}
	for _, character := range name {
		if unicode.IsControl(character) {
			return "", errors.New("服务器名称不能包含控制字符")
		}
	}
	return name, nil
}

func (h *Handler) uiLanguage(ctx context.Context) string {
	language, err := h.deps.Store.Setting(ctx, "ui_language")
	if err != nil || (language != "zh-CN" && language != "en") {
		return "zh-CN"
	}
	return language
}

func (h *Handler) getLanguage(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"language": h.uiLanguage(r.Context())})
}

func (h *Handler) setLanguage(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Language string `json:"language"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.Language != "zh-CN" && input.Language != "en" {
		writeError(w, http.StatusBadRequest, "validation_failed", "界面语言只能是 zh-CN 或 en", nil)
		return
	}
	if err := h.deps.Store.SetSetting(r.Context(), "ui_language", input.Language); err != nil {
		writeError(w, http.StatusInternalServerError, "setting_failed", "保存界面语言失败", nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"language": input.Language})
}

func (h *Handler) getNodeStartPort(w http.ResponseWriter, r *http.Request) {
	settings, err := h.deps.Nodes.PortSettings(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (h *Handler) setNodeStartPort(w http.ResponseWriter, r *http.Request) {
	var input struct {
		StartPort int `json:"startPort"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	settings, err := h.deps.Nodes.SetStartPort(r.Context(), input.StartPort)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

type protocolPrerequisites struct {
	HTTPSIngressEnabled     bool   `json:"httpsIngressEnabled"`
	HTTPSIngressDomain      string `json:"httpsIngressDomain"`
	HTTPSIngressVerifiedAt  string `json:"httpsIngressVerifiedAt,omitempty"`
	HTTPSIngressSimulated   bool   `json:"httpsIngressSimulated,omitempty"`
	CloudflareTunnelEnabled bool   `json:"cloudflareTunnelEnabled"`
	CloudflareTunnelDomain  string `json:"cloudflareTunnelDomain"`
	CloudflareOriginPort    int    `json:"cloudflareTunnelOriginPort,omitempty"`
	CloudflareVerifiedAt    string `json:"cloudflareTunnelVerifiedAt,omitempty"`
	CloudflareSimulated     bool   `json:"cloudflareTunnelSimulated,omitempty"`
	CertificateMode         string `json:"certificateMode"`
	CertificatePath         string `json:"certificatePath,omitempty"`
	CertificateKeyPath      string `json:"certificateKeyPath,omitempty"`
	CertificateReady        bool   `json:"certificateReady"`
	CertificateServerName   string `json:"certificateServerName,omitempty"`
}

type protocolPrerequisiteUpdate struct {
	Target     string `json:"target"`
	Action     string `json:"action"`
	Domain     string `json:"domain"`
	OriginPort int    `json:"originPort,omitempty"`
}

func (h *Handler) getProtocolPrerequisites(w http.ResponseWriter, r *http.Request) {
	settings, err := h.protocolPrerequisites(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "setting_failed", "读取协议前置配置失败", nil)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (h *Handler) setProtocolPrerequisites(w http.ResponseWriter, r *http.Request) {
	h.settings.Lock()
	defer h.settings.Unlock()

	var input protocolPrerequisiteUpdate
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.Target != "https" && input.Target != "cloudflare" {
		writeError(w, http.StatusBadRequest, "invalid_prerequisite_target", "请选择要配置的入口类型", nil)
		return
	}
	settings, err := h.protocolPrerequisites(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "setting_failed", "读取协议前置配置失败", nil)
		return
	}
	if input.Action == "clear" {
		inUse, inUseErr := h.protocolPrerequisiteInUse(r.Context(), input.Target)
		if inUseErr != nil {
			writeServiceError(w, inUseErr)
			return
		}
		if inUse {
			writeError(w, http.StatusConflict, "prerequisite_in_use", "请先停用依赖该配置的节点", nil)
			return
		}
		if input.Target == "https" {
			settings.HTTPSIngressEnabled = false
			settings.HTTPSIngressDomain = ""
			settings.HTTPSIngressVerifiedAt = ""
			settings.HTTPSIngressSimulated = false
		} else {
			settings.CloudflareTunnelEnabled = false
			settings.CloudflareTunnelDomain = ""
			settings.CloudflareOriginPort = 0
			settings.CloudflareVerifiedAt = ""
			settings.CloudflareSimulated = false
		}
	} else if input.Action == "verify" {
		domain, domainErr := normalizeHost(input.Domain)
		if domainErr != nil || net.ParseIP(domain) != nil || !strings.Contains(domain, ".") {
			writeError(w, http.StatusBadRequest, "invalid_prerequisite_domain", "必须填写有效的公网域名", nil)
			return
		}
		if input.Target == "cloudflare" && input.OriginPort != 0 &&
			(input.OriginPort < 1 || input.OriginPort > 65535) {
			writeError(w, http.StatusBadRequest, "invalid_origin_port", "Tunnel 本机入口端口必须在 1 到 65535 之间", nil)
			return
		}
		currentDomain := settings.CloudflareTunnelDomain
		if input.Target == "https" {
			currentDomain = settings.HTTPSIngressDomain
		}
		if currentDomain != "" && !strings.EqualFold(currentDomain, domain) {
			inUse, inUseErr := h.protocolPrerequisiteInUse(r.Context(), input.Target)
			if inUseErr != nil {
				writeServiceError(w, inUseErr)
				return
			}
			if inUse {
				writeError(w, http.StatusConflict, "prerequisite_in_use", "请先停用依赖旧域名的节点", nil)
				return
			}
		}
		cloudflareOriginPort := input.OriginPort
		if !h.deps.MockMode {
			var verifyErr error
			if input.Target == "https" {
				if h.deps.VerifyHTTPSIngress == nil {
					writeError(w, http.StatusInternalServerError, "prerequisite_check_unavailable", "当前安装未提供 HTTPS 入口检测器", nil)
					return
				}
				verifyErr = h.deps.VerifyHTTPSIngress(r.Context(), domain)
			} else {
				if h.deps.VerifyCloudflareTunnel == nil {
					writeError(w, http.StatusInternalServerError, "prerequisite_check_unavailable", "当前安装未提供 Tunnel 检测器", nil)
					return
				}
				cloudflareOriginPort, verifyErr = h.deps.VerifyCloudflareTunnel(r.Context(), domain, input.OriginPort)
			}
			if verifyErr != nil {
				writeError(w, http.StatusConflict, "prerequisite_check_failed", "配置尚未通过检测："+verifyErr.Error(), nil)
				return
			}
		}
		verifiedAt := time.Now().UTC().Format(time.RFC3339)
		if input.Target == "https" {
			settings.HTTPSIngressEnabled = true
			settings.HTTPSIngressDomain = domain
			settings.HTTPSIngressVerifiedAt = verifiedAt
			settings.HTTPSIngressSimulated = h.deps.MockMode
		} else {
			settings.CloudflareTunnelEnabled = true
			settings.CloudflareTunnelDomain = domain
			settings.CloudflareOriginPort = cloudflareOriginPort
			settings.CloudflareVerifiedAt = verifiedAt
			settings.CloudflareSimulated = h.deps.MockMode
		}
	} else {
		writeError(w, http.StatusBadRequest, "invalid_prerequisite_action", "配置动作必须是 verify 或 clear", nil)
		return
	}
	encoded, err := json.Marshal(settings)
	if err != nil || h.deps.Store.SetSetting(r.Context(), "protocol_prerequisites", string(encoded)) != nil {
		writeError(w, http.StatusInternalServerError, "setting_failed", "保存协议前置配置失败", nil)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (h *Handler) protocolPrerequisites(ctx context.Context) (protocolPrerequisites, error) {
	var settings protocolPrerequisites
	value, err := h.deps.Store.Setting(ctx, "protocol_prerequisites")
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return settings, err
	}
	if value != "" {
		if err := json.Unmarshal([]byte(value), &settings); err != nil {
			return settings, err
		}
	}
	var certificateDefaults struct {
		Mode        string `json:"mode"`
		Certificate string `json:"certificatePath"`
		PrivateKey  string `json:"keyPath"`
	}
	if defaults, defaultsErr := h.deps.Store.Setting(ctx, "certificate_defaults"); defaultsErr == nil {
		if json.Unmarshal([]byte(defaults), &certificateDefaults) == nil {
			settings.CertificateMode = certificateDefaults.Mode
			settings.CertificatePath = certificateDefaults.Certificate
			settings.CertificateKeyPath = certificateDefaults.PrivateKey
		}
	}
	if settings.CertificateMode != "manual" {
		settings.CertificateMode = "auto"
		settings.CertificatePath = ""
		settings.CertificateKeyPath = ""
	}
	certificateHost, _ := h.deps.Store.Setting(ctx, "management_host")
	if certificateHost == "" {
		certificateHost = settings.HTTPSIngressDomain
	}
	if certificateHost == "" {
		certificateHost, _ = h.deps.Store.Setting(ctx, "public_host")
	}
	if certificateHost != "" {
		if settings.CertificateMode == "auto" {
			settings.CertificateReady = h.deps.Nodes.VerifyAutomaticCertificate(certificateHost) == nil
		} else {
			settings.CertificateReady = h.deps.Nodes.VerifyCertificate(certificateHost, settings.CertificatePath, settings.CertificateKeyPath) == nil
		}
		if settings.CertificateReady {
			settings.CertificateServerName = certificateHost
		}
	}
	// Legacy checkbox-only records were never verified and must not unlock protocols.
	if settings.HTTPSIngressVerifiedAt == "" || (!h.deps.MockMode && settings.HTTPSIngressSimulated) {
		settings.HTTPSIngressEnabled = false
	}
	if settings.CloudflareVerifiedAt == "" || (!h.deps.MockMode && settings.CloudflareSimulated) {
		settings.CloudflareTunnelEnabled = false
	}
	return settings, nil
}

func (h *Handler) requireProtocolPrerequisite(
	w http.ResponseWriter,
	ctx context.Context,
	protocol string,
	serverName string,
	nodePort int,
) bool {
	if err := h.checkProtocolPrerequisite(ctx, protocol, serverName, nodePort); err != nil {
		writeServiceError(w, err)
		return false
	}
	return true
}

func (h *Handler) checkProtocolPrerequisite(
	ctx context.Context,
	protocol string,
	serverName string,
	nodePort int,
) error {
	if h.deps.MockMode || (protocol != model.ProtocolVLESSWSTLS && protocol != model.ProtocolVLESSArgo) {
		return nil
	}
	if protocol == model.ProtocolVLESSWSTLS && !model.CloudflareHTTPSPort(nodePort) {
		return problem.New(problem.Conflict, "unsupported_websocket_port", "VLESS-WS 必须使用 Cloudflare 支持的 HTTPS 端口：443、2053、2083、2087、2096 或 8443", nil)
	}
	settings, err := h.protocolPrerequisites(ctx)
	if err != nil {
		return problem.New(problem.Internal, "setting_failed", "读取协议前置配置失败", err)
	}
	expectedDomain := settings.HTTPSIngressDomain
	missingMessage := "VLESS-WS 需要先验证 HTTPS 入口域名"
	if protocol == model.ProtocolVLESSArgo {
		expectedDomain = settings.CloudflareTunnelDomain
		missingMessage = "Argo 需要先验证 Cloudflare Tunnel 域名"
	}
	enabled := settings.HTTPSIngressEnabled
	if protocol == model.ProtocolVLESSArgo {
		enabled = settings.CloudflareTunnelEnabled
	}
	if !enabled || expectedDomain == "" {
		return problem.New(problem.Conflict, "protocol_prerequisite_missing", missingMessage, nil)
	}
	if !strings.EqualFold(strings.TrimSpace(serverName), expectedDomain) {
		return problem.New(problem.Conflict, "protocol_domain_mismatch", "节点域名必须与已验证的前置配置域名一致", nil)
	}
	var verifyErr error
	if protocol == model.ProtocolVLESSArgo {
		if h.deps.VerifyCloudflareTunnel == nil {
			return problem.New(problem.Internal, "prerequisite_check_unavailable", "当前安装未提供 Tunnel 检测器", nil)
		}
		var originPort int
		originPort, verifyErr = h.deps.VerifyCloudflareTunnel(ctx, expectedDomain, settings.CloudflareOriginPort)
		if verifyErr == nil && originPort != nodePort {
			return problem.New(problem.Conflict, "tunnel_origin_mismatch", fmt.Sprintf("Argo 监听端口必须与 Tunnel 本机入口端口 %d 一致", originPort), nil)
		}
	} else {
		if h.deps.VerifyHTTPSIngress == nil {
			return problem.New(problem.Internal, "prerequisite_check_unavailable", "当前安装未提供 HTTPS 入口检测器", nil)
		}
		verifyErr = h.deps.VerifyHTTPSIngress(ctx, expectedDomain)
	}
	if verifyErr != nil {
		if protocol == model.ProtocolVLESSArgo {
			settings.CloudflareTunnelEnabled = false
			settings.CloudflareOriginPort = 0
			settings.CloudflareVerifiedAt = ""
		} else {
			settings.HTTPSIngressEnabled = false
			settings.HTTPSIngressVerifiedAt = ""
		}
		if encoded, marshalErr := json.Marshal(settings); marshalErr == nil {
			_ = h.deps.Store.SetSetting(context.WithoutCancel(ctx), "protocol_prerequisites", string(encoded))
		}
		return problem.New(problem.Conflict, "prerequisite_check_failed", "前置配置已失效，请重新检测："+verifyErr.Error(), verifyErr)
	}
	return nil
}

func (h *Handler) protocolPrerequisiteInUse(ctx context.Context, target string) (bool, error) {
	protocol := model.ProtocolVLESSArgo
	if target == "https" {
		protocol = model.ProtocolVLESSWSTLS
	}
	nodes, err := h.deps.Nodes.List(ctx)
	if err != nil {
		return false, err
	}
	for _, node := range nodes {
		if node.Enabled && node.Protocol == protocol {
			return true, nil
		}
	}
	return false, nil
}

func nodeServerName(settings map[string]any) string {
	value, _ := settings["server_name"].(string)
	return strings.TrimSpace(value)
}

func (h *Handler) listNodes(w http.ResponseWriter, r *http.Request) {
	nodes, err := h.deps.Nodes.List(r.Context())
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nodes)
}

func (h *Handler) listOutbounds(w http.ResponseWriter, r *http.Request) {
	outbounds, err := h.deps.Nodes.ListOutbounds(r.Context())
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, outbounds)
}

func (h *Handler) getLanding(w http.ResponseWriter, r *http.Request) {
	view, err := h.deps.Nodes.Landing(r.Context())
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) getLandingScript(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]string{"script": nodeservice.LandingSetupScript()})
}

func (h *Handler) setLanding(w http.ResponseWriter, r *http.Request) {
	var input nodeservice.LandingInput
	if !decodeJSON(w, r, &input) {
		return
	}
	view, err := h.deps.Nodes.SetLanding(r.Context(), input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) getLandingRules(w http.ResponseWriter, r *http.Request) {
	view, err := h.deps.Nodes.LandingRules(r.Context())
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) setLandingRules(w http.ResponseWriter, r *http.Request) {
	var input nodeservice.LandingRulesInput
	if !decodeJSON(w, r, &input) {
		return
	}
	view, err := h.deps.Nodes.SetLandingRules(r.Context(), input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) refreshLandingRules(w http.ResponseWriter, r *http.Request) {
	var input nodeservice.LandingRuleSourceInput
	if !decodeJSON(w, r, &input) {
		return
	}
	view, err := h.deps.Nodes.UpdateLandingRuleSource(r.Context(), input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) createOutbound(w http.ResponseWriter, r *http.Request) {
	var input nodeservice.OutboundInput
	if !decodeJSON(w, r, &input) {
		return
	}
	outbound, err := h.deps.Nodes.CreateOutbound(r.Context(), input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, outbound)
}

func (h *Handler) updateOutbound(w http.ResponseWriter, r *http.Request) {
	var input nodeservice.OutboundInput
	if !decodeJSON(w, r, &input) {
		return
	}
	outbound, err := h.deps.Nodes.UpdateOutbound(r.Context(), pathID(r, "id"), input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, outbound)
}

func (h *Handler) deleteOutbound(w http.ResponseWriter, r *http.Request) {
	if err := h.deps.Nodes.DeleteOutbound(r.Context(), pathID(r, "id")); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) checkOutbound(w http.ResponseWriter, r *http.Request) {
	outbound, err := h.deps.Nodes.CheckOutbound(r.Context(), pathID(r, "id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, outbound)
}

type residentialManualInput struct {
	NodeID          int64  `json:"nodeId"`
	Type            string `json:"type"`
	Server          string `json:"server"`
	Port            int    `json:"port"`
	Username        string `json:"username"`
	Password        string `json:"password"`
	DurationMinutes int    `json:"durationMinutes"` // Accepted for compatibility; manual nodes are permanent.
}

func (h *Handler) createManualResidentialNode(w http.ResponseWriter, r *http.Request) {
	var input residentialManualInput
	if !decodeJSON(w, r, &input) {
		return
	}
	h.settings.Lock()
	defer h.settings.Unlock()
	sourceNode, err := h.deps.Nodes.Get(r.Context(), input.NodeID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if sourceNode.Protocol == model.ProtocolVLESSArgo {
		writeError(w, http.StatusConflict, "unsupported_residential_protocol", "Argo 绑定固定 Tunnel 端口，不能作为静态代理节点模板", nil)
		return
	}
	if !h.requireProtocolPrerequisite(w, r.Context(), sourceNode.Protocol, nodeServerName(sourceNode.Settings), sourceNode.Port) {
		return
	}
	outbound, err := h.deps.Nodes.CreateOutbound(r.Context(), nodeservice.OutboundInput{
		Name: "静态代理-" + sourceNode.Name, Type: input.Type, Server: input.Server,
		Port: input.Port, Enabled: true, Username: input.Username, Password: input.Password,
		CredentialMode: "replace",
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if _, err := h.deps.Nodes.CheckOutbound(r.Context(), outbound.ID); err != nil {
		_ = h.deps.Nodes.DeleteOutbound(context.WithoutCancel(r.Context()), outbound.ID)
		writeServiceError(w, err)
		return
	}
	node, err := h.deps.Nodes.CloneTemporary(
		r.Context(), sourceNode.ID, residentialNodeName(h.serverName(r.Context()), sourceNode.Protocol),
		outbound.ID, nil, "manual", "",
	)
	if err != nil {
		_ = h.deps.Nodes.DeleteOutbound(context.WithoutCancel(r.Context()), outbound.ID)
		writeServiceError(w, err)
		return
	}
	uri, err := h.deps.Subscriptions.NodeURI(r.Context(), node.ID)
	if err != nil {
		_ = h.deps.Nodes.Delete(context.WithoutCancel(r.Context()), node.ID)
		_ = h.deps.Nodes.DeleteOutbound(context.WithoutCancel(r.Context()), outbound.ID)
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"node": node, "uri": uri, "source": "manual", "permanent": true,
	})
}

func (h *Handler) deleteResidentialNode(w http.ResponseWriter, r *http.Request) {
	node, err := h.deps.Nodes.Get(r.Context(), pathID(r, "id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	source := nodeservice.TemporarySource(node)
	if source == "" || node.OutboundID == nil {
		writeError(w, http.StatusConflict, "not_temporary_node", "该节点不是静态代理专属节点", nil)
		return
	}
	if err := h.deps.Nodes.Delete(r.Context(), node.ID); err != nil {
		writeServiceError(w, err)
		return
	}
	remaining, listErr := h.deps.Nodes.List(context.WithoutCancel(r.Context()))
	if listErr != nil {
		writeServiceError(w, listErr)
		return
	}
	stillUsed := false
	for _, current := range remaining {
		if current.OutboundID != nil && *current.OutboundID == *node.OutboundID {
			stillUsed = true
			break
		}
	}
	if !stillUsed {
		err = h.deps.Nodes.DeleteOutbound(context.WithoutCancel(r.Context()), *node.OutboundID)
	}
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func residentialNodeName(serverName, protocol string) string {
	return strings.TrimSpace(serverName) + "丨S丨" + residentialProtocolLabel(protocol) + "_0"
}

func residentialProtocolLabel(protocol string) string {
	labels := map[string]string{
		"vless_reality":      "XTLS-Reality",
		"vless_grpc_reality": "gRPC-Reality", "vless_ws_tls": "VLESS-WS",
		"vless_argo": "Argo", "trojan_tls": "Trojan", "hysteria2": "Hysteria2",
		"tuic": "TUIC", "anytls": "AnyTLS", "anytls_reality": "AnyTLS-Reality",
	}
	if label := labels[protocol]; label != "" {
		return label
	}
	return protocol
}

func (h *Handler) createNode(w http.ResponseWriter, r *http.Request) {
	var input nodeservice.CreateInput
	if !decodeJSON(w, r, &input) {
		return
	}
	h.settings.Lock()
	defer h.settings.Unlock()
	if !h.requireProtocolPrerequisite(w, r.Context(), input.Protocol, nodeServerName(input.Settings), input.Port) {
		return
	}
	node, err := h.deps.Nodes.Create(r.Context(), input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, node)
}

func (h *Handler) getNode(w http.ResponseWriter, r *http.Request) {
	node, err := h.deps.Nodes.Get(r.Context(), pathID(r, "id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, node)
}

func (h *Handler) updateNode(w http.ResponseWriter, r *http.Request) {
	var input nodeservice.UpdateInput
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.Enabled {
		h.settings.Lock()
		defer h.settings.Unlock()
		current, err := h.deps.Nodes.Get(r.Context(), pathID(r, "id"))
		if err != nil {
			writeServiceError(w, err)
			return
		}
		if !h.requireProtocolPrerequisite(w, r.Context(), current.Protocol, nodeServerName(input.Settings), input.Port) {
			return
		}
	}
	node, err := h.deps.Nodes.Update(r.Context(), pathID(r, "id"), input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, node)
}

func (h *Handler) deleteNode(w http.ResponseWriter, r *http.Request) {
	if err := h.deps.Nodes.Delete(r.Context(), pathID(r, "id")); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) enableNode(w http.ResponseWriter, r *http.Request) {
	h.setNodeEnabled(w, r, true)
}

func (h *Handler) disableNode(w http.ResponseWriter, r *http.Request) {
	h.setNodeEnabled(w, r, false)
}

func (h *Handler) setNodeEnabled(w http.ResponseWriter, r *http.Request, enabled bool) {
	if enabled {
		h.settings.Lock()
		defer h.settings.Unlock()
		current, err := h.deps.Nodes.Get(r.Context(), pathID(r, "id"))
		if err != nil {
			writeServiceError(w, err)
			return
		}
		if !h.requireProtocolPrerequisite(w, r.Context(), current.Protocol, nodeServerName(current.Settings), current.Port) {
			return
		}
	}
	node, err := h.deps.Nodes.SetEnabled(r.Context(), pathID(r, "id"), enabled)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, node)
}

func (h *Handler) cloneNode(w http.ResponseWriter, r *http.Request) {
	node, err := h.deps.Nodes.Clone(r.Context(), pathID(r, "id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, node)
}

func (h *Handler) exportNode(w http.ResponseWriter, r *http.Request) {
	uri, err := h.deps.Subscriptions.NodeURI(r.Context(), pathID(r, "id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"uri": uri})
}

func (h *Handler) exportClient(w http.ResponseWriter, r *http.Request) {
	uri, err := h.deps.Subscriptions.ClientURI(
		r.Context(), pathID(r, "id"), pathID(r, "clientId"),
	)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"uri": uri})
}

func (h *Handler) listClients(w http.ResponseWriter, r *http.Request) {
	clients, err := h.deps.Nodes.Clients(r.Context(), pathID(r, "id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, clients)
}

func (h *Handler) createClient(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name string `json:"name"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	client, err := h.deps.Nodes.AddClient(r.Context(), pathID(r, "id"), input.Name)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, client)
}

func (h *Handler) updateClient(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name    string `json:"name"`
		Enabled bool   `json:"enabled"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	err := h.deps.Nodes.UpdateClient(
		r.Context(), pathID(r, "id"), pathID(r, "clientId"), input.Name, input.Enabled, false,
	)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) resetClient(w http.ResponseWriter, r *http.Request) {
	clients, err := h.deps.Nodes.Clients(r.Context(), pathID(r, "id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	clientID := pathID(r, "clientId")
	for _, client := range clients {
		if client.ID == clientID {
			err = h.deps.Nodes.UpdateClient(r.Context(), client.NodeID, client.ID, client.Name, client.Enabled, true)
			if err != nil {
				writeServiceError(w, err)
				return
			}
			uri, err := h.deps.Subscriptions.ClientURI(r.Context(), client.NodeID, client.ID)
			if err != nil {
				writeServiceError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]string{"uri": uri})
			return
		}
	}
	writeError(w, http.StatusNotFound, "not_found", "客户端不存在", nil)
}

func (h *Handler) deleteClient(w http.ResponseWriter, r *http.Request) {
	err := h.deps.Nodes.DeleteClient(r.Context(), pathID(r, "id"), pathID(r, "clientId"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) subscriptionPayload(ctx context.Context) (map[string]string, error) {
	token, err := h.deps.Subscriptions.CurrentToken(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]string{
		"token":            token,
		"autoPath":         "/sub/" + token,
		"base64Path":       "/sub/" + token + "?format=base64",
		"v2rayNPath":       "/sub/" + token + "?format=v2rayn",
		"shadowrocketPath": "/sub/" + token + "?format=shadowrocket",
		"clashPath":        "/sub/" + token + "?format=clash",
		"clashGlobalPath":  "/sub/" + token + "?format=clash&profile=global",
		"singBoxPath":      "/sub/" + token + "?format=singbox",
	}, nil
}

func (h *Handler) subscriptionInfo(w http.ResponseWriter, r *http.Request) {
	payload, err := h.subscriptionPayload(r.Context())
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (h *Handler) resetSubscription(w http.ResponseWriter, r *http.Request) {
	token, err := h.deps.Subscriptions.ResetToken(r.Context())
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": token})
}

func (h *Handler) subscriptionPreview(w http.ResponseWriter, r *http.Request) {
	preview, err := h.deps.Subscriptions.PreviewWithProfile(r.Context(), r.URL.Query().Get("format"), r.URL.Query().Get("profile"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (h *Handler) renderSubscription(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.URL.Path, "/sub/")
	if token == "" || strings.Contains(token, "/") {
		writeError(w, http.StatusNotFound, "not_found", "订阅不存在", nil)
		return
	}
	rawFormat := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	profile := r.URL.Query().Get("profile")
	format := rawFormat
	if rawFormat == "" || rawFormat == subscription.FormatAuto {
		w.Header().Add("Vary", "User-Agent")
		w.Header().Add("Vary", "Accept")
		format, _ = subscription.DetectClientFormat(r.UserAgent(), r.Header.Get("Accept"))
	}
	if format == subscription.FormatHTML {
		h.renderSubscriptionHTML(w, r, token)
		return
	}
	body, contentType, err := h.deps.Subscriptions.RenderWithProfile(r.Context(), token, format, profile)
	if err != nil {
		if database.IsNotFound(err) {
			writeError(w, http.StatusNotFound, "not_found", "订阅不存在", nil)
			return
		}
		writeServiceError(w, err)
		return
	}
	w.Header().Set("Content-Type", contentType)
	filename := "j-ui-subscription.txt"
	if format == "clash" {
		if strings.EqualFold(strings.TrimSpace(profile), subscription.ClashProfileGlobal) {
			filename = "j-ui-subscription-global.yaml"
		} else {
			filename = "j-ui-subscription.yaml"
		}
	} else if format == "singbox" {
		filename = "j-ui-subscription.json"
	} else if format == "v2rayn" || format == "shadowrocket" {
		filename = "j-ui-" + format + ".txt"
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Profile-Update-Interval", "24")
	title := "J-UI"
	if storedName, nameErr := h.deps.Store.Setting(r.Context(), "server_name"); nameErr == nil && strings.TrimSpace(storedName) != "" {
		title = strings.TrimSpace(storedName)
	}
	w.Header().Set("Profile-Title", "base64:"+base64.StdEncoding.EncodeToString([]byte(title)))
	if h.deps.Monitor != nil {
		if snapshot, snapshotErr := h.deps.Monitor.Snapshot(r.Context()); snapshotErr == nil {
			w.Header().Set("Subscription-Userinfo", subscriptionUserinfo(snapshot.Network, time.Now()))
		}
	}
	_, _ = w.Write(body)
}

func (h *Handler) getAlertSettings(w http.ResponseWriter, r *http.Request) {
	if h.deps.Notify == nil {
		writeError(w, http.StatusServiceUnavailable, "alerts_unavailable", "告警服务未启用", nil)
		return
	}
	view, err := h.deps.Notify.Settings(r.Context())
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) setAlertSettings(w http.ResponseWriter, r *http.Request) {
	if h.deps.Notify == nil {
		writeError(w, http.StatusServiceUnavailable, "alerts_unavailable", "告警服务未启用", nil)
		return
	}
	var input model.AlertSettingsInput
	if !decodeJSON(w, r, &input) {
		return
	}
	view, err := h.deps.Notify.UpdateSettings(r.Context(), input)
	if err != nil {
		if errors.Is(err, notify.ErrValidation) {
			writeError(w, http.StatusBadRequest, "validation_failed", strings.TrimPrefix(err.Error(), notify.ErrValidation.Error()+": "), nil)
			return
		}
		writeInternal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) testAlertSettings(w http.ResponseWriter, r *http.Request) {
	if h.deps.Notify == nil {
		writeError(w, http.StatusServiceUnavailable, "alerts_unavailable", "告警服务未启用", nil)
		return
	}
	var body struct {
		Channel string `json:"channel"`
	}
	if r.ContentLength != 0 && !decodeJSON(w, r, &body) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	results, err := h.deps.Notify.Test(ctx, body.Channel)
	if err != nil {
		if errors.Is(err, notify.ErrValidation) {
			writeError(w, http.StatusBadRequest, "validation_failed", strings.TrimPrefix(err.Error(), notify.ErrValidation.Error()+": "), nil)
			return
		}
		writeInternal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

func (h *Handler) systemStatus(w http.ResponseWriter, r *http.Request) {
	status, err := h.deps.Monitor.Snapshot(r.Context())
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (h *Handler) getTrafficSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := h.deps.Monitor.TrafficSettings(r.Context())
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (h *Handler) setTrafficSettings(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ResetDay            int     `json:"resetDay"`
		BillingMode         string  `json:"billingMode"`
		QuotaBytes          uint64  `json:"quotaBytes"`
		CalibratedUsedBytes *uint64 `json:"calibratedUsedBytes,omitempty"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	updated, err := h.deps.Monitor.UpdateTrafficSettings(r.Context(), model.TrafficSettings{
		ResetDay:    input.ResetDay,
		BillingMode: input.BillingMode,
		QuotaBytes:  input.QuotaBytes,
	}, input.CalibratedUsedBytes)
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (h *Handler) getOutboundStrategy(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"strategy": h.deps.Nodes.OutboundStrategy(r.Context()),
	})
}

func (h *Handler) setOutboundStrategy(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Strategy string `json:"strategy"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	h.settings.Lock()
	defer h.settings.Unlock()
	updated, err := h.deps.Nodes.SetOutboundStrategy(r.Context(), input.Strategy)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	h.deps.Monitor.InvalidateCache()
	writeJSON(w, http.StatusOK, map[string]string{"strategy": updated})
}

func (h *Handler) getSubscriptionRules(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.deps.Subscriptions.SubscriptionRules(r.Context()))
}

func (h *Handler) setSubscriptionRules(w http.ResponseWriter, r *http.Request) {
	var input model.SubscriptionRules
	if !decodeJSON(w, r, &input) {
		return
	}
	updated, err := h.deps.Subscriptions.SetSubscriptionRules(r.Context(), input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (h *Handler) systemInfoPayload(ctx context.Context) monitor.Info {
	info := monitor.SystemInfo()
	if code := h.countryCode(ctx); code != "" {
		info.CountryCode = code
	}
	info.MockMode = h.deps.MockMode
	return info
}

func (h *Handler) systemInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.systemInfoPayload(r.Context()))
}

func (h *Handler) systemLogs(w http.ResponseWriter, r *http.Request) {
	limit := 200
	if requested, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && requested >= 1 && requested <= 500 {
		limit = requested
	}
	output, err := exec.CommandContext(
		r.Context(), "journalctl", "-u", "j-ui.service", "-u", "j-ui-sing-box.service",
		"--no-pager", "-n", strconv.Itoa(limit), "-o", "short-iso",
	).CombinedOutput()
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"logs": string(output)})
}

func (h *Handler) systemBackup(w http.ResponseWriter, r *http.Request) {
	if h.deps.Backup == nil {
		writeError(w, http.StatusConflict, "operation_unavailable", "当前运行模式不支持备份", nil)
		return
	}
	directory, err := os.MkdirTemp("", "j-ui-web-backup-*")
	if err != nil {
		writeInternal(w, err)
		return
	}
	defer os.RemoveAll(directory)
	path := filepath.Join(directory, "j-ui-backup.tar.gz")
	if err := h.deps.Backup(r.Context(), path); err != nil {
		_ = h.deps.Store.RecordEvent(r.Context(), "error", "backup_failed", "备份生成失败，未提供不完整文件")
		writeInternal(w, fmt.Errorf("backup failed: %w", err))
		return
	}
	_ = h.deps.Store.RecordEvent(r.Context(), "info", "backup_created", "数据库、配置和实例密钥备份已生成")
	file, err := os.Open(path)
	if err != nil {
		writeInternal(w, err)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		writeInternal(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="j-ui-backup.tar.gz"`)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "j-ui-backup.tar.gz", info.ModTime(), file)
}

func (h *Handler) events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "stream_unsupported", "服务器不支持事件流", nil)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	authenticated := r.Context().Value(sessionContextKey{}).(authenticatedSession)
	fleetTick := 0
	for {
		if _, err := h.deps.Auth.Authenticate(r.Context(), authenticated.Token); err != nil {
			return
		}
		snapshot, err := h.deps.Monitor.Snapshot(r.Context())
		if err == nil {
			payload, _ := json.Marshal(snapshot)
			_, _ = fmt.Fprintf(w, "event: status\ndata: %s\n\n", payload)
			flusher.Flush()
		}
		// 每 2 个 tick（4 秒）推送一次精简版总控数据，前端无需额外 EventSource 或轮询。
		if fleetTick%2 == 0 && h.deps.Fleet != nil {
			if overview, fleetErr := h.deps.Fleet.Overview(r.Context()); fleetErr == nil {
				payload, _ := json.Marshal(overview)
				_, _ = fmt.Fprintf(w, "event: fleet\ndata: %s\n\n", payload)
				flusher.Flush()
			}
		}
		fleetTick++
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
		}
	}
}

func (h *Handler) restart(w http.ResponseWriter, r *http.Request) {
	if h.deps.Restart == nil {
		writeError(w, http.StatusConflict, "operation_unavailable", "当前运行模式不支持重启", nil)
		return
	}
	if err := h.deps.Restart(r.Context()); err != nil {
		_ = h.deps.Store.RecordEvent(r.Context(), "warning", "restart_failed", "J-UI 重启任务提交失败")
		writeError(w, http.StatusConflict, "operation_failed", "无法提交重启任务", err.Error())
		return
	}
	_ = h.deps.Store.RecordEvent(r.Context(), "info", "restart_queued", "J-UI 重启任务已提交")
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "queued"})
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	if h.deps.Update == nil {
		writeError(w, http.StatusConflict, "operation_unavailable", "当前运行模式不支持更新", nil)
		return
	}
	if err := h.deps.Update(r.Context()); err != nil {
		_ = h.deps.Store.RecordEvent(r.Context(), "warning", "update_failed", "在线更新任务提交失败")
		writeError(w, http.StatusConflict, "operation_failed", "无法提交更新任务", err.Error())
		return
	}
	_ = h.deps.Store.RecordEvent(r.Context(), "info", "update_queued", "在线更新任务已提交，更新前将自动备份")
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "queued"})
}

func (h *Handler) frontendFile(w http.ResponseWriter, r *http.Request) {
	adminPath, err := h.deps.Store.Setting(r.Context(), "admin_path")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	prefix := "/" + adminPath
	if r.URL.Path == prefix {
		http.Redirect(w, r, prefix+"/", http.StatusTemporaryRedirect)
		return
	}
	if !strings.HasPrefix(r.URL.Path, prefix+"/") {
		http.NotFound(w, r)
		return
	}
	// The entry document must not be cached across an upgrade. Its hashed asset
	// references change with each release, so Vite /assets/* bundles can be
	// cached immutably while index.html stays uncached.
	relPath := strings.TrimPrefix(r.URL.Path, prefix+"/")
	if relPath == "index.html" || strings.HasSuffix(r.URL.Path, "/") {
		w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	} else if strings.HasPrefix(relPath, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	http.StripPrefix(prefix, http.FileServerFS(h.frontend)).ServeHTTP(w, r)
}

func (h *Handler) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("jui_session")
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unauthenticated", "请先登录", nil)
			return
		}
		session, err := h.deps.Auth.Authenticate(r.Context(), cookie.Value)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unauthenticated", "会话无效或已过期", nil)
			return
		}
		if unsafeMethod(r.Method) && r.Header.Get("X-CSRF-Token") != session.CSRFToken {
			writeError(w, http.StatusForbidden, "csrf_rejected", "CSRF 校验失败", nil)
			return
		}
		ctx := context.WithValue(r.Context(), sessionContextKey{}, authenticatedSession{
			Token: cookie.Value, CSRF: session.CSRFToken,
		})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

var gzipWriterPool = sync.Pool{
	New: func() any {
		writer, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
		return writer
	},
}

func gzipMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/events" || r.URL.Path == "/api/v1/system/backup" {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method == http.MethodHead || r.Header.Get("Upgrade") != "" || r.Header.Get("Range") != "" {
			next.ServeHTTP(w, r)
			return
		}
		appendVary(w.Header(), "Accept-Encoding")
		if !acceptsGzip(r.Header.Get("Accept-Encoding")) {
			next.ServeHTTP(w, r)
			return
		}
		gzw := &gzipResponseWriter{ResponseWriter: w}
		defer gzw.Close()
		next.ServeHTTP(gzw, r)
	})
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gw          *gzip.Writer
	wroteHeader bool
	bypass      bool
}

func (w *gzipResponseWriter) WriteHeader(status int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	if status < 200 || status == http.StatusNoContent || status == http.StatusNotModified ||
		w.Header().Get("Content-Encoding") != "" ||
		!compressibleContentType(w.Header().Get("Content-Type")) {
		w.bypass = true
		w.ResponseWriter.WriteHeader(status)
		return
	}
	w.Header().Del("Content-Length")
	w.Header().Set("Content-Encoding", "gzip")
	gw := gzipWriterPool.Get().(*gzip.Writer)
	gw.Reset(w.ResponseWriter)
	w.gw = gw
	w.ResponseWriter.WriteHeader(status)
}

func (w *gzipResponseWriter) Write(data []byte) (int, error) {
	if !w.wroteHeader {
		if w.Header().Get("Content-Type") == "" {
			w.Header().Set("Content-Type", http.DetectContentType(data))
		}
		w.WriteHeader(http.StatusOK)
	}
	if w.bypass || w.gw == nil {
		return w.ResponseWriter.Write(data)
	}
	return w.gw.Write(data)
}

func (w *gzipResponseWriter) Flush() {
	if w.gw != nil {
		_ = w.gw.Flush()
	}
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *gzipResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *gzipResponseWriter) Close() {
	if w.gw != nil {
		_ = w.gw.Close()
		w.gw.Reset(io.Discard)
		gzipWriterPool.Put(w.gw)
		w.gw = nil
	}
}

func acceptsGzip(header string) bool {
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		encoding := part
		qValue := 1.0
		if idx := strings.IndexByte(part, ';'); idx >= 0 {
			encoding = strings.TrimSpace(part[:idx])
			params := strings.TrimSpace(part[idx+1:])
			for _, param := range strings.Split(params, ";") {
				kv := strings.SplitN(strings.TrimSpace(param), "=", 2)
				if len(kv) == 2 && strings.EqualFold(strings.TrimSpace(kv[0]), "q") {
					if parsed, err := strconv.ParseFloat(strings.TrimSpace(kv[1]), 64); err == nil {
						qValue = parsed
					}
				}
			}
		}
		if strings.EqualFold(encoding, "gzip") {
			return qValue > 0
		}
	}
	return false
}

func compressibleContentType(contentType string) bool {
	if contentType == "" {
		return false
	}
	mediaType := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	switch {
	case mediaType == "text/event-stream",
		mediaType == "application/gzip",
		mediaType == "application/x-gzip",
		mediaType == "application/octet-stream",
		strings.HasPrefix(mediaType, "font/"),
		strings.HasPrefix(mediaType, "video/"),
		strings.HasPrefix(mediaType, "audio/"):
		return false
	case mediaType == "image/svg+xml":
		return true
	case strings.HasPrefix(mediaType, "image/"):
		return false
	default:
		return strings.HasPrefix(mediaType, "text/") ||
			mediaType == "application/json" ||
			mediaType == "application/javascript" ||
			mediaType == "application/xml" ||
			strings.HasSuffix(mediaType, "+json") ||
			strings.HasSuffix(mediaType, "+xml")
	}
}

func appendVary(headers http.Header, value string) {
	for _, existing := range headers.Values("Vary") {
		for _, item := range strings.Split(existing, ",") {
			if strings.EqualFold(strings.TrimSpace(item), value) {
				return
			}
		}
	}
	headers.Add("Vary", value)
}

func bearerToken(header string) string {
	fields := strings.Fields(strings.TrimSpace(header))
	if len(fields) != 2 || !strings.EqualFold(fields[0], "Bearer") {
		return ""
	}
	return fields[1]
}

// allowAgentReport 按来源 IP + Token 限流：每 5 秒最多 2 次。
func (h *Handler) allowAgentReport(key string) bool {
	now := time.Now()
	h.fleetLimit.Lock()
	defer h.fleetLimit.Unlock()
	if h.fleetAttempts == nil {
		h.fleetAttempts = make(map[string][]time.Time)
	}
	cutoff := now.Add(-5 * time.Second)
	recent := make([]time.Time, 0, 4)
	for _, at := range h.fleetAttempts[key] {
		if at.After(cutoff) {
			recent = append(recent, at)
		}
	}
	if len(recent) >= 2 {
		h.fleetAttempts[key] = recent
		return false
	}
	h.fleetAttempts[key] = append(recent, now)
	// ponytail: 单机总控规模很小，超过阈值直接清空兜底，避免异常源无限占用内存。
	if len(h.fleetAttempts) > 4096 {
		h.fleetAttempts = map[string][]time.Time{key: h.fleetAttempts[key]}
	}
	return true
}

func (h *Handler) agentReport(w http.ResponseWriter, r *http.Request) {
	if h.deps.Fleet == nil {
		writeError(w, http.StatusConflict, "operation_unavailable", "当前运行模式不支持 Agent 上报", nil)
		return
	}
	token := bearerToken(r.Header.Get("Authorization"))
	if token == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Agent Token 无效", nil)
		return
	}
	if !h.allowAgentReport(sourceIP(r) + "|" + secure.HashToken(token)) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "上报过于频繁，请稍后重试", nil)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	var report model.AgentReport
	if err := json.NewDecoder(r.Body).Decode(&report); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "request_too_large", "请求体超过 32 KB", nil)
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_json", "请求内容无效", nil)
		return
	}
	nextInterval, watchUnits, err := h.deps.Fleet.HandleReport(r.Context(), token, report)
	if err != nil {
		writeFleetError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"nextIntervalSec": nextInterval,
		"watchUnits":      watchUnits,
	})
}

func writeFleetError(w http.ResponseWriter, err error) {
	if errors.Is(err, fleet.ErrValidation) {
		message := strings.TrimPrefix(err.Error(), fleet.ErrValidation.Error()+": ")
		writeError(w, http.StatusBadRequest, "validation_failed", message, nil)
		return
	}
	if errors.Is(err, fleet.ErrUnauthorized) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Agent Token 无效", nil)
		return
	}
	writeServiceError(w, err)
}

func (h *Handler) requireFleet(w http.ResponseWriter) bool {
	if h.deps.Fleet == nil {
		writeError(w, http.StatusConflict, "operation_unavailable", "当前运行模式不支持多机总控", nil)
		return false
	}
	return true
}

func (h *Handler) hubURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if forwarded := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]); forwarded == "http" || forwarded == "https" {
		scheme = forwarded
	}
	return scheme + "://" + r.Host
}

type fleetServerInput struct {
	Name                string  `json:"name"`
	Role                string  `json:"role"`
	CountryCode         string  `json:"countryCode"`
	Host                string  `json:"host"`
	Provider            string  `json:"provider"`
	ProviderURL         string  `json:"providerUrl"`
	BillingMode         string  `json:"billingMode"`
	ResetDay            int     `json:"resetDay"`
	QuotaBytes          uint64  `json:"quotaBytes"`
	ExpiresAt           string  `json:"expiresAt"`
	Notes               string  `json:"notes"`
	CalibratedUsedBytes *uint64 `json:"calibratedUsedBytes,omitempty"`
}

func (input fleetServerInput) toServerInput() fleet.ServerInput {
	return fleet.ServerInput{
		Name:                input.Name,
		Role:                input.Role,
		CountryCode:         input.CountryCode,
		Host:                input.Host,
		Provider:            input.Provider,
		ProviderURL:         input.ProviderURL,
		BillingMode:         input.BillingMode,
		ResetDay:            input.ResetDay,
		QuotaBytes:          input.QuotaBytes,
		ExpiresAt:           input.ExpiresAt,
		Notes:               input.Notes,
		CalibratedUsedBytes: input.CalibratedUsedBytes,
	}
}

type fleetLocalMetaInput struct {
	Provider    string `json:"provider"`
	ProviderURL string `json:"providerUrl"`
	ExpiresAt   string `json:"expiresAt"`
	Notes       string `json:"notes"`
}

func (h *Handler) getFleetLocal(w http.ResponseWriter, r *http.Request) {
	if !h.requireFleet(w) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"local": h.deps.Fleet.LocalSummary(r.Context())})
}

func (h *Handler) updateFleetLocal(w http.ResponseWriter, r *http.Request) {
	if !h.requireFleet(w) {
		return
	}
	var input fleetLocalMetaInput
	if !decodeJSON(w, r, &input) {
		return
	}
	local, err := h.deps.Fleet.UpdateLocalMeta(r.Context(), fleet.LocalMetaInput{
		Provider:    input.Provider,
		ProviderURL: input.ProviderURL,
		ExpiresAt:   input.ExpiresAt,
		Notes:       input.Notes,
	})
	if err != nil {
		writeFleetError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"local": local})
}

func (h *Handler) fleetOverview(w http.ResponseWriter, r *http.Request) {
	if !h.requireFleet(w) {
		return
	}
	overview, err := h.deps.Fleet.Overview(r.Context())
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, overview)
}

func (h *Handler) createFleetServer(w http.ResponseWriter, r *http.Request) {
	if !h.requireFleet(w) {
		return
	}
	var input fleetServerInput
	if !decodeJSON(w, r, &input) {
		return
	}
	server, token, err := h.deps.Fleet.CreateServer(r.Context(), input.toServerInput())
	if err != nil {
		writeFleetError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"server":         server,
		"agentToken":     token,
		"installCommand": fleet.InstallCommand(h.hubURL(r), token),
	})
}

func (h *Handler) updateFleetServer(w http.ResponseWriter, r *http.Request) {
	if !h.requireFleet(w) {
		return
	}
	var input fleetServerInput
	if !decodeJSON(w, r, &input) {
		return
	}
	server, err := h.deps.Fleet.UpdateServer(r.Context(), pathID(r, "id"), input.toServerInput())
	if err != nil {
		writeFleetError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"server": server})
}

func (h *Handler) deleteFleetServer(w http.ResponseWriter, r *http.Request) {
	if !h.requireFleet(w) {
		return
	}
	if err := h.deps.Fleet.DeleteServer(r.Context(), pathID(r, "id")); err != nil {
		writeFleetError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) rotateFleetToken(w http.ResponseWriter, r *http.Request) {
	if !h.requireFleet(w) {
		return
	}
	token, err := h.deps.Fleet.RotateToken(r.Context(), pathID(r, "id"))
	if err != nil {
		writeFleetError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"agentToken":     token,
		"installCommand": fleet.InstallCommand(h.hubURL(r), token),
	})
}

type fleetMonitorInput struct {
	ServerID       int64  `json:"serverId"`
	Name           string `json:"name"`
	Kind           string `json:"kind"`
	Target         string `json:"target"`
	ExpectedStatus int    `json:"expectedStatus"`
	IntervalSec    int    `json:"intervalSec"`
	TimeoutSec     int    `json:"timeoutSec"`
	Enabled        bool   `json:"enabled"`
}

func (input fleetMonitorInput) toMonitorInput() fleet.MonitorInput {
	return fleet.MonitorInput{
		ServerID:       input.ServerID,
		Name:           input.Name,
		Kind:           input.Kind,
		Target:         input.Target,
		ExpectedStatus: input.ExpectedStatus,
		IntervalSec:    input.IntervalSec,
		TimeoutSec:     input.TimeoutSec,
		Enabled:        input.Enabled,
	}
}

func (h *Handler) createFleetMonitor(w http.ResponseWriter, r *http.Request) {
	if !h.requireFleet(w) {
		return
	}
	var input fleetMonitorInput
	if !decodeJSON(w, r, &input) {
		return
	}
	created, err := h.deps.Fleet.CreateMonitor(r.Context(), input.toMonitorInput())
	if err != nil {
		writeFleetError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (h *Handler) updateFleetMonitor(w http.ResponseWriter, r *http.Request) {
	if !h.requireFleet(w) {
		return
	}
	var input fleetMonitorInput
	if !decodeJSON(w, r, &input) {
		return
	}
	updated, err := h.deps.Fleet.UpdateMonitor(r.Context(), pathID(r, "id"), input.toMonitorInput())
	if err != nil {
		writeFleetError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (h *Handler) deleteFleetMonitor(w http.ResponseWriter, r *http.Request) {
	if !h.requireFleet(w) {
		return
	}
	if err := h.deps.Fleet.DeleteMonitor(r.Context(), pathID(r, "id")); err != nil {
		writeFleetError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) checkFleetMonitor(w http.ResponseWriter, r *http.Request) {
	if !h.requireFleet(w) {
		return
	}
	view, err := h.deps.Fleet.CheckMonitor(r.Context(), pathID(r, "id"))
	if err != nil {
		writeFleetError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func subscriptionUserinfo(network monitor.Network, now time.Time) string {
	parts := []string{
		fmt.Sprintf("upload=%d", network.CycleTxBytes),
		fmt.Sprintf("download=%d", network.CycleRxBytes),
	}
	if network.CycleQuotaBytes > 0 {
		parts = append(parts, fmt.Sprintf("total=%d", network.CycleQuotaBytes))
	}
	parts = append(parts, fmt.Sprintf("expire=%d", fleet.NextResetTime(now, network.ResetDay).Unix()))
	return strings.Join(parts, "; ")
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求内容无效", err.Error())
		return false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求内容只能包含一个 JSON 对象", nil)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, code, message string, details any) {
	writeJSON(w, status, apiError{Code: code, Message: message, Details: details})
}

func writeInternal(w http.ResponseWriter, _ error) {
	writeError(w, http.StatusInternalServerError, "internal_error", "服务器内部错误", nil)
}

func writeServiceError(w http.ResponseWriter, err error) {
	if value, ok := problem.As(err); ok {
		switch value.Kind {
		case problem.Validation:
			writeError(w, http.StatusBadRequest, value.Code, value.Message, nil)
		case problem.NotFound:
			writeError(w, http.StatusNotFound, value.Code, value.Message, nil)
		case problem.Conflict:
			writeError(w, http.StatusConflict, value.Code, value.Message, nil)
		case problem.Unavailable:
			writeError(w, http.StatusBadGateway, value.Code, value.Message, nil)
		case problem.Internal:
			writeError(w, http.StatusInternalServerError, value.Code, value.Message, nil)
		default:
			writeInternal(w, err)
		}
		return
	}
	switch {
	case database.IsConflict(err):
		writeError(w, http.StatusConflict, "resource_conflict", "资源冲突", nil)
	case database.IsNotFound(err), errors.Is(err, sql.ErrNoRows):
		writeError(w, http.StatusNotFound, "not_found", "资源不存在", nil)
	default:
		writeInternal(w, err)
	}
}

func pathID(r *http.Request, name string) int64 {
	value, _ := strconv.ParseInt(r.PathValue(name), 10, 64)
	return value
}

func sourceIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer := net.ParseIP(strings.TrimSpace(host))
	if peer == nil || !peer.IsLoopback() {
		return host
	}
	if candidate := xForwardedForIP(r.Header.Get("X-Forwarded-For")); candidate != "" {
		return candidate
	}
	return host
}

func xForwardedForIP(value string) string {
	parts := strings.Split(value, ",")
	for index := len(parts) - 1; index >= 0; index-- {
		if candidate := normalizedForwardedIP(parts[index]); candidate != "" &&
			!net.ParseIP(candidate).IsLoopback() {
			return candidate
		}
	}
	return ""
}

func normalizedForwardedIP(value string) string {
	value = strings.Trim(strings.TrimSpace(value), `"`)
	if value == "" || strings.EqualFold(value, "unknown") || strings.HasPrefix(value, "_") {
		return ""
	}
	if strings.HasPrefix(value, "[") {
		closeBracket := strings.IndexByte(value, ']')
		if closeBracket < 0 {
			return ""
		}
		value = value[1:closeBracket]
	} else if host, _, err := net.SplitHostPort(value); err == nil {
		value = host
	}
	if ip := net.ParseIP(value); ip != nil {
		return ip.String()
	}
	return ""
}

func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	return origin == "http://"+r.Host || origin == "https://"+r.Host
}

func unsafeMethod(method string) bool {
	return method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions
}

func normalizeHost(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || strings.Contains(value, "://") || strings.ContainsAny(value, "/?#@") {
		return "", errors.New("公网地址必须是域名或 IP，不能包含协议和路径")
	}
	value = strings.TrimPrefix(strings.TrimSuffix(value, "]"), "[")
	if ip := net.ParseIP(value); ip != nil {
		if ip.To4() == nil {
			return "", errors.New("公网地址只允许使用 IPv4 或域名，不支持 IPv6")
		}
		return ip.String(), nil
	}
	if len(value) > 253 || strings.Contains(value, ":") {
		return "", errors.New("公网地址格式无效")
	}
	for _, label := range strings.Split(value, ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return "", errors.New("域名格式无效")
		}
		for _, character := range label {
			if !((character >= 'a' && character <= 'z') ||
				(character >= 'A' && character <= 'Z') ||
				(character >= '0' && character <= '9') || character == '-') {
				return "", errors.New("域名只能包含字母、数字、点和连字符")
			}
		}
	}
	return strings.ToLower(value), nil
}
