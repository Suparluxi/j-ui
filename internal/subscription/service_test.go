package subscription

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Suparluxi/j-ui/internal/model"
	"gopkg.in/yaml.v3"
)

func TestURIHandlesIPv6AndEscaping(t *testing.T) {
	node := model.Node{
		Name: "测试 #1", Protocol: model.ProtocolVLESSReality, Port: 443,
		Settings: map[string]any{
			"server_name": "example.com", "public_key": "public+key", "short_id": "abcd",
		},
	}
	client := model.Client{Name: "默认", Credential: map[string]any{
		"uuid": "00000000-0000-4000-8000-000000000000", "flow": "xtls-rprx-vision",
	}}
	link, err := URI(node, client, "2001:db8::1")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Hostname() != "2001:db8::1" || !strings.Contains(parsed.Fragment, "测试") {
		t.Fatalf("unexpected URI %q", link)
	}
}

func TestVLESSArgoExportsCloudflareEdgeEndpoint(t *testing.T) {
	node := model.Node{
		Name: "Argo", Protocol: model.ProtocolVLESSArgo, Port: 2080,
		Settings: map[string]any{"server_name": "argo.example.com", "ws_path": "/jui-argo"},
	}
	client := model.Client{Name: "default", Credential: map[string]any{
		"uuid": "00000000-0000-4000-8000-000000000000",
	}}
	link, err := URI(node, client, "argo.example.com")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Port() != "443" || parsed.Query().Get("security") != "tls" ||
		parsed.Query().Get("type") != "ws" || parsed.Query().Get("path") != "/jui-argo" {
		t.Fatalf("unexpected Argo URI %q", link)
	}
}

func TestURIExportsNewCustomProtocols(t *testing.T) {
	client := model.Client{Name: "default", Credential: map[string]any{
		"uuid":     "00000000-0000-4000-8000-000000000000",
		"username": "user", "password": "password",
	}}
	tests := []struct {
		protocol string
		scheme   string
		key      string
		value    string
	}{
		{model.ProtocolVLESSH2Reality, "vless", "type", "http"},
		{model.ProtocolVLESSGRPCReality, "vless", "type", "grpc"},
		{model.ProtocolAnyTLS, "anytls", "sni", "example.com"},
		{model.ProtocolAnyTLSReality, "anytls", "security", "reality"},
	}
	for _, test := range tests {
		node := model.Node{Name: test.protocol, Protocol: test.protocol, Port: 443, Settings: map[string]any{
			"server_name": "example.com", "public_key": "public", "short_id": "abcd",
			"transport_path": "/h2", "service_name": "jui-grpc",
		}}
		link, err := URI(node, client, "example.com")
		if err != nil {
			t.Fatalf("%s URI: %v", test.protocol, err)
		}
		parsed, err := url.Parse(link)
		if err != nil || parsed.Scheme != test.scheme || (test.key != "" && parsed.Query().Get(test.key) != test.value) {
			t.Fatalf("unexpected %s URI %q", test.protocol, link)
		}
	}
}

func TestURIProfilesFilterClientIncompatibleProtocols(t *testing.T) {
	client := model.Client{Name: "default", Credential: map[string]any{
		"uuid":     "00000000-0000-4000-8000-000000000000",
		"username": "user", "password": "password", "flow": "xtls-rprx-vision",
	}}
	items := []item{
		{
			host: "example.com",
			node: model.Node{Name: "Reality", Protocol: model.ProtocolVLESSReality, Port: 443, Settings: map[string]any{
				"server_name": "example.com", "public_key": "public", "short_id": "abcd",
			}},
			client: client,
		},
		{
			host: "example.com",
			node: model.Node{Name: "H2", Protocol: model.ProtocolVLESSH2Reality, Port: 8443, Settings: map[string]any{
				"server_name": "example.com", "public_key": "public", "short_id": "abcd", "transport_path": "/h2",
			}},
			client: client,
		},
		{
			host: "example.com",
			node: model.Node{Name: "AnyTLS+Reality", Protocol: model.ProtocolAnyTLSReality, Port: 9443, Settings: map[string]any{
				"server_name": "example.com", "public_key": "public", "short_id": "abcd",
			}},
			client: client,
		},
	}
	decode := func(profile string) string {
		body, err := base64.StdEncoding.DecodeString(string(renderURIList(items, profile)))
		if err != nil {
			t.Fatalf("decode %s profile: %v", profile, err)
		}
		return string(body)
	}
	if value := decode("v2rayn"); !strings.Contains(value, "#Reality") || !strings.Contains(value, "#H2") || !strings.Contains(value, "type=raw") || !strings.Contains(value, "headerType=http") || !strings.Contains(value, "anytls://") {
		t.Fatalf("unexpected v2rayN profile: %s", value)
	}
	if value := decode("shadowrocket"); !strings.Contains(value, "vless://") || strings.Contains(value, "anytls://") {
		t.Fatalf("unexpected Shadowrocket profile: %s", value)
	}
	if value := decode("base64"); !strings.Contains(value, "vless://") || !strings.Contains(value, "anytls://") {
		t.Fatalf("unexpected ordinary profile: %s", value)
	}
}

func TestDefaultClientNameIsNotAppended(t *testing.T) {
	node := model.Node{Name: "J-UI丨TUIC_9902", Protocol: model.ProtocolTUIC, Port: 9902,
		Settings: map[string]any{"server_name": "example.com"}}
	client := model.Client{Name: "default", Credential: map[string]any{
		"uuid": "00000000-0000-4000-8000-000000000000", "password": "secret",
	}}
	link, err := URI(node, client, "example.com")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(link, "default") || !strings.HasSuffix(link, "#J-UI%E4%B8%A8TUIC_9902") {
		t.Fatalf("unexpected default client display name: %s", link)
	}
	body, err := Clash([]item{{node: node, client: client, host: "example.com"}})
	if err != nil {
		t.Fatal(err)
	}
	var parsedClash struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal(body, &parsedClash); err != nil {
		t.Fatal(err)
	}
	value := string(body)
	if len(parsedClash.Proxies) != 1 || parsedClash.Proxies[0]["name"] != "J-UI丨TUIC_9902" ||
		!strings.Contains(value, "udp-relay-mode: native") || !strings.Contains(value, "- h3") {
		t.Fatalf("unexpected Mihomo output:\n%s", body)
	}
}

func TestClashTLSProtocolsEnableTLS(t *testing.T) {
	client := model.Client{Name: "default", Credential: map[string]any{
		"password": "secret",
	}}
	for _, protocol := range []string{model.ProtocolTrojanTLS, model.ProtocolAnyTLS} {
		body, err := Clash([]item{{
			host: "example.com",
			node: model.Node{
				Name: protocol, Protocol: protocol, Port: 443,
				Settings: map[string]any{"server_name": "example.com"},
			},
			client: client,
		}})
		if err != nil {
			t.Fatalf("%s Clash export: %v", protocol, err)
		}
		if !strings.Contains(string(body), "tls: true") {
			t.Fatalf("%s Clash export does not enable TLS:\n%s", protocol, body)
		}
	}
}

func TestURIProfilesPreserveTLSMarkers(t *testing.T) {
	client := model.Client{Name: "default", Credential: map[string]any{
		"uuid": "00000000-0000-4000-8000-000000000000", "password": "secret", "flow": "xtls-rprx-vision",
	}}
	for _, test := range []struct {
		protocol string
		security string
		scheme   string
	}{
		{model.ProtocolVLESSReality, "reality", "vless"},
		{model.ProtocolVLESSWSTLS, "tls", "vless"},
		{model.ProtocolTrojanTLS, "tls", "trojan"},
		{model.ProtocolAnyTLS, "", "anytls"},
		{model.ProtocolAnyTLSReality, "reality", "anytls"},
	} {
		node := model.Node{Name: test.protocol, Protocol: test.protocol, Port: 443, Settings: map[string]any{
			"server_name": "example.com", "public_key": "public", "short_id": "abcd", "ws_path": "/jui",
		}}
		for _, profile := range []string{"", "v2rayn", "shadowrocket"} {
			link, err := URIForProfile(node, client, "example.com", profile)
			if err != nil {
				t.Fatalf("%s/%s URI: %v", profile, test.protocol, err)
			}
			parsed, err := url.Parse(link)
			if err != nil {
				t.Fatalf("%s/%s URI parse: %v", profile, test.protocol, err)
			}
			if parsed.Scheme != test.scheme || (test.security != "" && parsed.Query().Get("security") != test.security) ||
				parsed.Query().Get("sni") != "example.com" {
				t.Fatalf("unexpected %s/%s URI: %s", profile, test.protocol, link)
			}
		}
	}
}

func TestSingBoxTLSProtocolsEnableTLS(t *testing.T) {
	protocols := []string{
		model.ProtocolVLESSReality, model.ProtocolVLESSH2Reality,
		model.ProtocolVLESSGRPCReality, model.ProtocolVLESSWSTLS,
		model.ProtocolTrojanTLS, model.ProtocolHysteria2,
		model.ProtocolTUIC, model.ProtocolAnyTLS, model.ProtocolAnyTLSReality,
		model.ProtocolVLESSArgo,
	}
	for _, protocol := range protocols {
		body, err := SingBox([]item{{
			host: "example.com",
			node: model.Node{Name: protocol, Protocol: protocol, Port: 443, Settings: map[string]any{
				"server_name": "example.com", "public_key": "public", "short_id": "abcd",
				"transport_path": "/h2", "service_name": "jui-grpc", "ws_path": "/jui",
			}},
			client: model.Client{Name: "default", Credential: map[string]any{
				"uuid": "00000000-0000-4000-8000-000000000000", "password": "secret", "flow": "xtls-rprx-vision",
			}},
		}})
		if err != nil {
			t.Fatalf("%s sing-box export: %v", protocol, err)
		}
		var document struct {
			Outbounds []map[string]any `json:"outbounds"`
		}
		if err := json.Unmarshal(body, &document); err != nil {
			t.Fatalf("%s sing-box JSON: %v", protocol, err)
		}
		var nodeOutbound map[string]any
		for _, outbound := range document.Outbounds {
			tag, _ := outbound["tag"].(string)
			if strings.HasPrefix(tag, "node-") {
				nodeOutbound = outbound
				break
			}
		}
		if nodeOutbound == nil {
			t.Fatalf("%s did not produce a node outbound", protocol)
		}
		tlsConfig, ok := nodeOutbound["tls"].(map[string]any)
		if !ok || tlsConfig["enabled"] != true {
			t.Fatalf("%s sing-box export does not enable TLS: %s", protocol, body)
		}
	}
}

func TestClashSkipsAnyTLSRealityUnsupportedByMihomo(t *testing.T) {
	body, err := Clash([]item{{
		host:   "example.com",
		node:   model.Node{Name: "unsupported", Protocol: model.ProtocolAnyTLSReality, Port: 443},
		client: model.Client{Name: "default", Credential: map[string]any{"password": "secret"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "name: unsupported") {
		t.Fatalf("AnyTLS+Reality leaked into Mihomo subscription:\n%s", body)
	}
}

func TestClashWithMihomo(t *testing.T) {
	binary := os.Getenv("MIHOMO_TEST_BINARY")
	if binary == "" {
		t.Skip("MIHOMO_TEST_BINARY is not set")
	}
	protocols := []string{
		model.ProtocolVLESSReality, model.ProtocolVLESSH2Reality,
		model.ProtocolVLESSGRPCReality, model.ProtocolVLESSWSTLS,
		model.ProtocolTrojanTLS, model.ProtocolHysteria2,
		model.ProtocolTUIC, model.ProtocolAnyTLS, model.ProtocolAnyTLSReality,
		model.ProtocolSOCKS5, model.ProtocolVLESSArgo,
	}
	var items []item
	for index, protocol := range protocols {
		items = append(items, item{
			host: "example.com",
			node: model.Node{
				ID: int64(index + 1), Name: "node " + protocol, Protocol: protocol, Port: 20000 + index,
				Settings: map[string]any{
					"server_name": "example.com", "public_key": "jNXHt1yRo0vDuchQlIP6Z0ZvjT3KtzVI-T4E7RoLJS0",
					"short_id": "0123456789abcdef", "ws_path": "/ws",
					"transport_path": "/h2", "service_name": "jui-grpc",
				},
			},
			client: model.Client{
				ID: int64(index + 1), Name: "default",
				Credential: map[string]any{
					"uuid":     "00000000-0000-4000-8000-000000000000",
					"password": "password", "username": "username",
					"flow": "xtls-rprx-vision",
				},
			},
		})
	}
	duplicate := items[0]
	duplicate.node.ID = 100
	duplicate.client.ID = 100
	items = append(items, duplicate)
	for _, profile := range []string{ClashProfileSplit, ClashProfileGlobal} {
		body, err := ClashWithProfile(items, profile, "example.com", "203.0.113.10")
		if err != nil {
			t.Fatalf("profile %s: %v", profile, err)
		}
		path := filepath.Join(t.TempDir(), "config-"+profile+".yaml")
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatal(err)
		}
		if output, err := exec.Command(binary, "-t", "-f", path).CombinedOutput(); err != nil {
			t.Fatalf("mihomo validation failed for %s: %v\n%s\nConfig:\n%s", profile, err, output, body)
		}
	}
}

func TestSingBoxSubscriptionWithSingBox(t *testing.T) {
	binary := os.Getenv("SINGBOX_TEST_BINARY")
	if binary == "" {
		t.Skip("SINGBOX_TEST_BINARY is not set")
	}
	protocols := []string{
		model.ProtocolVLESSReality, model.ProtocolVLESSH2Reality,
		model.ProtocolVLESSGRPCReality, model.ProtocolVLESSWSTLS,
		model.ProtocolTrojanTLS, model.ProtocolHysteria2,
		model.ProtocolTUIC, model.ProtocolAnyTLS, model.ProtocolAnyTLSReality,
		model.ProtocolSOCKS5, model.ProtocolVLESSArgo,
	}
	items := make([]item, 0, len(protocols))
	for index, protocol := range protocols {
		items = append(items, item{
			host: "example.com",
			node: model.Node{
				ID: int64(index + 1), Name: "node " + protocol,
				Protocol: protocol, Port: 20000 + index,
				Settings: map[string]any{
					"server_name":    "example.com",
					"public_key":     "jNXHt1yRo0vDuchQlIP6Z0ZvjT3KtzVI-T4E7RoLJS0",
					"short_id":       "0123456789abcdef",
					"ws_path":        "/ws",
					"transport_path": "/h2",
					"service_name":   "jui-grpc",
				},
			},
			client: model.Client{
				ID: int64(index + 1), Name: "default",
				Credential: map[string]any{
					"uuid":     "00000000-0000-4000-8000-000000000000",
					"password": "password", "username": "username",
					"flow": "xtls-rprx-vision",
				},
			},
		})
	}
	body, err := SingBox(items)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command(binary, "check", "-c", path).CombinedOutput(); err != nil {
		t.Fatalf("sing-box subscription validation failed: %v\n%s\nConfig:\n%s", err, output, body)
	}
}

func TestClashDisambiguatesDuplicateNames(t *testing.T) {
	items := []item{
		{
			host: "example.com",
			node: model.Node{ID: 1, Name: "same", Protocol: model.ProtocolSOCKS5, Port: 1080},
			client: model.Client{ID: 1, Name: "client", Credential: map[string]any{
				"username": "one", "password": "one",
			}},
		},
		{
			host: "example.com",
			node: model.Node{ID: 2, Name: "same", Protocol: model.ProtocolSOCKS5, Port: 1081},
			client: model.Client{ID: 2, Name: "client", Credential: map[string]any{
				"username": "two", "password": "two",
			}},
		},
	}
	body, err := Clash(items)
	if err != nil {
		t.Fatal(err)
	}
	value := string(body)
	if !strings.Contains(value, "same · client · n1-c1") ||
		!strings.Contains(value, "same · client · n2-c2") {
		t.Fatalf("duplicate names were not disambiguated:\n%s", body)
	}
}

func TestClashIsValidYAML(t *testing.T) {
	body, err := Clash([]item{{
		host: "example.com",
		node: model.Node{Name: "node: one", Protocol: model.ProtocolSOCKS5, Port: 1080},
		client: model.Client{Name: "default", Credential: map[string]any{
			"username": "user", "password": "p:a#s",
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "proxy-groups:") || !strings.Contains(string(body), "p:a#s") {
		t.Fatalf("unexpected YAML:\n%s", body)
	}
}

func TestNetworkOptimizationsInSubscriptions(t *testing.T) {
	client := model.Client{Name: "default", Credential: map[string]any{
		"uuid": "00000000-0000-4000-8000-000000000000", "password": "secret", "flow": "xtls-rprx-vision",
	}}
	tuicNode := model.Node{
		ID: 3, Name: "TUIC", Protocol: model.ProtocolTUIC, Port: 8883,
		Settings: map[string]any{"server_name": "example.com"},
	}
	link, err := URI(tuicNode, client, "example.com")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Query().Get("congestion_control") != "bbr" || parsed.Query().Get("reduce_rtt") != "1" {
		t.Fatalf("unexpected TUIC URI: %s", link)
	}

	items := []item{
		{
			host: "example.com",
			node: model.Node{
				ID: 1, Name: "Reality", Protocol: model.ProtocolVLESSReality, Port: 8881,
				Settings: map[string]any{"server_name": "example.com", "public_key": "pub", "short_id": "abcd"},
			},
			client: client,
		},
		{host: "example.com", node: tuicNode, client: client},
		{
			host: "example.com",
			node: model.Node{
				ID: 5, Name: "AnyTLS", Protocol: model.ProtocolAnyTLS, Port: 8885,
				Settings: map[string]any{"server_name": "example.com"},
			},
			client: client,
		},
	}
	clashYAML, err := Clash(items)
	if err != nil {
		t.Fatal(err)
	}
	clashText := string(clashYAML)
	for _, want := range []string{
		"unified-delay: true",
		"tcp-concurrent: true",
		"tolerance: 50",
		"congestion-controller: bbr",
		"reduce-rtt: true",
		"udp: true",
		"client-fingerprint: chrome",
	} {
		if !strings.Contains(clashText, want) {
			t.Fatalf("Clash subscription missing %q:\n%s", want, clashText)
		}
	}

	sbJSON, err := SingBox(items)
	if err != nil {
		t.Fatal(err)
	}
	sbText := string(sbJSON)
	for _, want := range []string{
		`"congestion_control": "bbr"`,
		`"udp_relay_mode": "native"`,
		`"zero_rtt_handshake": true`,
	} {
		if !strings.Contains(sbText, want) {
			t.Fatalf("sing-box subscription missing %q:\n%s", want, sbText)
		}
	}
}

func TestClashProfilesSupportAntiLeakSplitAndGlobal(t *testing.T) {
	items := []item{
		{
			host: "203.0.113.10",
			node: model.Node{
				ID: 1, Name: "SG-REALITY", Protocol: model.ProtocolVLESSReality, Port: 8881,
				Settings: map[string]any{"server_name": "www.visa.com.sg", "public_key": "pub", "short_id": "abcd"},
			},
			client: model.Client{
				ID: 1, Name: "default",
				Credential: map[string]any{"uuid": "00000000-0000-4000-8000-000000000000", "flow": "xtls-rprx-vision"},
			},
		},
		{
			host: "2001:db8::10",
			node: model.Node{
				ID: 2, Name: "SG-HY2", Protocol: model.ProtocolHysteria2, Port: 8882,
				Settings: map[string]any{"server_name": "sg.example.com"},
			},
			client: model.Client{
				ID: 2, Name: "default",
				Credential: map[string]any{"password": "secret"},
			},
		},
	}

	splitBody, err := ClashWithProfile(items, "", "203.0.113.10", "panel.example.com:8443")
	if err != nil {
		t.Fatal(err)
	}
	var splitDoc struct {
		DNS     map[string]any   `yaml:"dns"`
		TUN     map[string]any   `yaml:"tun"`
		Sniffer map[string]any   `yaml:"sniffer"`
		Groups  []map[string]any `yaml:"proxy-groups"`
		Rules   []string         `yaml:"rules"`
	}
	if err := yaml.Unmarshal(splitBody, &splitDoc); err != nil {
		t.Fatal(err)
	}
	splitText := string(splitBody)
	for _, want := range []string{
		"enhanced-mode: fake-ip",
		"fake-ip-ttl: 60",
		"https://1.1.1.1/dns-query#PROXY",
		"https://8.8.8.8/dns-query#PROXY",
		"+.googleapis.cn,+.xn--ngstr-lra8j.com,+.gvt1.com,+.gvt2.com",
		"+.snssdk.com,+.qishui.com,+.bdurl.net,+.zijieapi.com",
		"+.spaceship.com,+.spaceship-cdn.com,+.namecheap.com,+.porkbun.com,+.dynadot.com,+.namesilo.com,+.wise.com",
		"geosite:cn,private:",
		"+.panel.example.com",
		"strict-route: true",
		"tcp://any:53",
		"override-destination: true",
		"lazy: true",
	} {
		if !strings.Contains(splitText, want) {
			t.Fatalf("split Clash YAML missing %q:\n%s", want, splitText)
		}
	}
	wantRules := []string{
		"IP-CIDR,203.0.113.10/32,DIRECT,no-resolve",
		"DOMAIN-SUFFIX,panel.example.com,DIRECT",
		"IP-CIDR6,2001:db8::10/128,DIRECT,no-resolve",
		"GEOSITE,private,DIRECT",
		"GEOIP,LAN,DIRECT,no-resolve",
		"DOMAIN-SUFFIX,spaceship.com,DIRECT",
		"DOMAIN-SUFFIX,spaceship-cdn.com,DIRECT",
		"DOMAIN-SUFFIX,namecheap.com,DIRECT",
		"DOMAIN-SUFFIX,porkbun.com,DIRECT",
		"DOMAIN-SUFFIX,dynadot.com,DIRECT",
		"DOMAIN-SUFFIX,namesilo.com,DIRECT",
		"DOMAIN-SUFFIX,wise.com,DIRECT",
		"DOMAIN-SUFFIX,snssdk.com,DIRECT",
		"DOMAIN-SUFFIX,qishui.com,DIRECT",
		"DOMAIN-SUFFIX,bdurl.net,DIRECT",
		"DOMAIN-SUFFIX,zijieapi.com,DIRECT",
		"AND,((NETWORK,UDP),(DST-PORT,443)),REJECT",
		"GEOSITE,category-ai-!cn,PROXY",
		"GEOSITE,google-play,PROXY",
		"GEOSITE,google-cn,PROXY",
		"DOMAIN-SUFFIX,googleapis.cn,PROXY",
		"DOMAIN-SUFFIX,xn--ngstr-lra8j.com,PROXY",
		"DOMAIN-SUFFIX,gvt1.com,PROXY",
		"DOMAIN-SUFFIX,gvt2.com,PROXY",
		"GEOSITE,geolocation-!cn,PROXY",
		"GEOSITE,cn,DIRECT",
		"GEOIP,CN,DIRECT",
		"MATCH,PROXY",
	}
	if len(splitDoc.Rules) != len(wantRules) {
		t.Fatalf("split rules count = %d, want %d: %#v", len(splitDoc.Rules), len(wantRules), splitDoc.Rules)
	}
	for i, want := range wantRules {
		if splitDoc.Rules[i] != want {
			t.Fatalf("rule[%d] = %q, want %q", i, splitDoc.Rules[i], want)
		}
	}
	if splitDoc.TUN["strict-route"] != true || splitDoc.Sniffer["enable"] != true || splitDoc.DNS["enable"] != true {
		t.Fatalf("expected dns/tun/sniffer enabled in split profile:\n%s", splitText)
	}
	var globalGroup map[string]any
	for _, group := range splitDoc.Groups {
		if group["name"] == "GLOBAL" {
			globalGroup = group
			break
		}
	}
	if globalGroup == nil {
		t.Fatalf("expected explicit GLOBAL proxy group in split profile:\n%s", splitText)
	}
	if groupProxies, ok := globalGroup["proxies"].([]any); !ok || len(groupProxies) == 0 || groupProxies[0] != "PROXY" {
		t.Fatalf("expected GLOBAL proxy group to default to PROXY, got %#v", globalGroup["proxies"])
	}

	globalBody, err := ClashWithProfile(items, ClashProfileGlobal, "203.0.113.10", "panel.example.com")
	if err != nil {
		t.Fatal(err)
	}
	var globalDoc struct {
		DNS     map[string]any `yaml:"dns"`
		TUN     map[string]any `yaml:"tun"`
		Sniffer map[string]any `yaml:"sniffer"`
		Rules   []string       `yaml:"rules"`
	}
	if err := yaml.Unmarshal(globalBody, &globalDoc); err != nil {
		t.Fatal(err)
	}
	if len(globalDoc.DNS) != 0 || len(globalDoc.TUN) != 0 || len(globalDoc.Sniffer) != 0 {
		t.Fatalf("global profile should not force dns/tun/sniffer:\n%s", globalBody)
	}
	if len(globalDoc.Rules) != 1 || globalDoc.Rules[0] != "MATCH,PROXY" {
		t.Fatalf("global rules = %#v, want [MATCH,PROXY]", globalDoc.Rules)
	}

	if _, err := ClashWithProfile(items, "invalid"); err == nil {
		t.Fatalf("expected error for unsupported Clash profile")
	}
}

func TestClashWithCustomRulesAndValidation(t *testing.T) {
	items := []item{
		{
			node: model.Node{
				ID: 1, Name: "SG-Reality", Protocol: model.ProtocolVLESSReality, Port: 8881, Enabled: true,
				Settings: map[string]any{"server_name": "www.visa.com.sg", "public_key": "pub", "short_id": "01234567"},
			},
			client: model.Client{ID: 1, Enabled: true, Credential: map[string]any{"uuid": "11111111-1111-4111-8111-111111111111", "flow": "xtls-rprx-vision"}},
			host:   "203.0.113.10",
		},
	}
	rules, err := NormalizeSubscriptionRules(model.SubscriptionRules{
		DirectDomains: []string{" +.MyLocal.CN ", "mylocal.cn"},
		ProxyDomains:  []string{"*.SpecialAI.Example"},
		BlockQUIC:     false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rules.DirectDomains) != 1 || rules.DirectDomains[0] != "mylocal.cn" ||
		len(rules.ProxyDomains) != 1 || rules.ProxyDomains[0] != "specialai.example" {
		t.Fatalf("normalized rules = %#v", rules)
	}
	body, err := ClashWithOptions(items, ClashProfileSplit, rules, "203.0.113.10")
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	if !strings.Contains(text, "DOMAIN-SUFFIX,mylocal.cn,DIRECT") ||
		!strings.Contains(text, "DOMAIN-SUFFIX,specialai.example,PROXY") ||
		!strings.Contains(text, "+.mylocal.cn") {
		t.Fatalf("custom rules missing from Clash YAML:\n%s", text)
	}
	if strings.Contains(text, "AND,((NETWORK,UDP),(DST-PORT,443)),REJECT") {
		t.Fatalf("QUIC block rule should be omitted when BlockQUIC=false:\n%s", text)
	}
	if _, err := NormalizeSubscriptionRules(model.SubscriptionRules{
		DirectDomains: []string{"bad,DIRECT\n- MATCH,DIRECT"},
	}); err == nil {
		t.Fatal("expected domain injection to be rejected")
	}
}
