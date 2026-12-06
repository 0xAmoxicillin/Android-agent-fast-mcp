# AAM accessibility helper (optional)

This is an optional, explicitly enabled on-device helper for Android emulators
that do not ship `uiautomator` (for example MuMu). It uses an
`AccessibilityService` to expose a tiny localhost protocol:

- `dump`  -> accessibility tree XML (typically 10–50ms warm)
- `tap`   -> gesture dispatch by coordinates
- `swipe` -> gesture dispatch (waits for gesture completion)
- `screenshot` -> Android 11+ screenshot API, with optional `max_width`
- `foreground` -> active package name (<1ms fast path for app.foreground/wait)
- `global_action` -> back/home/recents via performGlobalAction
- `text`  -> replace the focused editable field (`ACTION_SET_TEXT`)
- `append` -> append to a non-password focused field
- `ping`

The Go MCP talks to it through `adb forward tcp:<port> tcp:<port>` when started
with `--a11y-port <port>`. If the helper is missing or fails, AAM automatically
falls back to pure ADB (`uiautomator` / `input tap` / `screencap`).

## Build

Requires Android build-tools (aapt2/d8/apksigner/zipalign) and JDK 11+.

```bash
JAVA_HOME=/opt/homebrew/opt/openjdk@21 tools/a11y-helper/build.sh
```

Output: `bin/aam-a11y-helper.apk`.

## Install / enable on a test emulator

The easiest path is the interactive manager:

```bash
bin/aam-helper setup
```

It selects the first online emulator (or use `--serial`), asks whether to
enable the helper, installs `bin/aam-a11y-helper.apk` if needed, enables the
accessibility service, and writes `~/.aam/config.json`. Start the MCP with no
extra flags; it reads the config and prefers the helper.

For manual setup:

```bash
adb -s emulator-5554 install -r bin/aam-a11y-helper.apk
EXISTING=$(adb -s emulator-5554 shell settings get secure enabled_accessibility_services | tr -d '\r')
adb -s emulator-5554 shell settings put secure enabled_accessibility_services \
  "${EXISTING}:com.aam.helper/com.aam.helper.AamAccessibilityService"
adb -s emulator-5554 shell settings put secure accessibility_enabled 1
adb -s emulator-5554 forward tcp:27183 tcp:27183
```

Start the MCP with:

```bash
bin/aam-mcp --adb /opt/homebrew/bin/adb --a11y-port 27183
```

Then `ui.snapshot mode=tree` reports `source: "a11y"`. On first startup,
`aam-mcp` can also ask through MCP form elicitation whether to enable the
helper; clients without elicitation should use `bin/aam-helper setup`. If an
emulator kills or unbinds the helper process, run `bin/aam-helper enable`
again; unlock the emulator first because accessibility services do not bind
while the user is locked. A clean APK reinstall may also require a disable /
enable cycle.

## Disable / remove

```bash
EXISTING=$(adb -s emulator-5554 shell settings get secure enabled_accessibility_services | tr -d '\r')
RESTORED=${EXISTING/":com.aam.helper\/com.aam.helper.AamAccessibilityService"/}
adb -s emulator-5554 shell settings put secure enabled_accessibility_services "$RESTORED"
adb -s emulator-5554 uninstall com.aam.helper
adb -s emulator-5554 forward --remove tcp:27183
```

## Android 13+ note

On newer AVD images, Android may keep a sideloaded accessibility service in
`Binding services` until the user allows restricted settings for the helper
app. In that case AAM falls back to `uiautomator` (AVD) or screenshot. MuMu
Android 12 binds the helper directly. This is an Android platform restriction,
not an AAM permission bypass.

## Security

This is a high-privilege accessibility service: it can read the entire UI and
inject gestures. Bind it to loopback only, use it only on test emulators, and
uninstall/disable it when not needed. It is not required for AAM's pure-ADB
mode.
