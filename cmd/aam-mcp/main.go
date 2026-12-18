package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/0xAmoxicillin/android-agent-fast-mcp/internal/aam"
	"github.com/0xAmoxicillin/android-agent-fast-mcp/internal/badger"
	"github.com/0xAmoxicillin/android-agent-fast-mcp/internal/config"
	"github.com/0xAmoxicillin/android-agent-fast-mcp/internal/helper"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const version = "0.3.0"

func main() {
	var (
		adbPath       = flag.String("adb", "adb", "adb executable path")
		emulatorPath  = flag.String("emulator", "", "Android emulator executable path")
		serial        = flag.String("serial", "", "default device serial")
		screenshot    = flag.String("screenshot-dir", "", "screenshot output directory")
		allowInstall  = flag.Bool("allow-install", false, "allow app.install")
		allowWipe     = flag.Bool("allow-wipe", false, "allow emulator wipe-data")
		a11yPort      = flag.Int("a11y-port", 0, "optional host-side accessibility helper TCP port (0 disables; auto-picks a free port on conflict)")
		a11yMode      = flag.String("a11y-mode", "", "accessibility helper mode: ask, on, or off (default: ask on first run)")
		badgerMCP     = flag.String("badger-mcp", "", "path to Badger MCP executable; enables the badger security gateway (env BADGER_MCP_BIN)")
		badgerURL     = flag.String("badger-url", "", "URL of a running Badger MCP HTTP server, e.g. http://127.0.0.1:8765/mcp (env BADGER_MCP_URL)")
		badgerTimeout = flag.Int("badger-timeout", 300, "timeout in seconds for Badger gateway tool calls")
		noBadger      = flag.Bool("no-badger", false, "disable the Badger gateway (ignores --badger-* flags and BADGER_MCP_* env)")
		showVersion   = flag.Bool("version", false, "print version")
	)
	flag.Parse()

	if *showVersion {
		fmt.Println(version)
		return
	}

	log.SetOutput(os.Stderr)
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)

	mode := strings.ToLower(strings.TrimSpace(*a11yMode))
	port := *a11yPort
	if stored, err := config.Load(); err == nil {
		if mode == "" {
			mode = strings.ToLower(stored.A11yMode)
		}
		if port == 0 {
			port = stored.A11yPort
		}
	}
	if port == 0 {
		port = 27183
	}
	explicitPort := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "a11y-port" && *a11yPort > 0 {
			explicitPort = true
		}
	})
	if explicitPort {
		mode = "on"
	}
	if mode == "" {
		mode = "ask"
	}
	if mode != "ask" && mode != "on" && mode != "off" {
		log.Fatalf("invalid --a11y-mode %q: want ask, on, or off", mode)
	}
	helperPort := 0
	autoInstall := false
	if mode == "on" {
		helperPort = port
		autoInstall = true
	}
	session := aam.NewSession(aam.Config{
		ADBPath:         *adbPath,
		Serial:          *serial,
		EmulatorPath:    *emulatorPath,
		ScreenshotDir:   *screenshot,
		AllowInstall:    *allowInstall,
		AllowWipe:       *allowWipe,
		Timeout:         15 * time.Second,
		A11yPort:        helperPort,
		A11yAutoInstall: autoInstall,
		TrackDevices:    true,
	})
	defer session.Close()
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "android-agent-fast-mcp",
		Version: version,
	}, nil)
	aam.Register(server, session)
	badgerBin, badgerEndpoint := resolveBadgerGateway(*badgerMCP, *badgerURL, *noBadger)
	if badgerBin != "" || badgerEndpoint != "" {
		bridge := badger.New(badger.Config{
			BinaryPath:   badgerBin,
			URL:          badgerEndpoint,
			ADBPath:      *adbPath,
			EmulatorPath: *emulatorPath,
			Timeout:      time.Duration(*badgerTimeout) * time.Second,
			Serial:       session.SelectedSerial,
		})
		defer bridge.Close()
		badger.Register(server, bridge)
		log.Printf("badger gateway enabled (%s), lazy start on first badger call", bridge.Mode())
	}
	if mode == "ask" {
		go promptHelper(server, session, port)
	}

	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		log.Fatal(err)
	}
}

// resolveBadgerGateway picks the Badger backend from explicit flags or
// environment variables.  The gateway stays disabled unless the user opts in;
// explicit flags win over env, and --no-badger disables it entirely.
func resolveBadgerGateway(binFlag, urlFlag string, disabled bool) (string, string) {
	if disabled {
		return "", ""
	}
	bin := strings.TrimSpace(binFlag)
	endpoint := strings.TrimSpace(urlFlag)
	if bin == "" && endpoint == "" {
		bin = strings.TrimSpace(os.Getenv("BADGER_MCP_BIN"))
		endpoint = strings.TrimSpace(os.Getenv("BADGER_MCP_URL"))
	}
	if endpoint != "" {
		bin = ""
	}
	return bin, endpoint
}

// promptHelper asks the user once, through MCP form elicitation, whether to
// install/enable the optional accessibility helper. If the client does not
// support elicitation, it leaves pure ADB mode untouched and logs a hint.
func promptHelper(server *mcp.Server, session *aam.Session, port int) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	var target *mcp.ServerSession
	for {
		for candidate := range server.Sessions() {
			if candidate.InitializeParams() != nil {
				target = candidate
				break
			}
		}
		if target != nil {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(200 * time.Millisecond):
		}
	}
	time.Sleep(500 * time.Millisecond)
	params := &mcp.ElicitParams{
		Mode: "form",
		Message: "Enable the optional AAM accessibility helper? It installs a small APK " +
			"(com.aam.helper) and enables an accessibility service that can read the UI and " +
			"inject gestures. This is optional; pure ADB remains the fallback.",
		RequestedSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"enable_helper": map[string]any{
					"type":        "boolean",
					"title":       "Enable AAM accessibility helper",
					"description": "Install/enable the helper on the selected emulator for fast UI tree and gesture control.",
				},
			},
			"required": []string{"enable_helper"},
		},
	}
	var result *mcp.ElicitResult
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		result, err = target.Elicit(ctx, params)
		if err == nil {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
	if err != nil {
		log.Printf("accessibility helper prompt unavailable (client may not support elicitation): %v", err)
		log.Printf("run bin/aam-helper setup to install/enable the helper explicitly")
		return
	}
	enable := false
	if result.Action == "accept" {
		if value, ok := result.Content["enable_helper"].(bool); ok {
			enable = value
		}
	}
	if enable {
		session.ConfigureHelper(port, true)
		if _, err := helper.FindAPK(); err != nil {
			log.Printf("helper APK not found (%v); run tools/a11y-helper/build.sh or bin/aam-helper setup", err)
		}
		_ = config.Save(config.File{A11yMode: "on", A11yPort: port})
		log.Printf("accessibility helper enabled by user")
	} else {
		_ = config.Save(config.File{A11yMode: "off", A11yPort: port})
		log.Printf("accessibility helper declined; using pure ADB")
	}
}
