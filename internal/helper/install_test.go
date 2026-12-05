package helper

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xAmoxicillin/android-agent-fast-mcp/internal/adb"
)

func TestServiceList(t *testing.T) {
	if got := addService("null", Service); got != Service {
		t.Fatalf("addService(null) = %q", got)
	}
	if got := addService("cn.other/.Svc", Service); got != "cn.other/.Svc:"+Service {
		t.Fatalf("addService = %q", got)
	}
	if got := addService("cn.other/.Svc:"+Service, Service); got != "cn.other/.Svc:"+Service {
		t.Fatalf("duplicate addService = %q", got)
	}
	if got := removeService("cn.other/.Svc:"+Service, Service); got != "cn.other/.Svc" {
		t.Fatalf("removeService = %q", got)
	}
	if got := removeService(Service, Service); got != "" {
		t.Fatalf("removeService sole = %q", got)
	}
}

func TestDisableUsesSettingsDeleteWhenEmpty(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "args.log")
	path := filepath.Join(dir, "adb")
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$AAM_ARGS_LOG"
case "$*" in
  *"settings get secure enabled_accessibility_services"*) echo "com.aam.helper/com.aam.helper.AamAccessibilityService" ;;
  *) echo "ok" ;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AAM_ARGS_LOG", logPath)
	client := adb.New(path, "")
	if err := Disable(context.Background(), client); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "settings delete secure enabled_accessibility_services") {
		t.Fatalf("expected settings delete, got:\n%s", data)
	}
}

func TestServiceListNormalizesShorthand(t *testing.T) {
	shorthand := "com.aam.helper/.AamAccessibilityService"
	if got := addService(shorthand, Service); got != shorthand {
		t.Fatalf("shorthand should not be duplicated: %q", got)
	}
	if got := removeService(shorthand, Service); got != "" {
		t.Fatalf("shorthand should be removable: %q", got)
	}
	if got := addService("cn.other/.Svc:"+shorthand, Service); got != "cn.other/.Svc:"+shorthand {
		t.Fatalf("normalized duplicate: %q", got)
	}
}
