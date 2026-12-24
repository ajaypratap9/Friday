//! Native desktop entry resolution, NetworkManager/BlueZ status adapters,
//! and uplink disconnect safety warnings.

use std::env;
use std::fs;
use std::path::{Path, PathBuf};
use std::process::Command;

/// Resolved `.desktop` launcher entry found on disk (never a web fallback).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct DesktopEntry {
    pub desktop_id: String,
    pub path: PathBuf,
    pub name: String,
}

/// Current NetworkManager + BlueZ status snapshot.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct NetworkBluetoothStatus {
    pub active_uplink_device: Option<String>,
    pub active_uplink_type: Option<String>,
    pub wifi_connected: bool,
    pub bluetooth_powered: bool,
    pub raw_summary: String,
}

/// Resolves an installed `.desktop` file by ID across standard XDG application dirs.
pub fn resolve_desktop_entry(desktop_id: &str) -> Result<DesktopEntry, String> {
    if desktop_id.contains('/') || desktop_id.contains("..") || !desktop_id.ends_with(".desktop") {
        return Err(format!("invalid desktop_id: {desktop_id}"));
    }

    let mut search_dirs = Vec::new();
    if let Ok(home) = env::var("HOME") {
        search_dirs.push(PathBuf::from(home).join(".local/share/applications"));
    }
    let data_dirs =
        env::var("XDG_DATA_DIRS").unwrap_or_else(|_| "/usr/local/share:/usr/share".to_string());
    for dir in data_dirs.split(':').filter(|s| !s.is_empty()) {
        search_dirs.push(Path::new(dir).join("applications"));
    }

    for dir in search_dirs {
        let candidate = dir.join(desktop_id);
        if candidate.is_file() {
            let content = fs::read_to_string(&candidate).unwrap_or_default();
            let name = content
                .lines()
                .find_map(|l| l.strip_prefix("Name="))
                .unwrap_or(desktop_id)
                .trim()
                .to_string();
            return Ok(DesktopEntry {
                desktop_id: desktop_id.to_string(),
                path: candidate,
                name,
            });
        }
    }
    Err(format!("desktop entry not installed: {desktop_id}"))
}

/// Inspects live NetworkManager (`nmcli`) and BlueZ (`bluetoothctl`) state.
pub fn inspect_network_and_bluetooth() -> NetworkBluetoothStatus {
    let mut active_dev = None;
    let mut active_type = None;
    let mut wifi_connected = false;

    if let Ok(out) = Command::new("nmcli")
        .args(["-t", "-f", "DEVICE,TYPE,STATE", "device", "status"])
        .output()
    {
        if out.status.success() {
            for line in String::from_utf8_lossy(&out.stdout).lines() {
                let cols: Vec<&str> = line.split(':').collect();
                if cols.len() >= 3 && cols[2] == "connected" && cols[1] != "loopback" {
                    active_dev = Some(cols[0].to_string());
                    active_type = Some(cols[1].to_string());
                    if cols[1] == "wifi" {
                        wifi_connected = true;
                    }
                    break;
                }
            }
        }
    }

    let bt_powered = Command::new("bluetoothctl")
        .arg("show")
        .output()
        .ok()
        .map(|o| String::from_utf8_lossy(&o.stdout).contains("Powered: yes"))
        .unwrap_or(false);

    let summary = format!(
        "uplink={:?} ({:?}), wifi_connected={}, bt_powered={}",
        active_dev, active_type, wifi_connected, bt_powered
    );
    NetworkBluetoothStatus {
        active_uplink_device: active_dev,
        active_uplink_type: active_type,
        wifi_connected,
        bluetooth_powered: bt_powered,
        raw_summary: summary,
    }
}

/// Explains consequences before disconnecting or toggling a network interface.
pub fn check_network_change_consequence(
    status: &NetworkBluetoothStatus,
    target_device: &str,
) -> Option<String> {
    if status.active_uplink_device.as_deref() == Some(target_device) {
        Some(format!(
            "WARNING: '{target_device}' ({}) is the active management uplink; disconnecting will sever remote VPS/Android connectivity until restored locally.",
            status.active_uplink_type.as_deref().unwrap_or("network")
        ))
    } else {
        None
    }
}
