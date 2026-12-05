package helper

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/0xAmoxicillin/android-agent-fast-mcp/internal/adb"
)

const (
	Package     = "com.aam.helper"
	Service     = "com.aam.helper/com.aam.helper.AamAccessibilityService"
	DefaultPort = 27183
)

func Installed(ctx context.Context, client *adb.Client) (bool, error) {
	output, err := client.Shell(ctx, "pm", "list", "packages", Package)
	if err != nil {
		return false, err
	}
	return strings.Contains(output, "package:"+Package), nil
}

func Enabled(ctx context.Context, client *adb.Client) (bool, error) {
	output, err := client.Shell(ctx, "settings", "get", "secure", "enabled_accessibility_services")
	if err != nil {
		return false, err
	}
	return serviceListContains(output, Service), nil
}

func Bound(ctx context.Context, client *adb.Client) (bool, error) {
	output, err := client.Shell(ctx, "dumpsys", "accessibility")
	if err != nil {
		return false, err
	}
	return strings.Contains(output, "Service[label=AAM Helper"), nil
}

func Install(ctx context.Context, client *adb.Client, apkPath string) error {
	if apkPath == "" {
		return fmt.Errorf("helper APK path is empty")
	}
	if info, err := os.Stat(apkPath); err != nil || info.IsDir() {
		return fmt.Errorf("helper APK not found: %s", apkPath)
	}
	output, err := client.WithTimeout(120*time.Second).Run(ctx, "install", "-r", apkPath)
	if err != nil {
		return err
	}
	if strings.Contains(output, "Failure") {
		return fmt.Errorf("helper install failed: %s", strings.TrimSpace(output))
	}
	return nil
}

func Enable(ctx context.Context, client *adb.Client) error {
	// Starting the launcher activity clears Android's "stopped" state. Without
	// it, a force-stopped helper package cannot be rebound to accessibility.
	_, _ = client.Shell(ctx, "am", "start", "-n", Package+"/.MainActivity")
	output, err := client.Shell(ctx, "settings", "get", "secure", "enabled_accessibility_services")
	if err != nil {
		return err
	}
	next := addService(output, Service)
	if _, err := client.Shell(ctx, "settings", "put", "secure", "enabled_accessibility_services", next); err != nil {
		return err
	}
	if _, err := client.Shell(ctx, "settings", "put", "secure", "accessibility_enabled", "1"); err != nil {
		return err
	}
	return nil
}

func Disable(ctx context.Context, client *adb.Client) error {
	output, err := client.Shell(ctx, "settings", "get", "secure", "enabled_accessibility_services")
	if err != nil {
		return err
	}
	next := removeService(output, Service)
	if strings.TrimSpace(next) == "" {
		// `settings put ... ""` is rejected by some Android builds; delete the
		// setting instead when no services remain.
		if _, err := client.Shell(ctx, "settings", "delete", "secure", "enabled_accessibility_services"); err != nil {
			return err
		}
		if _, err := client.Shell(ctx, "settings", "put", "secure", "accessibility_enabled", "0"); err != nil {
			return err
		}
		return nil
	}
	_, err = client.Shell(ctx, "settings", "put", "secure", "enabled_accessibility_services", next)
	return err
}

// Rebind recovers an accessibility service that Android unbound or killed.
// Re-enabling alone does not clear the stopped state on all emulators.
func Rebind(ctx context.Context, client *adb.Client) error {
	_, _ = client.Shell(ctx, "am", "start", "-n", Package+"/.MainActivity")
	if err := Disable(ctx, client); err != nil {
		return err
	}
	time.Sleep(300 * time.Millisecond)
	return Enable(ctx, client)
}

func Uninstall(ctx context.Context, client *adb.Client) error {
	_, err := client.Run(ctx, "uninstall", Package)
	return err
}

// Ensure installs and enables the helper if needed. The caller must have
// obtained explicit user consent before calling this.
func Ensure(ctx context.Context, client *adb.Client, apkPath string) error {
	installed, err := Installed(ctx, client)
	if err != nil {
		return err
	}
	if !installed {
		if err := Install(ctx, client, apkPath); err != nil {
			return err
		}
	}
	enabled, err := Enabled(ctx, client)
	if err != nil {
		return err
	}
	if !enabled {
		if err := Enable(ctx, client); err != nil {
			return err
		}
	}
	return nil
}

func FindAPK() (string, error) {
	candidates := []string{}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "aam-a11y-helper.apk"))
	}
	candidates = append(candidates,
		filepath.Join("bin", "aam-a11y-helper.apk"),
		filepath.Join("tools", "a11y-helper", "aam-a11y-helper.apk"),
	)
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("aam-a11y-helper.apk not found; build it with tools/a11y-helper/build.sh")
}

func normalizeService(service string) string {
	service = strings.TrimSpace(service)
	packageName, class, ok := strings.Cut(service, "/")
	if !ok || packageName == "" || class == "" {
		return service
	}
	if strings.HasPrefix(class, ".") {
		return packageName + "/" + packageName + class
	}
	if !strings.Contains(class, ".") {
		return packageName + "/" + packageName + "." + class
	}
	return service
}

func serviceListContains(output, service string) bool {
	target := normalizeService(service)
	for _, item := range strings.Split(strings.TrimSpace(output), ":") {
		if normalizeService(item) == target {
			return true
		}
	}
	return false
}

func addService(output, service string) string {
	current := strings.TrimSpace(output)
	if current == "" || strings.EqualFold(current, "null") {
		return service
	}
	target := normalizeService(service)
	parts := strings.Split(current, ":")
	kept := make([]string, 0, len(parts)+1)
	seen := map[string]bool{}
	found := false
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		normalized := normalizeService(part)
		if normalized == target {
			found = true
		}
		if seen[normalized] {
			continue
		}
		seen[normalized] = true
		kept = append(kept, part)
	}
	if !found {
		kept = append(kept, service)
	}
	return strings.Join(kept, ":")
}

func removeService(output, service string) string {
	current := strings.TrimSpace(output)
	if current == "" || strings.EqualFold(current, "null") {
		return ""
	}
	target := normalizeService(service)
	parts := strings.Split(current, ":")
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" && normalizeService(part) != target {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, ":")
}
