package scripts_test

import (
	"os"
	"strings"
	"testing"
)

func TestCertificateRenewalUsesRecurringCalendarSchedule(t *testing.T) {
	content, err := os.ReadFile("../deploy/j-ui-certificate-renew.timer")
	if err != nil {
		t.Fatal(err)
	}
	timer := string(content)
	for _, expected := range []string{
		"OnCalendar=*-*-* 00,12:00:00",
		"RandomizedDelaySec=30min",
		"Persistent=true",
	} {
		if !strings.Contains(timer, expected) {
			t.Fatalf("certificate renewal timer missing %q", expected)
		}
	}
	if strings.Contains(timer, "OnUnitActiveSec=") {
		t.Fatal("certificate renewal timer must not depend on prior service activation")
	}
}

func TestServiceUnitsIncludePerformanceAndMemoryGuards(t *testing.T) {
	singboxUnit, err := os.ReadFile("../deploy/j-ui-sing-box.service")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(singboxUnit), "Nice=-5") {
		t.Fatal("j-ui-sing-box.service missing Nice=-5")
	}
	panelUnit, err := os.ReadFile("../deploy/j-ui.service")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(panelUnit), "Environment=GOMEMLIMIT=128MiB") {
		t.Fatal("j-ui.service missing Environment=GOMEMLIMIT=128MiB")
	}
}
