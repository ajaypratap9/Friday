# FRIDAY • Personal Device & Capability Matrix (Phase 1)

**Owner:** Ajay Pratap Singh (personal environment only — see [ADR 0001](adr/0001-personal-environment-scope.md))  
**Recorded:** 2026-12-24 · **Privacy:** Serial numbers, MAC-derived personal tags, and private filenames omitted.

## 1. Linux Host Inventory (Observed)

| Field | Observed Value |
|---|---|
| Distribution | Kali GNU/Linux Rolling (`2026.3`, `ID_LIKE=debian`) |
| Kernel & Architecture | `Linux 7.2.15+kali-amd64` · `x86_64` |
| CPU | `Intel(R) Core(TM) i5-10310U CPU @ 1.70GHz` (8 logical CPUs) |
| RAM & Swap | `7.5 GiB` RAM (`~1.7 GiB` available at inventory) · `19 GiB` Swap |
| Disk (`/`) | `226 GiB` total · `41 GiB` available (`81%` used) |
| Desktop & Session | GNOME (`XDG_CURRENT_DESKTOP=GNOME`) on Wayland (`XDG_SESSION_TYPE=wayland`) |
| Service Manager | `systemd 261` (`systemd --user` active) |
| Session Lock / Idle | GNOME screensaver `lock-enabled=true`, `idle-delay=300s` |
| Audio Stack | PipeWire `1.6.6` + WirePlumber (`pipewire`, `pipewire-pulse`, `wireplumber` active) |
| Audio Inputs (Sources) | On-Package HD Audio Digital Microphone (`default`), Stereo Microphone |
| Audio Outputs (Sinks) | On-Package HD Audio Speaker / HDMI-DP 1–3, Bluetooth Audio (`NuR_PartyB16` bluez5) |
| Cameras | `HP HD Camera` (V4L2: `/dev/video0`, `/dev/video1`) |
| Default Text Viewer | `org.gnome.TextEditor.desktop` (`xdg-mime query default text/plain`) |

## 2. Linux Portal & Bus Capabilities (Initial Probe)

| Capability | State | Version / Backend | Notes & Disabled-State Behaviour |
|---|---|---|---|
| Session D-Bus | `supported` | `DBUS_SESSION_BUS_ADDRESS` active | Rediscovered fresh on every probe run. |
| XDG Desktop Portal | `supported` | `xdg-desktop-portal` (`gnome` + `gtk` backends) | No cached grant assumptions across sessions. |
| Portal `OpenURI` | `supported` | `org.freedesktop.portal.OpenURI` + `gio`/`xdg-open` | Safe local `workspace.open_sample` uses pinned fixture path. |
| Portal `ScreenCast` | `supported` (unprompted) | `org.freedesktop.portal.ScreenCast` v5 (`AvailableSourceTypes=7`) | Explicit consent prompt required; opening screen is isolated from passive diagnostics. |
| Portal `RemoteDesktop` | `supported` (unprompted) | `org.freedesktop.portal.RemoteDesktop` v2 (`AvailableDeviceTypes=7`) | Required in Phase 6 for controlled Assist input; not exercised in Phase 1. |
| Portal `GlobalShortcuts` | `supported` (unprompted) | `org.freedesktop.portal.GlobalShortcuts` v1 | Target for configurable `Super+Shift+F` in Phase 5+. |
| Portal `PermissionStore` | `supported` | `org.freedesktop.impl.portal.PermissionStore` v2 | Read-only `Lookup`/`List` allows detecting denied grants without re-prompting. |
| GNOME Shell Introspect | `denied` | `org.gnome.Shell.Introspect` (`AccessDenied`) | GNOME restricts `GetRunningApplications`; visual confirmation must not rely on this. |
| AT-SPI Accessibility Bus | `supported` | `org.a11y.Bus` (`Atspi` desktop count: 1) | Can inspect exposed desktop app trees; falls back to `"Launched, display unverified"` if window absent. |
| PipeWire Audio Capture | `supported` (unprompted) | PipeWire `1.6.6` (`wpctl`) | Opening mic requires separate explicit test with visible indicator; disabled state allows manual text/button controls. |
| V4L2 Camera | `supported` (unprompted) | `/dev/video0`, `/dev/video1` | Off by default; gated behind explicit Phase 10/12 consent. |

## 3. Android Device & SDK Inventory

| Field | Status | Details |
|---|---|---|
| `adb` CLI | `supported` | `Android Debug Bridge version 1.0.41` (`/usr/bin/adb`) |
| Java Runtime / JDK | `supported` | Temurin JDK `21.0.13.1` (`/home/ajay/.local/jdk-21`) alongside `/usr/bin/java` |
| Android SDK / Gradle | `supported` | `/home/ajay/.local/android-sdk` (`platforms: android-35, android-37.0`, `build-tools: 35.0.0, 36.0.0`), Gradle `9.8.2` wrapper |
| Physical Android Device | `supported` | OnePlus `CPH2613` (`OP5D3FL1`), `arm64-v8a`, display `1080x2412` @ `480 dpi`, battery saver `low_power=0` (serial omitted) |
| Android SDK Level / Notifications / Background Restrictions | `supported` (TalkBack `UNVERIFIED`) | Android `16` (API `36`); `friday_general` notification channel (`VISIBILITY_PRIVATE`) verified via `DeviceVerificationTest` (`adb install -r -g` runtime `POST_NOTIFICATIONS` grant; ColorOS blocks shell `UiAutomation` permission grants); `adb reverse tcp:18080` loopback sync verified; manual TalkBack walkthrough `UNVERIFIED` |

## 4. Installed Developer Toolchains

| Tool | Version | Purpose |
|---|---|---|
| `git` | `2.53.0` | Version control on working branch |
| `rustc` / `cargo` | `1.100.1` | `clients/linux` pure-Rust core + unit/integration tests + `clippy` |
| `go` | `go1.27.4 linux/amd64` | `cmd/fridayd` coordinator + `internal/*` packages |
| `node` / `npm` | `v24.19.0` / `11.19.0` | Future Phase 9+ TypeScript workers |
| `python3` | `3.14.6` | Plan offline tools (`check_plan.py`) + optional GTK4 panel bridge (`PyGObject Gtk 4.0`) |
