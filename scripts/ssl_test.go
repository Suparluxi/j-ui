package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSSLScriptIssuesDomainAndIPv4Certificates(t *testing.T) {
	for _, test := range []struct {
		name string
		host string
		want string
	}{
		{name: "domain", host: "node.example.com", want: "-d node.example.com"},
		{name: "ipv4", host: "198.51.100.10", want: "--preferred-profile shortlived --ip-address 198.51.100.10"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			script, err := os.ReadFile("ssl.sh")
			if err != nil {
				t.Fatal(err)
			}
			rewritten := string(script)
			for old, replacement := range map[string]string{
				"/opt/j-ui/certbot":                      filepath.Join(root, "opt/j-ui/certbot"),
				"/usr/local/bin/j-ui":                    filepath.Join(root, "usr/local/bin/j-ui"),
				"/etc/letsencrypt":                       filepath.Join(root, "etc/letsencrypt"),
				"/etc/j-ui":                              filepath.Join(root, "etc/j-ui"),
				"if [[ ${EUID:-$(id -u)} -ne 0 ]]; then": "if false; then",
			} {
				rewritten = strings.ReplaceAll(rewritten, old, replacement)
			}
			scriptPath := filepath.Join(root, "ssl.sh")
			writeFixtureFile(t, scriptPath, rewritten, 0o700)
			logPath := filepath.Join(root, "commands.log")
			writeFixtureFile(t, filepath.Join(root, "usr/local/bin/j-ui"), `#!/bin/sh
printf 'j-ui %s\n' "$*" >>"$TEST_LOG"
exit 0
`, 0o755)
			writeFixtureFile(t, filepath.Join(root, "opt/j-ui/certbot/bin/certbot"), `#!/bin/sh
printf 'certbot %s\n' "$*" >>"$TEST_LOG"
host=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    -d|--ip-address) host="$2"; shift 2 ;;
    *) shift ;;
  esac
done
mkdir -p "$TEST_LETSENCRYPT/live/$host"
printf cert >"$TEST_LETSENCRYPT/live/$host/fullchain.pem"
printf key >"$TEST_LETSENCRYPT/live/$host/privkey.pem"
`, 0o755)
			if err := os.MkdirAll(filepath.Join(root, "etc/j-ui"), 0o700); err != nil {
				t.Fatal(err)
			}

			command := exec.Command("bash", scriptPath, test.host)
			command.Env = append(os.Environ(),
				"TEST_LOG="+logPath,
				"TEST_LETSENCRYPT="+filepath.Join(root, "etc/letsencrypt"),
			)
			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("ssl script failed: %v\n%s", err, output)
			}
			log, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(log), test.want) {
				t.Fatalf("certificate arguments missing %q:\n%s", test.want, log)
			}
			if !strings.Contains(string(log), "j-ui ensure-acme-firewall") ||
				!strings.Contains(string(log), "j-ui close-acme-firewall") {
				t.Fatalf("temporary ACME firewall lifecycle missing:\n%s", log)
			}
		})
	}
}

func TestSSLScriptRenewOnlyRestartsServicesViaDeployHook(t *testing.T) {
	for _, renewed := range []bool{false, true} {
		name := "no-renewal"
		if renewed {
			name = "renewed"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			script, err := os.ReadFile("ssl.sh")
			if err != nil {
				t.Fatal(err)
			}
			rewritten := string(script)
			for old, replacement := range map[string]string{
				"/opt/j-ui/certbot":                      filepath.Join(root, "opt/j-ui/certbot"),
				"/usr/local/bin/j-ui":                    filepath.Join(root, "usr/local/bin/j-ui"),
				"/etc/letsencrypt":                       filepath.Join(root, "etc/letsencrypt"),
				"/etc/j-ui":                              filepath.Join(root, "etc/j-ui"),
				"if [[ ${EUID:-$(id -u)} -ne 0 ]]; then": "if false; then",
			} {
				rewritten = strings.ReplaceAll(rewritten, old, replacement)
			}
			scriptPath := filepath.Join(root, "ssl.sh")
			writeFixtureFile(t, scriptPath, rewritten, 0o700)
			logPath := filepath.Join(root, "commands.log")
			fakeBin := filepath.Join(root, "fake-bin")
			writeFixtureFile(t, filepath.Join(fakeBin, "systemctl"), `#!/bin/sh
printf 'systemctl %s\n' "$*" >>"$TEST_LOG"
exit 0
`, 0o755)
			writeFixtureFile(t, filepath.Join(root, "usr/local/bin/j-ui"), `#!/bin/sh
printf 'j-ui %s\n' "$*" >>"$TEST_LOG"
exit 0
`, 0o755)
			writeFixtureFile(t, filepath.Join(root, "opt/j-ui/certbot/bin/certbot"), `#!/bin/sh
printf 'certbot %s\n' "$*" >>"$TEST_LOG"
deploy_hook=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --deploy-hook) deploy_hook="$2"; shift 2 ;;
    *) shift ;;
  esac
done
if [ "${TEST_RENEWED:-0}" = "1" ] && [ -n "$deploy_hook" ]; then
  sh -c "$deploy_hook"
fi
`, 0o755)

			renewFlag := "0"
			if renewed {
				renewFlag = "1"
			}
			command := exec.Command("bash", scriptPath, "--renew")
			command.Env = append(os.Environ(),
				"TEST_LOG="+logPath,
				"TEST_RENEWED="+renewFlag,
				"PATH="+fakeBin+":"+os.Getenv("PATH"),
			)
			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("ssl --renew failed: %v\n%s", err, output)
			}
			logBytes, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal(err)
			}
			logText := string(logBytes)
			if !strings.Contains(logText, "--deploy-hook "+scriptPath+" --deploy-hook") {
				t.Fatalf("certbot renew missing deploy-hook:\n%s", logText)
			}
			restartedSingBox := strings.Contains(logText, "systemctl try-restart j-ui-sing-box.service")
			restartedJUI := strings.Contains(logText, "systemctl try-restart j-ui.service")
			if renewed && (!restartedSingBox || !restartedJUI) {
				t.Fatalf("expected services to restart when renewed:\n%s", logText)
			}
			if !renewed && (restartedSingBox || restartedJUI) {
				t.Fatalf("services must not restart when no certificate was renewed:\n%s", logText)
			}
		})
	}
}
