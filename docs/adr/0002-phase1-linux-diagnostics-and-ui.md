# ADR 0002: Phase 1 Linux Diagnostics Core in Pure Rust + Optional GTK4 Panel Bridge

- **Date:** 2026-12-24
- **Status:** Accepted
- **Context:** Phase 1 requires `clients/linux/diagnostics.rs`, `workspace.open_sample`, typed adapters, an injectable clock, pinned dependencies/lockfiles, and a visible button trigger before wake-word integration in Phase 5. On the host machine (`Kali GNU/Linux Rolling`, GNOME Wayland), `rustc 1.100.1` and `cargo 1.100.1` are installed, while C development headers (`libgtk-4-dev`, `libdbus-1-dev`) are absent; `python3` with `PyGObject` (`Gtk 4.0`) and standard desktop tools (`gdbus`, `wpctl`, `gio`, `xdg-open`, `xdg-mime`) are installed.
- **Decision:**
  1. Implement the entire `clients/linux` Phase 1 core (`diagnostics`, `policy`, `action`, `clock`, `fixtures`, CLI, and tests) in **pure Rust (`std`)** with zero unreviewed third-party crates, using Cargo custom paths so `clients/linux/diagnostics.rs` matches the plan path directly.
  2. Interact with D-Bus/Portals/PipeWire/XDG via typed trait adapters (`PortalInspector`, `AudioInspector`, `DesktopOpener`, `WindowVerifier`, `Clock`), making unit and negative tests deterministic without touching live desktop state.
  3. Provide an optional thin GTK4 button window (`clients/linux/scripts/panel_gtk4.py`) launched via `friday-linux panel` that strictly delegates every action and state read to the Rust `friday-linux --json` binary.
- **Consequences:** Zero extra system package installs required in Phase 1, deterministic offline builds and tests, and a clean migration path to native `gtk4-rs` / `zbus` later if `-dev` libraries are installed.
