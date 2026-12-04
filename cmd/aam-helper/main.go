package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/0xAmoxicillin/android-agent-fast-mcp/internal/adb"
	"github.com/0xAmoxicillin/android-agent-fast-mcp/internal/config"
	"github.com/0xAmoxicillin/android-agent-fast-mcp/internal/helper"
)

func main() {
	var (
		adbPath = flag.String("adb", "adb", "adb executable path")
		serial  = flag.String("serial", "", "device serial (default: first online emulator)")
		apk     = flag.String("apk", "", "path to aam-a11y-helper.apk")
		port    = flag.Int("port", 27183, "helper TCP port")
	)
	command, flagArgs, ok := splitCommand(os.Args[1:])
	if !ok {
		usage()
		return
	}
	if err := flag.CommandLine.Parse(flagArgs); err != nil {
		fatal(err)
	}
	client := adb.New(*adbPath, "")
	client.Timeout = 30 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	switch command {
	case "help", "-h", "--help":
		usage()
	case "status":
		serialValue, device, err := chooseDevice(ctx, client, *serial)
		if err != nil {
			fatal(err)
		}
		printStatus(ctx, client.WithSerial(serialValue), serialValue, device)
	case "install":
		serialValue, _, err := chooseDevice(ctx, client, *serial)
		if err != nil {
			fatal(err)
		}
		path := *apk
		if path == "" {
			path, err = helper.FindAPK()
			if err != nil {
				fatal(err)
			}
		}
		if err := helper.Install(ctx, client.WithSerial(serialValue), path); err != nil {
			fatal(err)
		}
		fmt.Printf("installed %s on %s\n", path, serialValue)
	case "enable":
		serialValue, _, err := chooseDevice(ctx, client, *serial)
		if err != nil {
			fatal(err)
		}
		if err := helper.Enable(ctx, client.WithSerial(serialValue)); err != nil {
			fatal(err)
		}
		fmt.Printf("enabled %s on %s\n", helper.Service, serialValue)
	case "disable":
		serialValue, _, err := chooseDevice(ctx, client, *serial)
		if err != nil {
			fatal(err)
		}
		if err := helper.Disable(ctx, client.WithSerial(serialValue)); err != nil {
			fatal(err)
		}
		fmt.Printf("disabled %s on %s\n", helper.Service, serialValue)
	case "uninstall":
		serialValue, _, err := chooseDevice(ctx, client, *serial)
		if err != nil {
			fatal(err)
		}
		_ = helper.Disable(ctx, client.WithSerial(serialValue))
		if err := helper.Uninstall(ctx, client.WithSerial(serialValue)); err != nil {
			fatal(err)
		}
		fmt.Printf("uninstalled %s on %s\n", helper.Package, serialValue)
	case "setup":
		runSetup(ctx, client, *serial, *apk, *port)
	default:
		usage()
		os.Exit(2)
	}
}

func splitCommand(args []string) (string, []string, bool) {
	for i, arg := range args {
		switch arg {
		case "setup", "status", "install", "enable", "disable", "uninstall", "help", "-h", "--help":
			rest := make([]string, 0, len(args)-1)
			rest = append(rest, args[:i]...)
			rest = append(rest, args[i+1:]...)
			return arg, rest, true
		}
	}
	return "", args, false
}

func usage() {
	fmt.Println(`aam-helper - optional accessibility helper manager

Usage:
  aam-helper setup    interactive install/enable and save ~/.aam/config.json
  aam-helper status   show helper install/accessibility status
  aam-helper install  install bin/aam-a11y-helper.apk
  aam-helper enable   enable the accessibility service
  aam-helper disable  disable the accessibility service
  aam-helper uninstall disable and uninstall the helper

Flags:
  --adb PATH      adb executable (default: adb)
  --serial SERIAL device serial (default: first online emulator)
  --apk PATH      helper APK path
  --port N        helper TCP port (default: 27183)`)
}

func runSetup(ctx context.Context, client *adb.Client, serial, apkPath string, port int) {
	serialValue, device, err := chooseDevice(ctx, client, serial)
	if err != nil {
		fatal(err)
	}
	deviceClient := client.WithSerial(serialValue)
	fmt.Printf("Device: %s (%s %s)\n", serialValue, device.Model, device.State)
	printStatus(ctx, deviceClient, serialValue, device)
	fmt.Println()
	fmt.Println("The optional AAM accessibility helper:")
	fmt.Println("  - installs a small APK (com.aam.helper) on this emulator")
	fmt.Println("  - enables an AccessibilityService that can read the UI and inject gestures")
	fmt.Println("  - makes ui.snapshot mode=tree ~20-80ms on emulators without uiautomator")
	fmt.Println("  - is NOT required; pure ADB remains the default fallback")
	fmt.Println()
	if !promptYesNo("Enable the AAM accessibility helper?", false) {
		if enabled, err := helper.Enabled(ctx, deviceClient); err == nil && enabled {
			if err := helper.Disable(ctx, deviceClient); err != nil {
				fatal(err)
			}
			fmt.Println("Disabled", helper.Service)
		}
		if err := config.Save(config.File{A11yMode: "off", A11yPort: port}); err != nil {
			fatal(err)
		}
		fmt.Println("Kept pure ADB mode. Config saved to", config.Path())
		return
	}
	if apkPath == "" {
		apkPath, err = helper.FindAPK()
		if err != nil {
			fatal(err)
		}
	}
	installed, err := helper.Installed(ctx, deviceClient)
	if err != nil {
		fatal(err)
	}
	if !installed {
		fmt.Println("Installing", apkPath)
		if err := helper.Install(ctx, deviceClient, apkPath); err != nil {
			fatal(err)
		}
	}
	if err := helper.Enable(ctx, deviceClient); err != nil {
		fatal(err)
	}
	if bound, _ := helper.Bound(ctx, deviceClient); !bound {
		fmt.Println("warning: helper enabled but not bound yet; Android 13+ may require allowing restricted settings for the helper app")
	}
	if err := config.Save(config.File{A11yMode: "on", A11yPort: port}); err != nil {
		fatal(err)
	}
	fmt.Println("Helper enabled. Config saved to", config.Path())
	fmt.Printf("Start AAM with: bin/aam-mcp --a11y-port %d\n", port)
}

func printStatus(ctx context.Context, client *adb.Client, serial string, device adb.Device) {
	installed, installErr := helper.Installed(ctx, client)
	enabled, enableErr := helper.Enabled(ctx, client)
	bound, _ := helper.Bound(ctx, client)
	fmt.Printf("Serial:     %s\n", serial)
	fmt.Printf("Model:      %s\n", device.Model)
	fmt.Printf("Installed:  %v\n", installed)
	fmt.Printf("Enabled:    %v\n", enabled)
	fmt.Printf("Bound:      %v\n", bound)
	if installErr != nil {
		fmt.Println("Install check error:", installErr)
	}
	if enableErr != nil {
		fmt.Println("Accessibility check error:", enableErr)
	}
	if cfg, err := config.Load(); err == nil {
		fmt.Printf("Config:     %s (a11y_mode=%q port=%d)\n", config.Path(), cfg.A11yMode, cfg.A11yPort)
	}
}

func chooseDevice(ctx context.Context, client *adb.Client, serial string) (string, adb.Device, error) {
	devices, err := client.WithSerial("").Devices(ctx)
	if err != nil {
		return "", adb.Device{}, err
	}
	if serial != "" {
		for _, device := range devices {
			if device.Serial == serial {
				if !device.Emulator {
					return "", adb.Device{}, fmt.Errorf("v1 only supports Android emulators; %s looks like a real device", serial)
				}
				return serial, device, nil
			}
		}
		return "", adb.Device{}, fmt.Errorf("device %s not found", serial)
	}
	for _, device := range devices {
		if device.State == "device" && device.Emulator {
			return device.Serial, device, nil
		}
	}
	return "", adb.Device{}, fmt.Errorf("no online Android emulator found")
}

func promptYesNo(question string, defaultYes bool) bool {
	reader := bufio.NewReader(os.Stdin)
	suffix := " [y/N] "
	if defaultYes {
		suffix = " [Y/n] "
	}
	fmt.Print(question + suffix)
	line, _ := reader.ReadString('\n')
	line = strings.ToLower(strings.TrimSpace(line))
	if line == "" {
		return defaultYes
	}
	return line == "y" || line == "yes" || line == "是"
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}
