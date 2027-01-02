package api_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Suparluxi/j-ui/internal/api"
	"github.com/Suparluxi/j-ui/internal/application"
	"github.com/Suparluxi/j-ui/internal/auth"
	"github.com/Suparluxi/j-ui/internal/config"
	"github.com/Suparluxi/j-ui/internal/exitcheck"
	"github.com/Suparluxi/j-ui/internal/model"
	nodeservice "github.com/Suparluxi/j-ui/internal/node"
)

func TestLoginUsesReplacedAdministratorCredentials(t *testing.T) {
	root := t.TempDir()
	cfg := config.Config{
		ListenAddress: "127.0.0.1:8080",
		DataDir:       filepath.Join(root, "data"), ConfigDir: filepath.Join(root, "config"),
		DatabasePath:  filepath.Join(root, "data", "j-ui.db"),
		SecretKeyPath: filepath.Join(root, "config", "secret.key"),
		SingBoxConfig: filepath.Join(root, "config", "sing-box.json"),
		SessionTTL:    time.Hour, MockEngine: true,
	}
	app, err := application.New(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	password := "0123456789abcdef0123456789abcdef0123"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Store.ChangeAdministrator(context.Background(), "jui-test01", hash); err != nil {
		t.Fatal(err)
	}
	handler := api.NewHandler(fstest.MapFS{"index.html": {Data: []byte("J-UI")}}, app.Dependencies)
	oldLogin := performJSON(handler, http.MethodPost, "/api/v1/auth/login",
		map[string]any{"username": "admin", "password": app.Credentials.Password}, "", "")
	if oldLogin.Code != http.StatusUnauthorized {
		t.Fatalf("old credentials status = %d, want 401", oldLogin.Code)
	}
	newLogin := performJSON(handler, http.MethodPost, "/api/v1/auth/login",
		map[string]any{"username": "jui-test01", "password": password}, "", "")
	if newLogin.Code != http.StatusOK || !strings.Contains(newLogin.Body.String(), `"username":"jui-test01"`) {
		t.Fatalf("replacement credentials status = %d body=%s", newLogin.Code, newLogin.Body.String())
	}
}

func TestLoginReportsDefaultCredentialsOnlyForAdminAdmin(t *testing.T) {
	root := t.TempDir()
	cfg := config.Config{
		ListenAddress: "127.0.0.1:8080",
		DataDir:       filepath.Join(root, "data"), ConfigDir: filepath.Join(root, "config"),
		DatabasePath:  filepath.Join(root, "data", "j-ui.db"),
		SecretKeyPath: filepath.Join(root, "config", "secret.key"),
		SingBoxConfig: filepath.Join(root, "config", "sing-box.json"),
		SessionTTL:    time.Hour, MockEngine: true,
	}
	app, err := application.New(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	hash, err := auth.HashPassword("admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Store.ChangeAdministrator(context.Background(), "admin", hash); err != nil {
		t.Fatal(err)
	}
	handler := api.NewHandler(fstest.MapFS{"index.html": {Data: []byte("J-UI")}}, app.Dependencies)
	login := performJSON(handler, http.MethodPost, "/api/v1/auth/login",
		map[string]any{"username": "admin", "password": "admin"}, "", "")
	if login.Code != http.StatusOK || !bytes.Contains(login.Body.Bytes(), []byte(`"defaultCredentials":true`)) {
		t.Fatalf("default credential login status=%d body=%s", login.Code, login.Body.String())
	}
}

func TestAuthenticatedLifecycleAndTokenReset(t *testing.T) {
	root := t.TempDir()
	cfg := config.Config{
		ListenAddress: "127.0.0.1:8080",
		DataDir:       filepath.Join(root, "data"), ConfigDir: filepath.Join(root, "config"),
		DatabasePath:  filepath.Join(root, "data", "j-ui.db"),
		SecretKeyPath: filepath.Join(root, "config", "secret.key"),
		SingBoxConfig: filepath.Join(root, "config", "sing-box.json"),
		SessionTTL:    3600000000000, MockEngine: true,
	}
	app, err := application.New(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	handler := api.NewHandler(fstest.MapFS{"index.html": {Data: []byte("J-UI")}}, app.Dependencies)

	loginBody := map[string]any{"username": "admin", "password": app.Credentials.Password}
	login := performJSON(handler, http.MethodPost, "/api/v1/auth/login", loginBody, "", "")
	if login.Code != http.StatusOK {
		t.Fatalf("login status = %d body=%s", login.Code, login.Body.String())
	}
	var session struct {
		CSRFToken string `json:"csrfToken"`
	}
	if err := json.NewDecoder(login.Body).Decode(&session); err != nil {
		t.Fatal(err)
	}
	cookie := login.Result().Cookies()[0]
	wrongMethod := performJSON(handler, http.MethodGet, "/api/v1/auth/login", nil, "", "")
	assertAPIError(t, wrongMethod, http.StatusMethodNotAllowed, "method_not_allowed")
	unknownAPI := performJSON(handler, http.MethodGet, "/api/v1/does-not-exist", nil, "", "")
	assertAPIError(t, unknownAPI, http.StatusNotFound, "not_found")
	invalidID := performJSON(handler, http.MethodGet, "/api/v1/nodes/not-an-id", nil, cookie.String(), "")
	assertAPIError(t, invalidID, http.StatusBadRequest, "invalid_id")

	rejected := performJSON(handler, http.MethodPut, "/api/v1/settings/public-host",
		map[string]any{"publicHost": "node.example.com"}, cookie.String(), "")
	if rejected.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF status = %d", rejected.Code)
	}
	setup := performJSON(handler, http.MethodPut, "/api/v1/settings/public-host",
		map[string]any{"publicHost": "198.51.100.10"}, cookie.String(), session.CSRFToken)
	if setup.Code != http.StatusOK {
		t.Fatalf("setup status = %d body=%s", setup.Code, setup.Body.String())
	}
	if err := app.Store.SetSetting(context.Background(), "management_host", "panel.example.com"); err != nil {
		t.Fatal(err)
	}
	ipv6PublicHost := performJSON(handler, http.MethodPut, "/api/v1/settings/public-host",
		map[string]any{"publicHost": "[2001:db8::1]"}, cookie.String(), session.CSRFToken)
	assertAPIError(t, ipv6PublicHost, http.StatusBadRequest, "invalid_public_host")
	defaultServerName := performJSON(handler, http.MethodGet, "/api/v1/settings/server-name",
		nil, cookie.String(), "")
	if defaultServerName.Code != http.StatusOK ||
		!bytes.Contains(defaultServerName.Body.Bytes(), []byte(`"serverName":"J-UI"`)) {
		t.Fatalf("default server name status = %d body=%s", defaultServerName.Code, defaultServerName.Body.String())
	}
	serverName := performJSON(handler, http.MethodPut, "/api/v1/settings/server-name",
		map[string]any{"serverName": " 云悠JP "}, cookie.String(), session.CSRFToken)
	if serverName.Code != http.StatusOK ||
		!bytes.Contains(serverName.Body.Bytes(), []byte(`"serverName":"云悠JP"`)) {
		t.Fatalf("server name status = %d body=%s", serverName.Code, serverName.Body.String())
	}
	invalidServerName := performJSON(handler, http.MethodPut, "/api/v1/settings/server-name",
		map[string]any{"serverName": "云悠丨JP"}, cookie.String(), session.CSRFToken)
	assertAPIError(t, invalidServerName, http.StatusBadRequest, "validation_failed")
	country := performJSON(handler, http.MethodPut, "/api/v1/settings/country",
		map[string]any{"countryCode": " jp "}, cookie.String(), session.CSRFToken)
	if country.Code != http.StatusOK ||
		!bytes.Contains(country.Body.Bytes(), []byte(`"countryCode":"JP"`)) {
		t.Fatalf("country status = %d body=%s", country.Code, country.Body.String())
	}
	storedCountry := performJSON(handler, http.MethodGet, "/api/v1/settings/country",
		nil, cookie.String(), "")
	if storedCountry.Code != http.StatusOK ||
		!bytes.Contains(storedCountry.Body.Bytes(), []byte(`"countryCode":"JP"`)) {
		t.Fatalf("stored country status = %d body=%s", storedCountry.Code, storedCountry.Body.String())
	}
	invalidCountry := performJSON(handler, http.MethodPut, "/api/v1/settings/country",
		map[string]any{"countryCode": "Japan"}, cookie.String(), session.CSRFToken)
	assertAPIError(t, invalidCountry, http.StatusBadRequest, "validation_failed")
	systemInfo := performJSON(handler, http.MethodGet, "/api/v1/system/info", nil, cookie.String(), "")
	if systemInfo.Code != http.StatusOK ||
		!bytes.Contains(systemInfo.Body.Bytes(), []byte(`"countryCode":"JP"`)) {
		t.Fatalf("system info country status = %d body=%s", systemInfo.Code, systemInfo.Body.String())
	}
	defaultLanguage := performJSON(handler, http.MethodGet, "/api/v1/settings/language", nil, "", "")
	if defaultLanguage.Code != http.StatusOK ||
		!bytes.Contains(defaultLanguage.Body.Bytes(), []byte(`"language":"zh-CN"`)) {
		t.Fatalf("default language status = %d body=%s", defaultLanguage.Code, defaultLanguage.Body.String())
	}
	updatedLanguage := performJSON(handler, http.MethodPut, "/api/v1/settings/language",
		map[string]any{"language": "en"}, cookie.String(), session.CSRFToken)
	if updatedLanguage.Code != http.StatusOK ||
		!bytes.Contains(updatedLanguage.Body.Bytes(), []byte(`"language":"en"`)) {
		t.Fatalf("language status = %d body=%s", updatedLanguage.Code, updatedLanguage.Body.String())
	}
	invalidLanguage := performJSON(handler, http.MethodPut, "/api/v1/settings/language",
		map[string]any{"language": "fr"}, cookie.String(), session.CSRFToken)
	assertAPIError(t, invalidLanguage, http.StatusBadRequest, "validation_failed")
	portSettings := performJSON(handler, http.MethodGet, "/api/v1/settings/node-start-port",
		nil, cookie.String(), "")
	if portSettings.Code != http.StatusOK ||
		!bytes.Contains(portSettings.Body.Bytes(), []byte(`"startPort":8881`)) {
		t.Fatalf("node port settings status = %d body=%s", portSettings.Code, portSettings.Body.String())
	}
	invalidStartPort := performJSON(handler, http.MethodPut, "/api/v1/settings/node-start-port",
		map[string]any{"startPort": 70000}, cookie.String(), session.CSRFToken)
	assertAPIError(t, invalidStartPort, http.StatusBadRequest, "validation_failed")
	defaultPrerequisites := performJSON(handler, http.MethodGet, "/api/v1/settings/protocol-prerequisites",
		nil, cookie.String(), "")
	if defaultPrerequisites.Code != http.StatusOK ||
		!bytes.Contains(defaultPrerequisites.Body.Bytes(), []byte(`"cloudflareTunnelEnabled":false`)) {
		t.Fatalf("default protocol prerequisites status = %d body=%s", defaultPrerequisites.Code, defaultPrerequisites.Body.String())
	}
	if err := app.Store.SetSetting(context.Background(), "protocol_prerequisites",
		`{"httpsIngressEnabled":true,"httpsIngressDomain":"legacy.example.com"}`); err != nil {
		t.Fatal(err)
	}
	verificationErr := errors.New("certificate missing")
	tunnelPort := availablePort(t)
	strictDependencies := app.Dependencies
	strictDependencies.MockMode = false
	strictDependencies.VerifyHTTPSIngress = func(context.Context, string) error { return verificationErr }
	strictDependencies.VerifyCloudflareTunnel = func(_ context.Context, _ string, requestedPort int) (int, error) {
		if requestedPort != 0 && requestedPort != tunnelPort {
			return 0, errors.New("origin port mismatch")
		}
		return tunnelPort, nil
	}
	strictHandler := api.NewHandler(fstest.MapFS{"index.html": {Data: []byte("J-UI")}}, strictDependencies)
	legacyPrerequisites := performJSON(strictHandler, http.MethodGet, "/api/v1/settings/protocol-prerequisites",
		nil, cookie.String(), "")
	if legacyPrerequisites.Code != http.StatusOK ||
		!bytes.Contains(legacyPrerequisites.Body.Bytes(), []byte(`"httpsIngressEnabled":false`)) {
		t.Fatalf("legacy prerequisite was not downgraded: %s", legacyPrerequisites.Body.String())
	}
	blockedArgo := performJSON(strictHandler, http.MethodPost, "/api/v1/nodes", map[string]any{
		"name": "blocked Argo", "protocol": "vless_argo", "listen": "127.0.0.1",
		"port": 2080, "enabled": true, "settings": map[string]any{
			"server_name": "argo.example.com", "ws_path": "/jui-argo",
		},
	}, cookie.String(), session.CSRFToken)
	assertAPIError(t, blockedArgo, http.StatusConflict, "protocol_prerequisite_missing")
	failedHTTPSVerification := performJSON(strictHandler, http.MethodPut, "/api/v1/settings/protocol-prerequisites",
		map[string]any{"target": "https", "action": "verify", "domain": "ws.example.com"},
		cookie.String(), session.CSRFToken)
	assertAPIError(t, failedHTTPSVerification, http.StatusConflict, "prerequisite_check_failed")
	verificationErr = nil
	verifiedHTTPS := performJSON(strictHandler, http.MethodPut, "/api/v1/settings/protocol-prerequisites",
		map[string]any{"target": "https", "action": "verify", "domain": "ws.example.com"},
		cookie.String(), session.CSRFToken)
	if verifiedHTTPS.Code != http.StatusOK ||
		!bytes.Contains(verifiedHTTPS.Body.Bytes(), []byte(`"httpsIngressEnabled":true`)) ||
		bytes.Contains(verifiedHTTPS.Body.Bytes(), []byte(`"httpsIngressSimulated":true`)) {
		t.Fatalf("strict HTTPS verification status = %d body=%s", verifiedHTTPS.Code, verifiedHTTPS.Body.String())
	}
	var occupiedWS net.Listener
	var occupiedWSPort int
	for _, candidate := range model.CloudflareHTTPSPorts() {
		listener, listenErr := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", candidate))
		if listenErr == nil {
			occupiedWS = listener
			occupiedWSPort = candidate
			break
		}
	}
	if occupiedWS == nil {
		t.Fatal("no Cloudflare HTTPS port available for conflict regression test")
	}
	fallbackWS := performJSON(strictHandler, http.MethodPost, "/api/v1/nodes", map[string]any{
		"name": fmt.Sprintf("fallback WS_%d", occupiedWSPort), "protocol": "vless_ws_tls", "listen": "127.0.0.1",
		"port": occupiedWSPort, "enabled": true, "settings": map[string]any{
			"server_name": "ws.example.com", "certificate_mode": "auto", "ws_path": "/jui",
		},
	}, cookie.String(), session.CSRFToken)
	_ = occupiedWS.Close()
	if fallbackWS.Code != http.StatusCreated {
		t.Fatalf("VLESS-WS conflict fallback status = %d body=%s", fallbackWS.Code, fallbackWS.Body.String())
	}
	var fallbackNode model.Node
	if err := json.NewDecoder(fallbackWS.Body).Decode(&fallbackNode); err != nil {
		t.Fatal(err)
	}
	if fallbackNode.Port == occupiedWSPort || !model.CloudflareHTTPSPort(fallbackNode.Port) ||
		!strings.HasSuffix(fallbackNode.Name, "_"+strconv.Itoa(fallbackNode.Port)) {
		t.Fatalf("VLESS-WS conflict fallback node = %#v", fallbackNode)
	}
	if err := app.Nodes.Delete(context.Background(), fallbackNode.ID); err != nil {
		t.Fatal(err)
	}
	mismatchedHTTPSNode := performJSON(strictHandler, http.MethodPost, "/api/v1/nodes", map[string]any{
		"name": "wrong WS", "protocol": "vless_ws_tls", "listen": "0.0.0.0",
		"port": 8443, "enabled": true, "settings": map[string]any{
			"server_name": "other.example.com", "certificate_mode": "auto", "ws_path": "/jui",
		},
	}, cookie.String(), session.CSRFToken)
	assertAPIError(t, mismatchedHTTPSNode, http.StatusConflict, "protocol_domain_mismatch")
	unsupportedHTTPSPort := performJSON(strictHandler, http.MethodPost, "/api/v1/nodes", map[string]any{
		"name": "unsupported WS port", "protocol": "vless_ws_tls", "listen": "0.0.0.0",
		"port": 9897, "enabled": true, "settings": map[string]any{
			"server_name": "ws.example.com", "certificate_mode": "auto", "ws_path": "/jui",
		},
	}, cookie.String(), session.CSRFToken)
	assertAPIError(t, unsupportedHTTPSPort, http.StatusConflict, "unsupported_websocket_port")
	verificationErr = errors.New("certificate expired")
	expiredHTTPSNode := performJSON(strictHandler, http.MethodPost, "/api/v1/nodes", map[string]any{
		"name": "expired WS", "protocol": "vless_ws_tls", "listen": "0.0.0.0",
		"port": 8443, "enabled": true, "settings": map[string]any{
			"server_name": "ws.example.com", "certificate_mode": "auto", "ws_path": "/jui",
		},
	}, cookie.String(), session.CSRFToken)
	assertAPIError(t, expiredHTTPSNode, http.StatusConflict, "prerequisite_check_failed")
	invalidatedHTTPS := performJSON(strictHandler, http.MethodGet, "/api/v1/settings/protocol-prerequisites",
		nil, cookie.String(), "")
	if invalidatedHTTPS.Code != http.StatusOK ||
		!bytes.Contains(invalidatedHTTPS.Body.Bytes(), []byte(`"httpsIngressEnabled":false`)) {
		t.Fatalf("expired HTTPS prerequisite remained enabled: %s", invalidatedHTTPS.Body.String())
	}
	verificationErr = nil
	verifiedTunnel := performJSON(strictHandler, http.MethodPut, "/api/v1/settings/protocol-prerequisites",
		map[string]any{"target": "cloudflare", "action": "verify", "domain": "argo.example.com", "originPort": tunnelPort},
		cookie.String(), session.CSRFToken)
	if verifiedTunnel.Code != http.StatusOK ||
		!bytes.Contains(verifiedTunnel.Body.Bytes(), []byte(fmt.Sprintf(`"cloudflareTunnelOriginPort":%d`, tunnelPort))) {
		t.Fatalf("strict Tunnel verification status = %d body=%s", verifiedTunnel.Code, verifiedTunnel.Body.String())
	}
	wrongTunnelPort := performJSON(strictHandler, http.MethodPost, "/api/v1/nodes", map[string]any{
		"name": "wrong Tunnel port", "protocol": "vless_argo", "listen": "127.0.0.1",
		"port": tunnelPort + 1, "enabled": true, "settings": map[string]any{
			"server_name": "argo.example.com", "ws_path": "/jui-argo",
		},
	}, cookie.String(), session.CSRFToken)
	assertAPIError(t, wrongTunnelPort, http.StatusConflict, "tunnel_origin_mismatch")
	activeArgo := performJSON(strictHandler, http.MethodPost, "/api/v1/nodes", map[string]any{
		"name": "active Tunnel", "protocol": "vless_argo", "listen": "127.0.0.1",
		"port": tunnelPort, "enabled": true, "clientName": "primary", "settings": map[string]any{
			"server_name": "argo.example.com", "ws_path": "/jui-argo",
		},
	}, cookie.String(), session.CSRFToken)
	if activeArgo.Code != http.StatusCreated {
		t.Fatalf("create strict Argo status = %d body=%s", activeArgo.Code, activeArgo.Body.String())
	}
	var activeArgoNode struct {
		ID int64 `json:"id"`
	}
	if err := json.NewDecoder(activeArgo.Body).Decode(&activeArgoNode); err != nil {
		t.Fatal(err)
	}
	changedInUseTunnel := performJSON(strictHandler, http.MethodPut, "/api/v1/settings/protocol-prerequisites",
		map[string]any{"target": "cloudflare", "action": "verify", "domain": "new-argo.example.com"},
		cookie.String(), session.CSRFToken)
	assertAPIError(t, changedInUseTunnel, http.StatusConflict, "prerequisite_in_use")
	argoResidential := performJSON(strictHandler, http.MethodPost, "/api/v1/residential-nodes/manual", map[string]any{
		"nodeId": activeArgoNode.ID, "type": "socks5", "server": "198.51.100.10",
		"port": 1080, "durationMinutes": 30,
	}, cookie.String(), session.CSRFToken)
	assertAPIError(t, argoResidential, http.StatusConflict, "unsupported_residential_protocol")
	deletedStrictArgo := performJSON(strictHandler, http.MethodDelete,
		fmt.Sprintf("/api/v1/nodes/%d", activeArgoNode.ID), nil, cookie.String(), session.CSRFToken)
	if deletedStrictArgo.Code != http.StatusNoContent {
		t.Fatalf("delete strict Argo status = %d body=%s", deletedStrictArgo.Code, deletedStrictArgo.Body.String())
	}
	forgedPrerequisites := performJSON(strictHandler, http.MethodPut, "/api/v1/settings/protocol-prerequisites",
		map[string]any{
			"target": "https", "action": "verify", "domain": "ws.example.com",
			"httpsIngressEnabled": true,
		}, cookie.String(), session.CSRFToken)
	assertAPIError(t, forgedPrerequisites, http.StatusBadRequest, "invalid_json")
	invalidPrerequisites := performJSON(handler, http.MethodPut, "/api/v1/settings/protocol-prerequisites",
		map[string]any{"action": "verify", "domain": "argo.example.com"}, cookie.String(), session.CSRFToken)
	assertAPIError(t, invalidPrerequisites, http.StatusBadRequest, "invalid_prerequisite_target")
	invalidOriginPort := performJSON(handler, http.MethodPut, "/api/v1/settings/protocol-prerequisites",
		map[string]any{"target": "cloudflare", "action": "verify", "domain": "argo.example.com", "originPort": 70000},
		cookie.String(), session.CSRFToken)
	assertAPIError(t, invalidOriginPort, http.StatusBadRequest, "invalid_origin_port")
	httpsPrerequisites := performJSON(handler, http.MethodPut, "/api/v1/settings/protocol-prerequisites", map[string]any{
		"target": "https", "action": "verify", "domain": "WS.Example.com",
	}, cookie.String(), session.CSRFToken)
	if httpsPrerequisites.Code != http.StatusOK ||
		!bytes.Contains(httpsPrerequisites.Body.Bytes(), []byte(`"httpsIngressEnabled":true`)) ||
		!bytes.Contains(httpsPrerequisites.Body.Bytes(), []byte(`"httpsIngressDomain":"ws.example.com"`)) {
		t.Fatalf("save HTTPS prerequisite status = %d body=%s", httpsPrerequisites.Code, httpsPrerequisites.Body.String())
	}
	savedPrerequisites := performJSON(handler, http.MethodPut, "/api/v1/settings/protocol-prerequisites", map[string]any{
		"target": "cloudflare", "action": "verify", "domain": "Argo.Example.com",
	}, cookie.String(), session.CSRFToken)
	if savedPrerequisites.Code != http.StatusOK ||
		!bytes.Contains(savedPrerequisites.Body.Bytes(), []byte(`"cloudflareTunnelEnabled":true`)) ||
		!bytes.Contains(savedPrerequisites.Body.Bytes(), []byte(`"cloudflareTunnelDomain":"argo.example.com"`)) ||
		!bytes.Contains(savedPrerequisites.Body.Bytes(), []byte(`"cloudflareTunnelVerifiedAt":`)) {
		t.Fatalf("save protocol prerequisites status = %d body=%s", savedPrerequisites.Code, savedPrerequisites.Body.String())
	}
	strictAfterSimulation := performJSON(strictHandler, http.MethodGet, "/api/v1/settings/protocol-prerequisites",
		nil, cookie.String(), "")
	if strictAfterSimulation.Code != http.StatusOK ||
		!bytes.Contains(strictAfterSimulation.Body.Bytes(), []byte(`"cloudflareTunnelEnabled":false`)) {
		t.Fatalf("production accepted simulated prerequisite: %s", strictAfterSimulation.Body.String())
	}
	clearedPrerequisites := performJSON(handler, http.MethodPut, "/api/v1/settings/protocol-prerequisites",
		map[string]any{"target": "cloudflare", "action": "clear"}, cookie.String(), session.CSRFToken)
	if clearedPrerequisites.Code != http.StatusOK ||
		!bytes.Contains(clearedPrerequisites.Body.Bytes(), []byte(`"cloudflareTunnelEnabled":false`)) ||
		bytes.Contains(clearedPrerequisites.Body.Bytes(), []byte("argo.example.com")) {
		t.Fatalf("clear protocol prerequisite status = %d body=%s", clearedPrerequisites.Code, clearedPrerequisites.Body.String())
	}
	invalidOutbound := performJSON(handler, http.MethodPost, "/api/v1/outbounds", map[string]any{
		"name": "invalid", "type": "socks5", "server": "bad@host:1080",
		"port": 1080, "enabled": true,
	}, cookie.String(), session.CSRFToken)
	assertAPIError(t, invalidOutbound, http.StatusBadRequest, "validation_failed")

	createdOutbound := performJSON(handler, http.MethodPost, "/api/v1/outbounds", map[string]any{
		"name": "Residential test", "type": "socks5", "server": "proxy.example.com",
		"port": 1080, "enabled": true, "username": "proxy-user", "password": "proxy-secret",
	}, cookie.String(), session.CSRFToken)
	if createdOutbound.Code != http.StatusCreated {
		t.Fatalf("create outbound status = %d body=%s", createdOutbound.Code, createdOutbound.Body.String())
	}
	if bytes.Contains(createdOutbound.Body.Bytes(), []byte("proxy-user")) ||
		bytes.Contains(createdOutbound.Body.Bytes(), []byte("proxy-secret")) {
		t.Fatal("outbound API exposed credentials")
	}
	var outbound struct {
		ID            int64 `json:"id"`
		HasCredential bool  `json:"hasCredential"`
	}
	if err := json.NewDecoder(createdOutbound.Body).Decode(&outbound); err != nil {
		t.Fatal(err)
	}
	if !outbound.HasCredential {
		t.Fatal("outbound response did not report stored credentials")
	}
	updatedOutbound := performJSON(handler, http.MethodPut,
		fmt.Sprintf("/api/v1/outbounds/%d", outbound.ID), map[string]any{
			"name": "Residential edited", "type": "socks5", "server": "proxy.example.com",
			"port": 1081, "enabled": true,
		}, cookie.String(), session.CSRFToken)
	if updatedOutbound.Code != http.StatusOK {
		t.Fatalf("update outbound status = %d body=%s", updatedOutbound.Code, updatedOutbound.Body.String())
	}
	storedOutbound, err := app.Store.Outbound(context.Background(), outbound.ID)
	if err != nil {
		t.Fatal(err)
	}
	if storedOutbound.Username != "proxy-user" || storedOutbound.Password != "proxy-secret" {
		t.Fatal("keep credential mode did not preserve outbound credentials")
	}
	replacedOutbound := performJSON(handler, http.MethodPut,
		fmt.Sprintf("/api/v1/outbounds/%d", outbound.ID), map[string]any{
			"name": "Residential edited", "type": "socks5", "server": "proxy.example.com",
			"port": 1081, "enabled": true, "credentialMode": "replace",
			"username": "replacement-user", "password": "replacement-secret",
		}, cookie.String(), session.CSRFToken)
	if replacedOutbound.Code != http.StatusOK {
		t.Fatalf("replace outbound credentials status = %d body=%s", replacedOutbound.Code, replacedOutbound.Body.String())
	}
	clearedOutbound := performJSON(handler, http.MethodPut,
		fmt.Sprintf("/api/v1/outbounds/%d", outbound.ID), map[string]any{
			"name": "Residential edited", "type": "socks5", "server": "proxy.example.com",
			"port": 1081, "enabled": true, "credentialMode": "clear",
		}, cookie.String(), session.CSRFToken)
	if clearedOutbound.Code != http.StatusOK {
		t.Fatalf("clear outbound credentials status = %d body=%s", clearedOutbound.Code, clearedOutbound.Body.String())
	}
	storedOutbound, err = app.Store.Outbound(context.Background(), outbound.ID)
	if err != nil {
		t.Fatal(err)
	}
	if storedOutbound.Username != "" || storedOutbound.Password != "" || storedOutbound.HasCredential {
		t.Fatal("clear credential mode retained outbound credentials")
	}
	deletedOutbound := performJSON(handler, http.MethodDelete,
		fmt.Sprintf("/api/v1/outbounds/%d", outbound.ID), nil, cookie.String(), session.CSRFToken)
	if deletedOutbound.Code != http.StatusNoContent {
		t.Fatalf("delete outbound status = %d body=%s", deletedOutbound.Code, deletedOutbound.Body.String())
	}

	port := availablePort(t)
	customUUID := "11111111-1111-4111-8111-111111111111"
	invalidNode := performJSON(handler, http.MethodPost, "/api/v1/nodes", map[string]any{
		"name": "invalid", "protocol": "vless_reality", "listen": "127.0.0.1",
		"port": availablePort(t), "enabled": false,
		"settings": map[string]any{"handshake_server": "example.com:443"},
	}, cookie.String(), session.CSRFToken)
	assertAPIError(t, invalidNode, http.StatusBadRequest, "validation_failed")

	created := performJSON(handler, http.MethodPost, "/api/v1/nodes", map[string]any{
		"name": "Reality", "protocol": "vless_reality", "listen": "127.0.0.1",
		"port": port, "enabled": true, "clientName": "primary", "settings": map[string]any{},
		"credential": map[string]any{"uuid": customUUID},
	}, cookie.String(), session.CSRFToken)
	if created.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", created.Code, created.Body.String())
	}
	var createdNode struct {
		ID              int64  `json:"id"`
		ExternalAddress string `json:"externalAddress"`
		CurrentOutbound string `json:"currentOutbound"`
	}
	if err := json.NewDecoder(created.Body).Decode(&createdNode); err != nil {
		t.Fatal(err)
	}
	if createdNode.ExternalAddress != "198.51.100.10" || createdNode.CurrentOutbound != "native" {
		t.Fatalf("created node metadata = %#v", createdNode)
	}
	manualResidential := performJSON(handler, http.MethodPost, "/api/v1/residential-nodes/manual", map[string]any{
		"nodeId": createdNode.ID, "type": "socks5", "server": "proxy.example.com:1443",
		"port": 1080, "username": "proxy-user", "password": "proxy-secret",
	}, cookie.String(), session.CSRFToken)
	if manualResidential.Code != http.StatusCreated {
		t.Fatalf("create manual residential node status = %d body=%s", manualResidential.Code, manualResidential.Body.String())
	}
	var manualTemporary struct {
		Node model.Node `json:"node"`
		URI  string     `json:"uri"`
	}
	if err := json.NewDecoder(manualResidential.Body).Decode(&manualTemporary); err != nil {
		t.Fatal(err)
	}
	if !manualTemporary.Node.Enabled || manualTemporary.Node.OutboundID == nil || manualTemporary.URI == "" ||
		!strings.Contains(manualTemporary.Node.Name, "丨S丨XTLS-Reality_") ||
		manualTemporary.Node.Settings["jui_temporary_source"] != "manual" ||
		manualTemporary.Node.Settings["jui_temporary_expires_at"] != nil {
		t.Fatalf("manual temporary node = %#v uri=%q", manualTemporary.Node, manualTemporary.URI)
	}
	manualOutbound, err := app.Store.Outbound(context.Background(), *manualTemporary.Node.OutboundID)
	if err != nil {
		t.Fatal(err)
	}
	if manualOutbound.Server != "proxy.example.com" || manualOutbound.Port != 1443 {
		t.Fatalf("normalized manual outbound = %s:%d", manualOutbound.Server, manualOutbound.Port)
	}
	beforeRejected, err := app.Store.ListOutbounds(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	app.Nodes.ConfigureOutboundChecker(nodeservice.OutboundCheckFunc(
		func(context.Context, model.Outbound) (exitcheck.Result, error) {
			return exitcheck.Result{}, errors.New("proxy refused connection")
		},
	))
	rejectedManual := performJSON(handler, http.MethodPost, "/api/v1/residential-nodes/manual", map[string]any{
		"nodeId": createdNode.ID, "type": "socks5", "server": "unreachable.example.com", "port": 1080,
	}, cookie.String(), session.CSRFToken)
	assertAPIError(t, rejectedManual, http.StatusBadGateway, "outbound_check_failed")
	afterRejected, err := app.Store.ListOutbounds(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(afterRejected) != len(beforeRejected) {
		t.Fatalf("failed manual proxy left an outbound behind: before=%d after=%d", len(beforeRejected), len(afterRejected))
	}
	app.Nodes.ConfigureOutboundChecker(nodeservice.OutboundCheckFunc(
		func(context.Context, model.Outbound) (exitcheck.Result, error) {
			return exitcheck.Result{IP: "203.0.113.10", Country: "ZZ", ASN: "AS0 test"}, nil
		},
	))

	wrongResidentialDelete := performJSON(handler, http.MethodDelete,
		fmt.Sprintf("/api/v1/residential-nodes/%d", createdNode.ID), nil,
		cookie.String(), session.CSRFToken)
	assertAPIError(t, wrongResidentialDelete, http.StatusConflict, "not_temporary_node")
	deleted := performJSON(handler, http.MethodDelete,
		fmt.Sprintf("/api/v1/residential-nodes/%d", manualTemporary.Node.ID), nil,
		cookie.String(), session.CSRFToken)
	if deleted.Code != http.StatusNoContent {
		t.Fatalf("delete residential node %d status = %d body=%s", manualTemporary.Node.ID, deleted.Code, deleted.Body.String())
	}
	argoCreated := performJSON(handler, http.MethodPost, "/api/v1/nodes", map[string]any{
		"name": "Argo", "protocol": "vless_argo", "listen": "127.0.0.1",
		"port": availablePort(t), "enabled": false, "clientName": "primary",
		"publicHostOverride": "argo.example.com",
		"settings":           map[string]any{"server_name": "argo.example.com", "ws_path": "/jui-argo"},
	}, cookie.String(), session.CSRFToken)
	if argoCreated.Code != http.StatusCreated {
		t.Fatalf("create Argo status = %d body=%s", argoCreated.Code, argoCreated.Body.String())
	}
	var argoNode struct {
		ID              int64  `json:"id"`
		ExternalAddress string `json:"externalAddress"`
	}
	if err := json.NewDecoder(argoCreated.Body).Decode(&argoNode); err != nil {
		t.Fatal(err)
	}
	if argoNode.ExternalAddress != "argo.example.com" {
		t.Fatalf("Argo external address = %q", argoNode.ExternalAddress)
	}
	argoExport := performJSON(handler, http.MethodGet,
		fmt.Sprintf("/api/v1/nodes/%d/export", argoNode.ID), nil, cookie.String(), "")
	if argoExport.Code != http.StatusOK || !bytes.Contains(argoExport.Body.Bytes(), []byte("argo.example.com:443")) {
		t.Fatalf("Argo export status = %d body=%s", argoExport.Code, argoExport.Body.String())
	}
	argoDeleted := performJSON(handler, http.MethodDelete,
		fmt.Sprintf("/api/v1/nodes/%d", argoNode.ID), nil, cookie.String(), session.CSRFToken)
	if argoDeleted.Code != http.StatusNoContent {
		t.Fatalf("delete Argo status = %d body=%s", argoDeleted.Code, argoDeleted.Body.String())
	}
	duplicatePort := performJSON(handler, http.MethodPost, "/api/v1/nodes", map[string]any{
		"name": "duplicate", "protocol": "vless_reality", "listen": "127.0.0.1",
		"port": port, "enabled": false, "settings": map[string]any{},
	}, cookie.String(), session.CSRFToken)
	assertAPIError(t, duplicatePort, http.StatusConflict, "resource_conflict")
	beforeEdit := performJSON(handler, http.MethodGet,
		fmt.Sprintf("/api/v1/nodes/%d", createdNode.ID), nil, cookie.String(), "")
	var beforeEditNode struct {
		Settings map[string]any `json:"settings"`
	}
	if err := json.NewDecoder(beforeEdit.Body).Decode(&beforeEditNode); err != nil {
		t.Fatal(err)
	}
	edited := performJSON(handler, http.MethodPut, fmt.Sprintf("/api/v1/nodes/%d", createdNode.ID),
		map[string]any{
			"name": "Reality edited", "listen": "127.0.0.1", "port": port, "enabled": true,
			"settings": map[string]any{
				"handshake_server": "www.microsoft.com", "handshake_port": 443,
				"server_name": "www.microsoft.com",
			},
		}, cookie.String(), session.CSRFToken)
	if edited.Code != http.StatusOK {
		t.Fatalf("edit status = %d body=%s", edited.Code, edited.Body.String())
	}
	var editedNode struct {
		Settings map[string]any `json:"settings"`
	}
	if err := json.NewDecoder(edited.Body).Decode(&editedNode); err != nil {
		t.Fatal(err)
	}
	if editedNode.Settings["public_key"] != beforeEditNode.Settings["public_key"] ||
		editedNode.Settings["short_id"] != beforeEditNode.Settings["short_id"] {
		t.Fatal("Reality edit discarded generated public key or short ID")
	}
	bindableOutbound := performJSON(handler, http.MethodPost, "/api/v1/outbounds", map[string]any{
		"name": "Bound exit", "type": "http", "server": "proxy.example.com",
		"port": 8080, "enabled": true, "username": "proxy-user", "password": "proxy-secret",
	}, cookie.String(), session.CSRFToken)
	if bindableOutbound.Code != http.StatusCreated {
		t.Fatalf("create bound outbound status = %d body=%s", bindableOutbound.Code, bindableOutbound.Body.String())
	}
	var boundOutbound struct {
		ID int64 `json:"id"`
	}
	if err := json.NewDecoder(bindableOutbound.Body).Decode(&boundOutbound); err != nil {
		t.Fatal(err)
	}
	boundNode := performJSON(handler, http.MethodPut, fmt.Sprintf("/api/v1/nodes/%d", createdNode.ID),
		map[string]any{
			"name": "Reality edited", "listen": "127.0.0.1", "port": port, "enabled": true,
			"outboundId": boundOutbound.ID,
			"settings": map[string]any{
				"handshake_server": "www.microsoft.com", "handshake_port": 443,
				"server_name": "www.microsoft.com",
			},
		}, cookie.String(), session.CSRFToken)
	if boundNode.Code != http.StatusOK || !bytes.Contains(boundNode.Body.Bytes(), []byte(`"currentOutbound":"outbound-`)) {
		t.Fatalf("bind node status = %d body=%s", boundNode.Code, boundNode.Body.String())
	}
	deleteBoundOutbound := performJSON(handler, http.MethodDelete,
		fmt.Sprintf("/api/v1/outbounds/%d", boundOutbound.ID), nil, cookie.String(), session.CSRFToken)
	assertAPIError(t, deleteBoundOutbound, http.StatusConflict, "resource_conflict")
	unboundNode := performJSON(handler, http.MethodPut, fmt.Sprintf("/api/v1/nodes/%d", createdNode.ID),
		map[string]any{
			"name": "Reality edited", "listen": "127.0.0.1", "port": port, "enabled": true,
			"outboundId": nil,
			"settings": map[string]any{
				"handshake_server": "www.microsoft.com", "handshake_port": 443,
				"server_name": "www.microsoft.com",
			},
		}, cookie.String(), session.CSRFToken)
	if unboundNode.Code != http.StatusOK {
		t.Fatalf("unbind node status = %d body=%s", unboundNode.Code, unboundNode.Body.String())
	}
	deletedBoundOutbound := performJSON(handler, http.MethodDelete,
		fmt.Sprintf("/api/v1/outbounds/%d", boundOutbound.ID), nil, cookie.String(), session.CSRFToken)
	if deletedBoundOutbound.Code != http.StatusNoContent {
		t.Fatalf("delete unbound outbound status = %d body=%s", deletedBoundOutbound.Code, deletedBoundOutbound.Body.String())
	}
	listedClients := performJSON(handler, http.MethodGet,
		fmt.Sprintf("/api/v1/nodes/%d/clients", createdNode.ID), nil, cookie.String(), "")
	if listedClients.Code != http.StatusOK {
		t.Fatalf("list clients status = %d body=%s", listedClients.Code, listedClients.Body.String())
	}
	var clients []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(listedClients.Body).Decode(&clients); err != nil {
		t.Fatal(err)
	}
	if len(clients) != 1 || clients[0].Name != "primary" {
		t.Fatalf("created clients = %#v", clients)
	}
	missingClient := performJSON(handler, http.MethodGet,
		fmt.Sprintf("/api/v1/nodes/%d/clients/999999/export", createdNode.ID),
		nil, cookie.String(), "")
	assertAPIError(t, missingClient, http.StatusNotFound, "not_found")

	addedClient := performJSON(handler, http.MethodPost,
		fmt.Sprintf("/api/v1/nodes/%d/clients", createdNode.ID),
		map[string]any{"name": "secondary"}, cookie.String(), session.CSRFToken)
	if addedClient.Code != http.StatusCreated {
		t.Fatalf("add client status = %d body=%s", addedClient.Code, addedClient.Body.String())
	}
	var secondary struct {
		ID int64 `json:"id"`
	}
	if err := json.NewDecoder(addedClient.Body).Decode(&secondary); err != nil {
		t.Fatal(err)
	}
	toggledClient := performJSON(handler, http.MethodPut,
		fmt.Sprintf("/api/v1/nodes/%d/clients/%d", createdNode.ID, secondary.ID),
		map[string]any{"name": "secondary", "enabled": false}, cookie.String(), session.CSRFToken)
	if toggledClient.Code != http.StatusNoContent {
		t.Fatalf("toggle client status = %d body=%s", toggledClient.Code, toggledClient.Body.String())
	}
	deletedClient := performJSON(handler, http.MethodDelete,
		fmt.Sprintf("/api/v1/nodes/%d/clients/%d", createdNode.ID, secondary.ID),
		nil, cookie.String(), session.CSRFToken)
	if deletedClient.Code != http.StatusNoContent {
		t.Fatalf("delete client status = %d body=%s", deletedClient.Code, deletedClient.Body.String())
	}
	deleteLastClient := performJSON(handler, http.MethodDelete,
		fmt.Sprintf("/api/v1/nodes/%d/clients/%d", createdNode.ID, clients[0].ID),
		nil, cookie.String(), session.CSRFToken)
	assertAPIError(t, deleteLastClient, http.StatusConflict, "last_client")
	exportPath := fmt.Sprintf("/api/v1/nodes/%d/clients/%d/export", createdNode.ID, clients[0].ID)
	exported := performJSON(handler, http.MethodGet, exportPath, nil, cookie.String(), "")
	if exported.Code != http.StatusOK {
		t.Fatalf("export client status = %d body=%s", exported.Code, exported.Body.String())
	}
	var oldCredential struct {
		URI string `json:"uri"`
	}
	if err := json.NewDecoder(exported.Body).Decode(&oldCredential); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(oldCredential.URI, customUUID) {
		t.Fatalf("exported URI did not use custom UUID: %s", oldCredential.URI)
	}
	resetCredential := performJSON(handler, http.MethodPost,
		fmt.Sprintf("/api/v1/nodes/%d/clients/%d/reset", createdNode.ID, clients[0].ID),
		map[string]any{}, cookie.String(), session.CSRFToken)
	if resetCredential.Code != http.StatusOK {
		t.Fatalf("reset client status = %d body=%s", resetCredential.Code, resetCredential.Body.String())
	}
	var newCredential struct {
		URI string `json:"uri"`
	}
	if err := json.NewDecoder(resetCredential.Body).Decode(&newCredential); err != nil {
		t.Fatal(err)
	}
	if oldCredential.URI == "" || newCredential.URI == "" || oldCredential.URI == newCredential.URI {
		t.Fatalf("credential reset did not return a changed URI")
	}
	subscriptionInfo := performJSON(handler, http.MethodGet,
		"/api/v1/subscription", nil, cookie.String(), "")
	if subscriptionInfo.Code != http.StatusOK {
		t.Fatalf("subscription info status = %d body=%s", subscriptionInfo.Code, subscriptionInfo.Body.String())
	}
	var subscriptionPaths map[string]string
	if err := json.NewDecoder(subscriptionInfo.Body).Decode(&subscriptionPaths); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"base64Path", "v2rayNPath", "shadowrocketPath", "clashPath", "clashGlobalPath", "singBoxPath"} {
		if subscriptionPaths[key] == "" {
			t.Fatalf("subscription info missing %s: %#v", key, subscriptionPaths)
		}
	}
	formats := map[string]string{
		"base64":       "text/plain; charset=utf-8",
		"v2rayn":       "text/plain; charset=utf-8",
		"shadowrocket": "text/plain; charset=utf-8",
		"clash":        "application/yaml; charset=utf-8",
		"singbox":      "application/json; charset=utf-8",
	}
	for format, expectedContentType := range formats {
		rendered := performJSON(handler, http.MethodGet,
			"/sub/"+subscriptionPaths["token"]+"?format="+format, nil, "", "")
		if rendered.Code != http.StatusOK || rendered.Header().Get("Content-Type") != expectedContentType ||
			strings.Contains(strings.ToLower(rendered.Body.String()), "<!doctype html") {
			t.Fatalf("%s subscription status = %d content-type=%q body=%s", format,
				rendered.Code, rendered.Header().Get("Content-Type"), rendered.Body.String())
		}
		if format == "clash" && (!strings.Contains(rendered.Body.String(), "strict-route: true") ||
			!strings.Contains(rendered.Body.String(), "GEOSITE,category-ai-!cn,PROXY")) {
			t.Fatalf("default clash subscription missing anti-leak split rules:\n%s", rendered.Body.String())
		}
	}
	globalClash := performJSON(handler, http.MethodGet, subscriptionPaths["clashGlobalPath"], nil, "", "")
	if globalClash.Code != http.StatusOK || globalClash.Header().Get("Content-Type") != "application/yaml; charset=utf-8" ||
		strings.Contains(globalClash.Body.String(), "strict-route: true") ||
		!strings.Contains(globalClash.Body.String(), "MATCH,PROXY") {
		t.Fatalf("global clash subscription unexpected status=%d body=%s", globalClash.Code, globalClash.Body.String())
	}
	invalidClashProfile := performJSON(handler, http.MethodGet,
		"/sub/"+subscriptionPaths["token"]+"?format=clash&profile=invalid", nil, "", "")
	assertAPIError(t, invalidClashProfile, http.StatusBadRequest, "unsupported_profile")
	invalidSubscription := performJSON(handler, http.MethodGet,
		"/sub/not-the-current-token?format=clash", nil, "", "")
	if invalidSubscription.Code != http.StatusNotFound ||
		!strings.HasPrefix(invalidSubscription.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("invalid subscription status = %d body=%s",
			invalidSubscription.Code, invalidSubscription.Body.String())
	}
	preview := performJSON(handler, http.MethodGet,
		"/api/v1/subscription/preview?format=base64", nil, cookie.String(), "")
	if preview.Code != http.StatusOK {
		t.Fatalf("subscription preview status = %d body=%s", preview.Code, preview.Body.String())
	}
	var previewBody struct {
		Valid bool `json:"valid"`
		Items int  `json:"items"`
	}
	if err := json.NewDecoder(preview.Body).Decode(&previewBody); err != nil {
		t.Fatal(err)
	}
	if !previewBody.Valid || previewBody.Items != 1 {
		t.Fatalf("subscription preview = %#v", previewBody)
	}
	singBoxPreview := performJSON(handler, http.MethodGet,
		"/api/v1/subscription/preview?format=singbox", nil, cookie.String(), "")
	if singBoxPreview.Code != http.StatusOK {
		t.Fatalf("sing-box preview status = %d body=%s", singBoxPreview.Code, singBoxPreview.Body.String())
	}
	previewBody = struct {
		Valid bool `json:"valid"`
		Items int  `json:"items"`
	}{}
	if err := json.NewDecoder(singBoxPreview.Body).Decode(&previewBody); err != nil {
		t.Fatal(err)
	}
	if !previewBody.Valid || previewBody.Items != 1 {
		t.Fatalf("sing-box preview = %#v", previewBody)
	}
	unsupportedPreview := performJSON(handler, http.MethodGet,
		"/api/v1/subscription/preview?format=invalid", nil, cookie.String(), "")
	assertAPIError(t, unsupportedPreview, http.StatusBadRequest, "unsupported_format")

	cloned := performJSON(handler, http.MethodPost,
		fmt.Sprintf("/api/v1/nodes/%d/clone", createdNode.ID), map[string]any{},
		cookie.String(), session.CSRFToken)
	if cloned.Code != http.StatusCreated {
		t.Fatalf("clone status = %d body=%s", cloned.Code, cloned.Body.String())
	}
	var clonedNode struct {
		ID      int64 `json:"id"`
		Enabled bool  `json:"enabled"`
	}
	if err := json.NewDecoder(cloned.Body).Decode(&clonedNode); err != nil {
		t.Fatal(err)
	}
	if clonedNode.Enabled {
		t.Fatal("cloned node must be disabled")
	}
	enabledClone := performJSON(handler, http.MethodPost,
		fmt.Sprintf("/api/v1/nodes/%d/enable", clonedNode.ID), map[string]any{},
		cookie.String(), session.CSRFToken)
	if enabledClone.Code != http.StatusOK {
		t.Fatalf("enable clone status = %d body=%s", enabledClone.Code, enabledClone.Body.String())
	}
	disabledClone := performJSON(handler, http.MethodPost,
		fmt.Sprintf("/api/v1/nodes/%d/disable", clonedNode.ID), map[string]any{},
		cookie.String(), session.CSRFToken)
	if disabledClone.Code != http.StatusOK {
		t.Fatalf("disable clone status = %d body=%s", disabledClone.Code, disabledClone.Body.String())
	}
	deletedClone := performJSON(handler, http.MethodDelete,
		fmt.Sprintf("/api/v1/nodes/%d", clonedNode.ID), nil,
		cookie.String(), session.CSRFToken)
	if deletedClone.Code != http.StatusNoContent {
		t.Fatalf("delete clone status = %d body=%s", deletedClone.Code, deletedClone.Body.String())
	}

	webBackup := performJSON(handler, http.MethodPost, "/api/v1/system/backup",
		map[string]any{}, cookie.String(), session.CSRFToken)
	if webBackup.Code != http.StatusOK || webBackup.Header().Get("Content-Type") != "application/gzip" {
		t.Fatalf("web backup status = %d content-type=%q body=%s",
			webBackup.Code, webBackup.Header().Get("Content-Type"), webBackup.Body.String())
	}
	restart := performJSON(handler, http.MethodPost, "/api/v1/system/restart",
		map[string]any{}, cookie.String(), session.CSRFToken)
	if restart.Code != http.StatusConflict {
		t.Fatalf("mock restart status = %d, want 409", restart.Code)
	}

	oldToken := app.Credentials.SubscriptionToken
	reset := performJSON(handler, http.MethodPost, "/api/v1/subscription/reset",
		map[string]any{}, cookie.String(), session.CSRFToken)
	if reset.Code != http.StatusOK {
		t.Fatalf("reset status = %d", reset.Code)
	}
	oldRequest := httptest.NewRequest(http.MethodGet, "/sub/"+oldToken, nil)
	oldResponse := httptest.NewRecorder()
	handler.ServeHTTP(oldResponse, oldRequest)
	if oldResponse.Code != http.StatusNotFound {
		t.Fatalf("old token status = %d, want 404", oldResponse.Code)
	}
	if oldResponse.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("old token content type = %q, want JSON", oldResponse.Header().Get("Content-Type"))
	}

	var limited *httptest.ResponseRecorder
	for attempt := 0; attempt < 6; attempt++ {
		limited = performJSON(handler, http.MethodPost, "/api/v1/auth/login",
			map[string]any{"username": "admin", "password": "wrong-password"}, "", "")
	}
	if limited == nil {
		t.Fatal("login limiter did not produce a response")
	}
	if limited.Code != http.StatusTooManyRequests {
		t.Fatalf("limited login status = %d, want 429", limited.Code)
	}

	passwordChanged := performJSON(handler, http.MethodPost, "/api/v1/auth/password",
		map[string]any{
			"currentPassword": app.Credentials.Password,
			"newPassword":     "replacement-password-123",
		}, cookie.String(), session.CSRFToken)
	if passwordChanged.Code != http.StatusNoContent {
		t.Fatalf("change password status = %d body=%s", passwordChanged.Code, passwordChanged.Body.String())
	}
	expiredSession := performJSON(handler, http.MethodGet, "/api/v1/auth/session",
		nil, cookie.String(), "")
	if expiredSession.Code != http.StatusUnauthorized {
		t.Fatalf("old session status = %d after password change, want 401", expiredSession.Code)
	}
}

func TestLoginLimiterSeparatesClientsBehindLoopbackProxy(t *testing.T) {
	root := t.TempDir()
	cfg := config.Config{
		ListenAddress: "127.0.0.1:8080",
		DataDir:       filepath.Join(root, "data"), ConfigDir: filepath.Join(root, "config"),
		DatabasePath:  filepath.Join(root, "data", "j-ui.db"),
		SecretKeyPath: filepath.Join(root, "config", "secret.key"),
		SingBoxConfig: filepath.Join(root, "config", "sing-box.json"),
		SessionTTL:    3600000000000, MockEngine: true,
	}
	app, err := application.New(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	handler := api.NewHandler(fstest.MapFS{"index.html": {Data: []byte("J-UI")}}, app.Dependencies)
	var blocked *httptest.ResponseRecorder
	for attempt := 0; attempt < 5; attempt++ {
		blocked = performProxyJSON(handler, "198.51.100.1", map[string]any{
			"username": "admin", "password": "wrong",
		})
	}
	if blocked == nil || blocked.Code != http.StatusTooManyRequests {
		t.Fatalf("client A final status = %v", blocked)
	}
	clientB := performProxyJSON(handler, "198.51.100.2", map[string]any{
		"username": "admin", "password": app.Credentials.Password,
	})
	if clientB.Code != http.StatusOK {
		t.Fatalf("client B status = %d body=%s", clientB.Code, clientB.Body.String())
	}
}

func TestV12SettingsEndpoints(t *testing.T) {
	root := t.TempDir()
	cfg := config.Config{
		ListenAddress: "127.0.0.1:8080",
		DataDir:       filepath.Join(root, "data"), ConfigDir: filepath.Join(root, "config"),
		DatabasePath:  filepath.Join(root, "data", "j-ui.db"),
		SecretKeyPath: filepath.Join(root, "config", "secret.key"),
		SingBoxConfig: filepath.Join(root, "config", "sing-box.json"),
		SessionTTL:    time.Hour, MockEngine: true,
	}
	app, err := application.New(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	handler := api.NewHandler(fstest.MapFS{"index.html": {Data: []byte("J-UI")}}, app.Dependencies)
	loginResp := performJSON(handler, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "admin", "password": app.Credentials.Password,
	}, "", "")
	if loginResp.Code != http.StatusOK {
		t.Fatalf("login status = %d", loginResp.Code)
	}
	cookie := loginResp.Result().Cookies()[0]
	var session struct {
		CSRFToken string `json:"csrfToken"`
	}
	if err := json.NewDecoder(loginResp.Body).Decode(&session); err != nil {
		t.Fatal(err)
	}

	// Outbound strategy defaults to prefer_ipv4 and updates cleanly to ipv4_only.
	getStrat := performJSON(handler, http.MethodGet, "/api/v1/settings/outbound-strategy", nil, cookie.String(), "")
	if getStrat.Code != http.StatusOK || !bytes.Contains(getStrat.Body.Bytes(), []byte(`"prefer_ipv4"`)) {
		t.Fatalf("get outbound strategy = %d %s", getStrat.Code, getStrat.Body.String())
	}
	putStrat := performJSON(handler, http.MethodPut, "/api/v1/settings/outbound-strategy",
		map[string]any{"strategy": "ipv4_only"}, cookie.String(), session.CSRFToken)
	if putStrat.Code != http.StatusOK || !bytes.Contains(putStrat.Body.Bytes(), []byte(`"ipv4_only"`)) {
		t.Fatalf("put outbound strategy = %d %s", putStrat.Code, putStrat.Body.String())
	}
	badStrat := performJSON(handler, http.MethodPut, "/api/v1/settings/outbound-strategy",
		map[string]any{"strategy": "invalid"}, cookie.String(), session.CSRFToken)
	assertAPIError(t, badStrat, http.StatusBadRequest, "validation_failed")

	// Traffic settings & calibration persist and reflect immediately in /api/v1/system/status.
	putTraffic := performJSON(handler, http.MethodPut, "/api/v1/settings/traffic", map[string]any{
		"resetDay": 5, "billingMode": "bidirectional", "quotaBytes": uint64(1073741824000),
		"calibratedUsedBytes": uint64(382413137510),
	}, cookie.String(), session.CSRFToken)
	if putTraffic.Code != http.StatusOK {
		t.Fatalf("put traffic settings = %d %s", putTraffic.Code, putTraffic.Body.String())
	}
	statusResp := performJSON(handler, http.MethodGet, "/api/v1/system/status", nil, cookie.String(), "")
	if statusResp.Code != http.StatusOK ||
		!bytes.Contains(statusResp.Body.Bytes(), []byte(`"outboundStrategy":"ipv4_only"`)) ||
		!bytes.Contains(statusResp.Body.Bytes(), []byte(`"resetDay":5`)) {
		t.Fatalf("system status = %d %s", statusResp.Code, statusResp.Body.String())
	}

	// Custom subscription rules persist and appear in rendered Clash YAML.
	putHost := performJSON(handler, http.MethodPut, "/api/v1/settings/public-host",
		map[string]any{"publicHost": "203.0.113.10"}, cookie.String(), session.CSRFToken)
	if putHost.Code != http.StatusOK {
		t.Fatalf("put public host = %d %s", putHost.Code, putHost.Body.String())
	}
	putRules := performJSON(handler, http.MethodPut, "/api/v1/settings/subscription-rules", map[string]any{
		"directDomains": []string{"mybank.cn"},
		"proxyDomains":  []string{"special.ai"},
		"blockQuic":     true,
	}, cookie.String(), session.CSRFToken)
	if putRules.Code != http.StatusOK {
		t.Fatalf("put subscription rules = %d %s", putRules.Code, putRules.Body.String())
	}
	preview := performJSON(handler, http.MethodGet, "/api/v1/subscription/preview?format=clash", nil, cookie.String(), "")
	if preview.Code != http.StatusOK ||
		!bytes.Contains(preview.Body.Bytes(), []byte("DOMAIN-SUFFIX,mybank.cn,DIRECT")) ||
		!bytes.Contains(preview.Body.Bytes(), []byte("DOMAIN-SUFFIX,special.ai,PROXY")) {
		t.Fatalf("clash preview = %d %s", preview.Code, preview.Body.String())
	}
}

func TestFleetAgentReportAndManagementAPI(t *testing.T) {
	root := t.TempDir()
	cfg := config.Config{
		ListenAddress: "127.0.0.1:8080",
		DataDir:       filepath.Join(root, "data"), ConfigDir: filepath.Join(root, "config"),
		DatabasePath:  filepath.Join(root, "data", "j-ui.db"),
		SecretKeyPath: filepath.Join(root, "config", "secret.key"),
		SingBoxConfig: filepath.Join(root, "config", "sing-box.json"),
		SessionTTL:    time.Hour, MockEngine: true,
	}
	app, err := application.New(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	handler := api.NewHandler(fstest.MapFS{"index.html": {Data: []byte("J-UI")}}, app.Dependencies)

	health := performJSON(handler, http.MethodGet, "/api/v1/health", nil, "", "")
	if health.Code != http.StatusOK || !bytes.Contains(health.Body.Bytes(), []byte(`"version":"2.1.0"`)) {
		t.Fatalf("health = %d %s", health.Code, health.Body.String())
	}
	unauthorizedOverview := performJSON(handler, http.MethodGet, "/api/v1/fleet/overview", nil, "", "")
	assertAPIError(t, unauthorizedOverview, http.StatusUnauthorized, "unauthenticated")

	login := performJSON(handler, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "admin", "password": app.Credentials.Password,
	}, "", "")
	if login.Code != http.StatusOK {
		t.Fatalf("login status = %d body=%s", login.Code, login.Body.String())
	}
	cookie := login.Result().Cookies()[0]
	var session struct {
		CSRFToken string `json:"csrfToken"`
	}
	if err := json.NewDecoder(login.Body).Decode(&session); err != nil {
		t.Fatal(err)
	}

	// 写操作必须同时通过 Cookie 会话与 CSRF 校验。
	missingCSRF := performJSON(handler, http.MethodPost, "/api/v1/fleet/servers", map[string]any{
		"name": "edge-tokyo",
	}, cookie.String(), "")
	assertAPIError(t, missingCSRF, http.StatusForbidden, "csrf_rejected")
	invalidID := performJSON(handler, http.MethodPut, "/api/v1/fleet/servers/not-a-number", map[string]any{
		"name": "x",
	}, cookie.String(), session.CSRFToken)
	assertAPIError(t, invalidID, http.StatusBadRequest, "invalid_id")

	createServer := performJSON(handler, http.MethodPost, "/api/v1/fleet/servers", map[string]any{
		"name": "edge-tokyo", "role": "Web Edge", "countryCode": "AU", "host": "203.0.113.10",
		"billingMode": "bidirectional", "resetDay": 1, "quotaBytes": uint64(3072) << 30,
		"expiresAt": "2027-06-30", "notes": "Free Plan",
	}, cookie.String(), session.CSRFToken)
	if createServer.Code != http.StatusCreated {
		t.Fatalf("create fleet server = %d %s", createServer.Code, createServer.Body.String())
	}
	var created struct {
		Server struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"server"`
		AgentToken     string `json:"agentToken"`
		InstallCommand string `json:"installCommand"`
	}
	if err := json.NewDecoder(createServer.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if created.Server.ID == 0 || created.AgentToken == "" ||
		!strings.Contains(created.InstallCommand, "j-ui-agent-install.sh") ||
		!strings.Contains(created.InstallCommand, "--token "+created.AgentToken) {
		t.Fatalf("create fleet server response = %s", createServer.Body.String())
	}
	if bytes.Contains(createServer.Body.Bytes(), []byte("tokenHash")) {
		t.Fatal("create fleet server leaked token hash")
	}
	serverID := created.Server.ID
	token := created.AgentToken

	invalidMonitor := performJSON(handler, http.MethodPost, "/api/v1/fleet/monitors", map[string]any{
		"serverId": serverID, "name": "bad", "kind": "systemd", "target": "foo;rm -rf /",
		"expectedStatus": 0, "intervalSec": 60, "timeoutSec": 8, "enabled": true,
	}, cookie.String(), session.CSRFToken)
	assertAPIError(t, invalidMonitor, http.StatusBadRequest, "validation_failed")

	createMonitor := performJSON(handler, http.MethodPost, "/api/v1/fleet/monitors", map[string]any{
		"serverId": serverID, "name": "TG 机器人", "kind": "systemd", "target": "tg-bot.service",
		"expectedStatus": 0, "intervalSec": 60, "timeoutSec": 8, "enabled": true,
	}, cookie.String(), session.CSRFToken)
	if createMonitor.Code != http.StatusCreated {
		t.Fatalf("create fleet monitor = %d %s", createMonitor.Code, createMonitor.Body.String())
	}
	var monitor struct {
		ID         int64  `json:"id"`
		LastStatus string `json:"lastStatus"`
	}
	if err := json.NewDecoder(createMonitor.Body).Decode(&monitor); err != nil {
		t.Fatal(err)
	}
	if monitor.ID == 0 || monitor.LastStatus != "unknown" {
		t.Fatalf("created monitor = %#v", monitor)
	}

	// Agent 上报：无效 Token 401；有效 Token 返回 watchUnits；同 IP+Token 每 5 秒限 2 次。
	invalidToken := performAgentReport(handler, "198.51.100.1", "not-a-valid-token", map[string]any{"hostname": "x"})
	assertAPIError(t, invalidToken, http.StatusUnauthorized, "unauthorized")
	reportBody := map[string]any{
		"hostname": "edge-tokyo", "os": "Ubuntu 24.04", "arch": "arm64", "kernel": "6.8.0",
		"uptimeSeconds": 86400, "agentVersion": "2.0.0", "cpuPercent": 12.5, "load": []float64{0.1, 0.2, 0.3},
		"memory":       map[string]any{"usedBytes": 500, "totalBytes": 2000, "percent": 25},
		"disk":         map[string]any{"usedBytes": 1000, "totalBytes": 4000, "percent": 25},
		"network":      map[string]any{"interface": "ens5", "rxBytes": 1000, "txBytes": 300, "rxBytesPerSecond": 10, "txBytesPerSecond": 5},
		"systemdUnits": map[string]string{"tg-bot.service": "active"},
	}
	firstReport := performAgentReport(handler, "198.51.100.2", token, reportBody)
	if firstReport.Code != http.StatusOK ||
		!bytes.Contains(firstReport.Body.Bytes(), []byte(`"watchUnits":["tg-bot.service"]`)) ||
		!bytes.Contains(firstReport.Body.Bytes(), []byte(`"nextIntervalSec":15`)) {
		t.Fatalf("agent report = %d %s", firstReport.Code, firstReport.Body.String())
	}
	secondReport := performAgentReport(handler, "198.51.100.2", token, reportBody)
	if secondReport.Code != http.StatusOK {
		t.Fatalf("second agent report = %d %s", secondReport.Code, secondReport.Body.String())
	}
	thirdReport := performAgentReport(handler, "198.51.100.2", token, reportBody)
	assertAPIError(t, thirdReport, http.StatusTooManyRequests, "rate_limited")

	overview := performJSON(handler, http.MethodGet, "/api/v1/fleet/overview", nil, cookie.String(), "")
	if overview.Code != http.StatusOK ||
		!bytes.Contains(overview.Body.Bytes(), []byte(`"name":"edge-tokyo"`)) ||
		!bytes.Contains(overview.Body.Bytes(), []byte(`"state":"online"`)) ||
		!bytes.Contains(overview.Body.Bytes(), []byte(`"cycleUsedBytes":1300`)) ||
		!bytes.Contains(overview.Body.Bytes(), []byte(`"serverName":"edge-tokyo"`)) {
		t.Fatalf("fleet overview = %d %s", overview.Code, overview.Body.String())
	}
	if bytes.Contains(overview.Body.Bytes(), []byte(token)) || bytes.Contains(overview.Body.Bytes(), []byte("tokenHash")) {
		t.Fatal("fleet overview leaked agent token material")
	}

	updateServer := performJSON(handler, http.MethodPut, fmt.Sprintf("/api/v1/fleet/servers/%d", serverID), map[string]any{
		"name": "Tokyo Edge", "role": "Web Edge", "countryCode": "AU", "host": "203.0.113.10",
		"billingMode": "bidirectional", "resetDay": 1, "quotaBytes": uint64(3072) << 30,
		"expiresAt": "2027-06-30", "notes": "calibrated", "calibratedUsedBytes": uint64(5000),
	}, cookie.String(), session.CSRFToken)
	if updateServer.Code != http.StatusOK || !bytes.Contains(updateServer.Body.Bytes(), []byte(`"name":"Tokyo Edge"`)) {
		t.Fatalf("update fleet server = %d %s", updateServer.Code, updateServer.Body.String())
	}
	overview = performJSON(handler, http.MethodGet, "/api/v1/fleet/overview", nil, cookie.String(), "")
	if !bytes.Contains(overview.Body.Bytes(), []byte(`"cycleUsedBytes":5000`)) {
		t.Fatalf("calibration not reflected in overview: %s", overview.Body.String())
	}

	updateMonitor := performJSON(handler, http.MethodPut, fmt.Sprintf("/api/v1/fleet/monitors/%d", monitor.ID), map[string]any{
		"serverId": serverID, "name": "TG Bot", "kind": "systemd", "target": "tg-bot.service",
		"expectedStatus": 0, "intervalSec": 120, "timeoutSec": 10, "enabled": true,
	}, cookie.String(), session.CSRFToken)
	if updateMonitor.Code != http.StatusOK || !bytes.Contains(updateMonitor.Body.Bytes(), []byte(`"name":"TG Bot"`)) {
		t.Fatalf("update fleet monitor = %d %s", updateMonitor.Code, updateMonitor.Body.String())
	}
	checkMonitor := performJSON(handler, http.MethodPost, fmt.Sprintf("/api/v1/fleet/monitors/%d/check", monitor.ID),
		nil, cookie.String(), session.CSRFToken)
	if checkMonitor.Code != http.StatusOK || !bytes.Contains(checkMonitor.Body.Bytes(), []byte(`"lastStatus":"up"`)) {
		t.Fatalf("manual check monitor = %d %s", checkMonitor.Code, checkMonitor.Body.String())
	}

	// 重置 Token 后旧 Token 立即失效（换来源 IP 避免触发限流），新 Token 可上报。
	rotate := performJSON(handler, http.MethodPost, fmt.Sprintf("/api/v1/fleet/servers/%d/rotate-token", serverID),
		nil, cookie.String(), session.CSRFToken)
	if rotate.Code != http.StatusOK {
		t.Fatalf("rotate token = %d %s", rotate.Code, rotate.Body.String())
	}
	var rotated struct {
		AgentToken     string `json:"agentToken"`
		InstallCommand string `json:"installCommand"`
	}
	if err := json.NewDecoder(rotate.Body).Decode(&rotated); err != nil {
		t.Fatal(err)
	}
	if rotated.AgentToken == "" || rotated.AgentToken == token || !strings.Contains(rotated.InstallCommand, rotated.AgentToken) {
		t.Fatalf("rotated token response = %s", rotate.Body.String())
	}
	oldToken := performAgentReport(handler, "198.51.100.3", token, reportBody)
	assertAPIError(t, oldToken, http.StatusUnauthorized, "unauthorized")
	newToken := performAgentReport(handler, "198.51.100.3", rotated.AgentToken, reportBody)
	if newToken.Code != http.StatusOK {
		t.Fatalf("new token report = %d %s", newToken.Code, newToken.Body.String())
	}

	// 删除服务器级联删除其业务监控。
	deleteMonitor := performJSON(handler, http.MethodDelete, fmt.Sprintf("/api/v1/fleet/monitors/%d", monitor.ID),
		nil, cookie.String(), session.CSRFToken)
	if deleteMonitor.Code != http.StatusNoContent {
		t.Fatalf("delete monitor = %d %s", deleteMonitor.Code, deleteMonitor.Body.String())
	}
	localMonitor := performJSON(handler, http.MethodPost, "/api/v1/fleet/monitors", map[string]any{
		"serverId": 0, "name": "Miniflux", "kind": "systemd", "target": "miniflux.service",
		"expectedStatus": 0, "intervalSec": 60, "timeoutSec": 8, "enabled": true,
	}, cookie.String(), session.CSRFToken)
	if localMonitor.Code != http.StatusCreated {
		t.Fatalf("create local monitor = %d %s", localMonitor.Code, localMonitor.Body.String())
	}
	var local struct {
		ID int64 `json:"id"`
	}
	if err := json.NewDecoder(localMonitor.Body).Decode(&local); err != nil {
		t.Fatal(err)
	}
	checkedLocal := performJSON(handler, http.MethodPost, fmt.Sprintf("/api/v1/fleet/monitors/%d/check", local.ID),
		nil, cookie.String(), session.CSRFToken)
	if checkedLocal.Code != http.StatusOK || !bytes.Contains(checkedLocal.Body.Bytes(), []byte(`"lastStatus":"up"`)) {
		t.Fatalf("local systemd check = %d %s", checkedLocal.Code, checkedLocal.Body.String())
	}
	deleteServer := performJSON(handler, http.MethodDelete, fmt.Sprintf("/api/v1/fleet/servers/%d", serverID),
		nil, cookie.String(), session.CSRFToken)
	if deleteServer.Code != http.StatusNoContent {
		t.Fatalf("delete fleet server = %d %s", deleteServer.Code, deleteServer.Body.String())
	}
	overview = performJSON(handler, http.MethodGet, "/api/v1/fleet/overview", nil, cookie.String(), "")
	if bytes.Contains(overview.Body.Bytes(), []byte(`"name":"Tokyo Edge"`)) ||
		!bytes.Contains(overview.Body.Bytes(), []byte(`"name":"Miniflux"`)) {
		t.Fatalf("overview after cascade delete = %s", overview.Body.String())
	}
}

func TestSubscriptionUserinfoHeader(t *testing.T) {
	root := t.TempDir()
	cfg := config.Config{
		ListenAddress: "127.0.0.1:8080",
		DataDir:       filepath.Join(root, "data"), ConfigDir: filepath.Join(root, "config"),
		DatabasePath:  filepath.Join(root, "data", "j-ui.db"),
		SecretKeyPath: filepath.Join(root, "config", "secret.key"),
		SingBoxConfig: filepath.Join(root, "config", "sing-box.json"),
		SessionTTL:    time.Hour, MockEngine: true,
	}
	app, err := application.New(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	handler := api.NewHandler(fstest.MapFS{"index.html": {Data: []byte("J-UI")}}, app.Dependencies)
	login := performJSON(handler, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "admin", "password": app.Credentials.Password,
	}, "", "")
	if login.Code != http.StatusOK {
		t.Fatalf("login status = %d", login.Code)
	}
	cookie := login.Result().Cookies()[0]
	var session struct {
		CSRFToken string `json:"csrfToken"`
	}
	if err := json.NewDecoder(login.Body).Decode(&session); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Nodes.Create(context.Background(), nodeservice.CreateInput{
		Name: "Reality", Protocol: "vless_reality", Listen: "127.0.0.1",
		Port: availablePort(t), Enabled: false, ClientName: "primary",
	}); err != nil {
		t.Fatal(err)
	}
	putHost := performJSON(handler, http.MethodPut, "/api/v1/settings/public-host", map[string]any{
		"publicHost": "198.51.100.10",
	}, cookie.String(), session.CSRFToken)
	if putHost.Code != http.StatusOK {
		t.Fatalf("put public host = %d %s", putHost.Code, putHost.Body.String())
	}
	putTraffic := performJSON(handler, http.MethodPut, "/api/v1/settings/traffic", map[string]any{
		"resetDay": 5, "billingMode": "bidirectional", "quotaBytes": uint64(1073741824000),
	}, cookie.String(), session.CSRFToken)
	if putTraffic.Code != http.StatusOK {
		t.Fatalf("put traffic settings = %d %s", putTraffic.Code, putTraffic.Body.String())
	}
	info := performJSON(handler, http.MethodGet, "/api/v1/subscription", nil, cookie.String(), "")
	if info.Code != http.StatusOK {
		t.Fatalf("subscription info status = %d %s", info.Code, info.Body.String())
	}
	var paths struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(info.Body).Decode(&paths); err != nil {
		t.Fatal(err)
	}
	rendered := performJSON(handler, http.MethodGet, "/sub/"+paths.Token+"?format=base64", nil, "", "")
	if rendered.Code != http.StatusOK {
		t.Fatalf("subscription status = %d body=%s", rendered.Code, rendered.Body.String())
	}
	header := rendered.Header().Get("Subscription-Userinfo")
	for _, fragment := range []string{"upload=", "download=", "total=1073741824000", "expire="} {
		if !strings.Contains(header, fragment) {
			t.Fatalf("Subscription-Userinfo = %q, missing %q", header, fragment)
		}
	}
	for _, part := range strings.Split(header, "; ") {
		key, value, found := strings.Cut(part, "=")
		if !found {
			t.Fatalf("malformed Subscription-Userinfo part %q", part)
		}
		if _, err := strconv.ParseInt(value, 10, 64); err != nil {
			t.Fatalf("non-numeric %s in Subscription-Userinfo: %q", key, part)
		}
	}
}

func performAgentReport(handler http.Handler, clientIP, token string, body any) *httptest.ResponseRecorder {
	payload, _ := json.Marshal(body)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/agent/report", bytes.NewReader(payload))
	request.RemoteAddr = "127.0.0.1:1234"
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("X-Forwarded-For", clientIP)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func assertAPIError(t *testing.T, response *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("API status = %d, want %d; body=%s", response.Code, status, response.Body.String())
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatalf("decode API error: %v; body=%s", err, response.Body.String())
	}
	if body.Code != code {
		t.Fatalf("API error code = %q, want %q", body.Code, code)
	}
}

func performJSON(handler http.Handler, method, path string, value any, cookie, csrf string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(value)
	request := httptest.NewRequest(method, path, bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	if cookie != "" {
		request.Header.Set("Cookie", cookie)
	}
	if csrf != "" {
		request.Header.Set("X-CSRF-Token", csrf)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func performProxyJSON(handler http.Handler, clientIP string, value any) *httptest.ResponseRecorder {
	body, _ := json.Marshal(value)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(body))
	request.RemoteAddr = "127.0.0.1:1234"
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Forwarded-For", clientIP)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func availablePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

func TestAlertSettingsAndTestAPI(t *testing.T) {
	root := t.TempDir()
	cfg := config.Config{
		ListenAddress: "127.0.0.1:8080",
		DataDir:       filepath.Join(root, "data"), ConfigDir: filepath.Join(root, "config"),
		DatabasePath:  filepath.Join(root, "data", "j-ui.db"),
		SecretKeyPath: filepath.Join(root, "config", "secret.key"),
		SingBoxConfig: filepath.Join(root, "config", "sing-box.json"),
		SessionTTL:    time.Hour, MockEngine: true,
	}
	app, err := application.New(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	handler := api.NewHandler(fstest.MapFS{"index.html": {Data: []byte("J-UI")}}, app.Dependencies)

	// Unauthenticated access denied
	unauth := performJSON(handler, http.MethodGet, "/api/v1/settings/alerts", nil, "", "")
	assertAPIError(t, unauth, http.StatusUnauthorized, "unauthenticated")

	login := performJSON(handler, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "admin", "password": app.Credentials.Password,
	}, "", "")
	cookie := login.Result().Cookies()[0]
	var session struct {
		CSRFToken string `json:"csrfToken"`
	}
	if err := json.NewDecoder(login.Body).Decode(&session); err != nil {
		t.Fatal(err)
	}

	var gotBody []byte
	var gotSig string
	hookServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		gotSig = r.Header.Get("X-JUI-Signature-256")
		w.WriteHeader(http.StatusOK)
	}))
	defer hookServer.Close()

	const botToken = "123456:NEVER_RETURN_THIS_TOKEN"
	const whSecret = "whsec_NEVER_RETURN_THIS_SECRET"

	saved := performJSON(handler, http.MethodPut, "/api/v1/settings/alerts", map[string]any{
		"enabled":          true,
		"cooldownMinutes":  10,
		"telegramEnabled":  true,
		"telegramBotToken": botToken,
		"telegramChatId":   "12345",
		"webhookEnabled":   true,
		"webhookUrl":       hookServer.URL + "/hook",
		"webhookSecret":    whSecret,
		"events": map[string]bool{
			"monitorDown": true, "certExpiring": true, "serverOffline": true, "trafficQuota": true, "outboundFailure": true,
		},
	}, cookie.String(), session.CSRFToken)
	if saved.Code != http.StatusOK {
		t.Fatalf("PUT alerts = %d %s", saved.Code, saved.Body.String())
	}
	if strings.Contains(saved.Body.String(), botToken) || strings.Contains(saved.Body.String(), whSecret) {
		t.Fatalf("PUT alerts leaked secret: %s", saved.Body.String())
	}

	fetched := performJSON(handler, http.MethodGet, "/api/v1/settings/alerts", nil, cookie.String(), "")
	if fetched.Code != http.StatusOK {
		t.Fatalf("GET alerts = %d %s", fetched.Code, fetched.Body.String())
	}
	if strings.Contains(fetched.Body.String(), botToken) || strings.Contains(fetched.Body.String(), whSecret) {
		t.Fatalf("GET alerts leaked secret: %s", fetched.Body.String())
	}
	var view model.AlertSettingsView
	if err := json.NewDecoder(fetched.Body).Decode(&view); err != nil {
		t.Fatal(err)
	}
	if !view.Enabled || !view.HasBotToken || !view.HasWebhookSecret {
		t.Fatalf("unexpected alert view: %#v", view)
	}

	// Retain secrets when omitted
	retained := performJSON(handler, http.MethodPut, "/api/v1/settings/alerts", map[string]any{
		"enabled":         true,
		"cooldownMinutes": 20,
		"telegramEnabled": true,
		"telegramChatId":  "12345",
		"webhookEnabled":  true,
		"webhookUrl":      hookServer.URL + "/hook",
		"events":          view.Events,
	}, cookie.String(), session.CSRFToken)
	if retained.Code != http.StatusOK {
		t.Fatalf("PUT retain alerts = %d %s", retained.Code, retained.Body.String())
	}
	var retainedView model.AlertSettingsView
	if err := json.NewDecoder(retained.Body).Decode(&retainedView); err != nil {
		t.Fatal(err)
	}
	if !retainedView.HasBotToken || !retainedView.HasWebhookSecret || retainedView.CooldownMinutes != 20 {
		t.Fatalf("secrets were not retained: %#v", retainedView)
	}

	// Test webhook delivery with HMAC signature
	tested := performJSON(handler, http.MethodPost, "/api/v1/settings/alerts/test", map[string]any{
		"channel": "webhook",
	}, cookie.String(), session.CSRFToken)
	if tested.Code != http.StatusOK {
		t.Fatalf("POST alerts/test = %d %s", tested.Code, tested.Body.String())
	}
	mac := hmac.New(sha256.New, []byte(whSecret))
	_, _ = mac.Write(gotBody)
	wantSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if gotSig != wantSig {
		t.Fatalf("webhook signature = %q, want %q", gotSig, wantSig)
	}

	// Clear secrets
	cleared := performJSON(handler, http.MethodPut, "/api/v1/settings/alerts", map[string]any{
		"enabled": false, "cooldownMinutes": 10, "clearBotToken": true, "clearWebhookSecret": true, "events": view.Events,
	}, cookie.String(), session.CSRFToken)
	if cleared.Code != http.StatusOK {
		t.Fatalf("PUT clear alerts = %d %s", cleared.Code, cleared.Body.String())
	}
	var clearedView model.AlertSettingsView
	_ = json.NewDecoder(cleared.Body).Decode(&clearedView)
	if clearedView.HasBotToken || clearedView.HasWebhookSecret {
		t.Fatalf("expected secrets cleared: %#v", clearedView)
	}
}

func TestUniversalSubscriptionUAAdaptation(t *testing.T) {
	root := t.TempDir()
	cfg := config.Config{
		ListenAddress: "127.0.0.1:8080",
		DataDir:       filepath.Join(root, "data"), ConfigDir: filepath.Join(root, "config"),
		DatabasePath:  filepath.Join(root, "data", "j-ui.db"),
		SecretKeyPath: filepath.Join(root, "config", "secret.key"),
		SingBoxConfig: filepath.Join(root, "config", "sing-box.json"),
		SessionTTL:    time.Hour, MockEngine: true,
	}
	app, err := application.New(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	handler := api.NewHandler(fstest.MapFS{"index.html": {Data: []byte("J-UI")}}, app.Dependencies)

	login := performJSON(handler, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "admin", "password": app.Credentials.Password,
	}, "", "")
	cookie := login.Result().Cookies()[0]
	var session struct {
		CSRFToken string `json:"csrfToken"`
	}
	_ = json.NewDecoder(login.Body).Decode(&session)

	performJSON(handler, http.MethodPut, "/api/v1/settings/public-host", map[string]any{"publicHost": "example.com"}, cookie.String(), session.CSRFToken)
	performJSON(handler, http.MethodPut, "/api/v1/settings/server-name", map[string]any{"serverName": "SG-Hub"}, cookie.String(), session.CSRFToken)
	created := performJSON(handler, http.MethodPost, "/api/v1/nodes", map[string]any{
		"name": "Reality-1", "protocol": model.ProtocolVLESSReality, "listen": "0.0.0.0", "port": 8881, "enabled": true,
	}, cookie.String(), session.CSRFToken)
	if created.Code != http.StatusCreated {
		t.Fatalf("create node = %d %s", created.Code, created.Body.String())
	}

	subInfoResp := performJSON(handler, http.MethodGet, "/api/v1/subscription", nil, cookie.String(), "")
	var subInfo map[string]string
	_ = json.NewDecoder(subInfoResp.Body).Decode(&subInfo)
	if subInfo["autoPath"] != "/sub/"+subInfo["token"] {
		t.Fatalf("autoPath = %q, want /sub/%s", subInfo["autoPath"], subInfo["token"])
	}

	getWithUA := func(path, ua, accept string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if ua != "" {
			req.Header.Set("User-Agent", ua)
		}
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// Clash UA -> YAML + Vary + Profile-Title
	clash := getWithUA(subInfo["autoPath"], "clash-verge/v2.0.3", "*/*")
	if clash.Code != http.StatusOK || clash.Header().Get("Content-Type") != "application/yaml; charset=utf-8" {
		t.Fatalf("clash UA: status=%d ct=%q", clash.Code, clash.Header().Get("Content-Type"))
	}
	wantTitle := "base64:" + base64.StdEncoding.EncodeToString([]byte("SG-Hub"))
	if clash.Header().Get("Profile-Title") != wantTitle {
		t.Fatalf("Profile-Title = %q, want %q", clash.Header().Get("Profile-Title"), wantTitle)
	}
	if len(clash.Header().Values("Vary")) == 0 {
		t.Fatal("expected Vary header on auto subscription")
	}

	// sing-box UA -> JSON
	sb := getWithUA(subInfo["autoPath"], "SFA/1.11.0 (sing-box 1.11.0)", "*/*")
	if sb.Code != http.StatusOK || sb.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("sing-box UA: status=%d ct=%q", sb.Code, sb.Header().Get("Content-Type"))
	}

	// Shadowrocket & v2rayN UAs -> text/plain base64
	for _, ua := range []string{"Shadowrocket/2390", "v2rayN/7.10", ""} {
		rec := getWithUA(subInfo["autoPath"], ua, "")
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
			t.Fatalf("UA %q: status=%d ct=%q", ua, rec.Code, rec.Header().Get("Content-Type"))
		}
		if _, err := base64.StdEncoding.DecodeString(rec.Body.String()); err != nil {
			t.Fatalf("UA %q: body not valid base64: %v", ua, err)
		}
	}

	// Browser UA + text/html -> status page with CSP nonce and no attachment header
	html := getWithUA(subInfo["autoPath"], "Mozilla/5.0 Chrome/131.0.0.0 Safari/537.36", "text/html,application/xhtml+xml")
	if html.Code != http.StatusOK || html.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatalf("browser UA: status=%d ct=%q", html.Code, html.Header().Get("Content-Type"))
	}
	if html.Header().Get("Content-Disposition") != "" {
		t.Fatalf("browser HTML must not set Content-Disposition: %q", html.Header().Get("Content-Disposition"))
	}
	if !strings.Contains(html.Header().Get("Content-Security-Policy"), "nonce-") {
		t.Fatalf("browser HTML missing nonce CSP: %q", html.Header().Get("Content-Security-Policy"))
	}
	if !strings.Contains(html.Body.String(), "SG-Hub") || strings.Contains(html.Body.String(), "private_key") || strings.Contains(html.Body.String(), app.Credentials.AdminPath) {
		t.Fatalf("browser HTML content check failed")
	}

	// Browser HTML respects ui_language setting ("en").
	setLang := performJSON(handler, http.MethodPut, "/api/v1/settings/language", map[string]string{"language": "en"}, cookie.String(), session.CSRFToken)
	if setLang.Code != http.StatusOK {
		t.Fatalf("set language = %d %s", setLang.Code, setLang.Body.String())
	}
	htmlEN := getWithUA(subInfo["autoPath"], "Mozilla/5.0 Chrome/131.0.0.0 Safari/537.36", "text/html,application/xhtml+xml")
	if htmlEN.Code != http.StatusOK || !strings.Contains(htmlEN.Body.String(), `<html lang="en">`) || !strings.Contains(htmlEN.Body.String(), "Monthly Traffic") {
		t.Fatalf("browser HTML did not switch to English: status=%d", htmlEN.Code)
	}

	// Explicit ?format=clash overrides Browser UA
	override := getWithUA(subInfo["autoPath"]+"?format=clash", "Mozilla/5.0 Chrome/131.0.0.0 Safari/537.36", "text/html")
	if override.Code != http.StatusOK || override.Header().Get("Content-Type") != "application/yaml; charset=utf-8" {
		t.Fatalf("explicit format override failed: status=%d ct=%q", override.Code, override.Header().Get("Content-Type"))
	}
}

func TestBootstrapGzipCacheAndLocalFleetMeta(t *testing.T) {
	root := t.TempDir()
	cfg := config.Config{
		ListenAddress: "127.0.0.1:8080",
		DataDir:       filepath.Join(root, "data"), ConfigDir: filepath.Join(root, "config"),
		DatabasePath:  filepath.Join(root, "data", "j-ui.db"),
		SecretKeyPath: filepath.Join(root, "config", "secret.key"),
		SingBoxConfig: filepath.Join(root, "config", "sing-box.json"),
		SessionTTL:    time.Hour, MockEngine: true,
	}
	app, err := application.New(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()

	assetBody := strings.Repeat("console.log('j-ui');\n", 120)
	handler := api.NewHandler(fstest.MapFS{
		"index.html":            {Data: []byte("<!doctype html><html><body>J-UI</body></html>")},
		"assets/index-abc12.js": {Data: []byte(assetBody)},
	}, app.Dependencies)

	// 1. Unauthenticated /api/v1/bootstrap returns language and authenticated=false with no-store.
	unauth := performJSON(handler, http.MethodGet, "/api/v1/bootstrap", nil, "", "")
	if unauth.Code != http.StatusOK {
		t.Fatalf("unauth bootstrap = %d %s", unauth.Code, unauth.Body.String())
	}
	if !strings.Contains(unauth.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("bootstrap Cache-Control = %q, want no-store", unauth.Header().Get("Cache-Control"))
	}
	var unauthPayload struct {
		Language      string `json:"language"`
		Authenticated bool   `json:"authenticated"`
		Dashboard     any    `json:"dashboard"`
	}
	if err := json.NewDecoder(unauth.Body).Decode(&unauthPayload); err != nil {
		t.Fatal(err)
	}
	if unauthPayload.Language != "zh-CN" || unauthPayload.Authenticated || unauthPayload.Dashboard != nil {
		t.Fatalf("unexpected unauth bootstrap = %#v", unauthPayload)
	}

	// 2. Static asset caching + gzip compression vs index.html no-store.
	assetReq := httptest.NewRequest(http.MethodGet, "/"+app.Credentials.AdminPath+"/assets/index-abc12.js", nil)
	assetReq.Header.Set("Accept-Encoding", "gzip")
	assetRec := httptest.NewRecorder()
	handler.ServeHTTP(assetRec, assetReq)
	if assetRec.Code != http.StatusOK {
		t.Fatalf("asset status = %d", assetRec.Code)
	}
	if got := assetRec.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("asset Cache-Control = %q", got)
	}
	if got := assetRec.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("asset Content-Encoding = %q, want gzip", got)
	}
	if !strings.Contains(assetRec.Header().Get("Vary"), "Accept-Encoding") {
		t.Fatalf("asset Vary = %q, want Accept-Encoding", assetRec.Header().Get("Vary"))
	}
	gzReader, err := gzip.NewReader(bytes.NewReader(assetRec.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	decompressed, err := io.ReadAll(gzReader)
	_ = gzReader.Close()
	if err != nil || string(decompressed) != assetBody {
		t.Fatalf("decompressed asset mismatch: err=%v len=%d", err, len(decompressed))
	}

	indexReq := httptest.NewRequest(http.MethodGet, "/"+app.Credentials.AdminPath+"/", nil)
	indexRec := httptest.NewRecorder()
	handler.ServeHTTP(indexRec, indexReq)
	if !strings.Contains(indexRec.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("index Cache-Control = %q, want no-store", indexRec.Header().Get("Cache-Control"))
	}

	// 3. Login, configure public host, local hub meta, and remote server provider/providerUrl.
	login := performJSON(handler, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "admin", "password": app.Credentials.Password,
	}, "", "")
	cookie := login.Result().Cookies()[0]
	var session struct {
		CSRFToken string `json:"csrfToken"`
	}
	_ = json.NewDecoder(login.Body).Decode(&session)

	performJSON(handler, http.MethodPut, "/api/v1/settings/public-host", map[string]any{"publicHost": "sg.example.com"}, cookie.String(), session.CSRFToken)

	localPut := performJSON(handler, http.MethodPut, "/api/v1/fleet/local", map[string]any{
		"provider":    "ExampleCloud",
		"providerUrl": "https://cloud.example.com/client",
		"expiresAt":   "2027-06-30",
		"notes":       "Main hub",
	}, cookie.String(), session.CSRFToken)
	if localPut.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/fleet/local = %d %s", localPut.Code, localPut.Body.String())
	}
	localGet := performJSON(handler, http.MethodGet, "/api/v1/fleet/local", nil, cookie.String(), "")
	if localGet.Code != http.StatusOK || !strings.Contains(localGet.Body.String(), "ExampleCloud") {
		t.Fatalf("GET /api/v1/fleet/local = %d %s", localGet.Code, localGet.Body.String())
	}

	badLocal := performJSON(handler, http.MethodPut, "/api/v1/fleet/local", map[string]any{
		"provider": "Bad", "providerUrl": "javascript:alert(1)",
	}, cookie.String(), session.CSRFToken)
	if badLocal.Code != http.StatusBadRequest {
		t.Fatalf("invalid providerUrl status = %d, want 400", badLocal.Code)
	}

	srvCreated := performJSON(handler, http.MethodPost, "/api/v1/fleet/servers", map[string]any{
		"name": "edge-sydney", "countryCode": "AU", "host": "198.51.100.20",
		"provider": "AWS Lightsail", "providerUrl": "https://lightsail.aws.amazon.com",
		"resetDay": 1, "quotaBytes": 3 << 40,
	}, cookie.String(), session.CSRFToken)
	if srvCreated.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/fleet/servers = %d %s", srvCreated.Code, srvCreated.Body.String())
	}

	// 4. Authenticated /api/v1/bootstrap with gzip returns full dashboard in 1 request.
	bootReq := httptest.NewRequest(http.MethodGet, "/api/v1/bootstrap", nil)
	bootReq.Header.Set("Cookie", cookie.String())
	bootReq.Header.Set("Accept-Encoding", "gzip")
	bootRec := httptest.NewRecorder()
	handler.ServeHTTP(bootRec, bootReq)
	if bootRec.Code != http.StatusOK || bootRec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("auth bootstrap status=%d encoding=%q", bootRec.Code, bootRec.Header().Get("Content-Encoding"))
	}
	bootGZ, err := gzip.NewReader(bytes.NewReader(bootRec.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	bootBody, err := io.ReadAll(bootGZ)
	_ = bootGZ.Close()
	if err != nil {
		t.Fatal(err)
	}
	var bootPayload struct {
		Language      string `json:"language"`
		Authenticated bool   `json:"authenticated"`
		Session       *struct {
			Username  string `json:"username"`
			CSRFToken string `json:"csrfToken"`
		} `json:"session"`
		Dashboard *struct {
			PublicHost    string              `json:"publicHost"`
			FleetOverview model.FleetOverview `json:"fleetOverview"`
		} `json:"dashboard"`
	}
	if err := json.Unmarshal(bootBody, &bootPayload); err != nil {
		t.Fatalf("decode bootstrap: %v", err)
	}
	if !bootPayload.Authenticated || bootPayload.Session == nil || bootPayload.Session.CSRFToken == "" || bootPayload.Dashboard == nil {
		t.Fatalf("incomplete bootstrap payload: %#v", bootPayload)
	}
	if bootPayload.Dashboard.PublicHost != "sg.example.com" ||
		bootPayload.Dashboard.FleetOverview.Local.Provider != "ExampleCloud" ||
		len(bootPayload.Dashboard.FleetOverview.Servers) != 1 ||
		bootPayload.Dashboard.FleetOverview.Servers[0].ProviderURL != "https://lightsail.aws.amazon.com" {
		t.Fatalf("bootstrap fleet/meta mismatch: %#v", bootPayload.Dashboard)
	}

	// 5. SSE /api/v1/events must NEVER be gzip-compressed.
	sseCtx, sseCancel := context.WithCancel(context.Background())
	sseCancel()
	sseReq := httptest.NewRequest(http.MethodGet, "/api/v1/events", nil).WithContext(sseCtx)
	sseReq.Header.Set("Cookie", cookie.String())
	sseReq.Header.Set("Accept-Encoding", "gzip")
	sseRec := httptest.NewRecorder()
	handler.ServeHTTP(sseRec, sseReq)
	if sseRec.Header().Get("Content-Encoding") != "" {
		t.Fatalf("SSE must not set Content-Encoding, got %q", sseRec.Header().Get("Content-Encoding"))
	}
}
