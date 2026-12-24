# FRIDAY • Admin, Teammate & Desktop GUI Roadmap Notes

**Owner:** Ajay Pratap Singh (personal + company-team workspace)  
**Recorded:** 2026-12-24 · **Order requested (`A1`):**
1. **Admin Android App** (with login, Muse AI sidebar UI, `fridayprofile.jpeg` branding, clean pages, working live AI reply)
2. **Teammate Android App** (pre-created login only, Chat-only UI, read-only AI help)
3. **Laptop / PC GUI** (device selector and team/admin dashboard — deferred per owner instruction)

## Deferred Milestone 2: Teammate Android App (Confirmed `A2` / `A3`)

- **Access & Navigation (`A2`):**
  - Strictly **Chat screen only** (`New Chat`, `Recent Chats`, logged-in account footer in sidebar).
  - Hide `Call`, `Tasks`, `Devices`, `Memory`, and `Settings` completely.
  - Pre-provisioned account login only (no public sign-up / registration on app).
- **Assistant Behavior & Onboarding (`A3`):**
  - Read-only general AI help: cannot execute tasks on admin machines, cannot access Ajay's personal memory, personal schedule, or private device data.
  - On very first app open by a teammate, display a one-time onboarding welcome message:
    `"I am FRIDAY, Ajay's personal assistant. If you have access to me, it means you are very special to Ajay."`
  - On subsequent opens / normal `"Who are you?"` queries, keep the standard short introduction (`"I am FRIDAY, Ajay's personal assistant."`).
- **Requested Permissions & Technical / Privacy Boundaries (`A4` Review):**
  - Owner requested startup runtime permissions (`Notifications`, `Contacts`, `Location`, `Gallery`) plus remote controls (`Screen Off`, `Wi-Fi`, `Bluetooth`, `Hotspot`) on company devices.
  - **Platform & Safety Constraints (must be addressed explicitly in Milestone 2 & 3):**
    1. On Android 10+ (including Android 16 / SDK 36), ordinary third-party APKs **cannot** programmatically toggle Wi-Fi, Bluetooth, Mobile Hotspot, or force remote Screen Off without **Android Enterprise Device Owner / Dedicated Managed Device provisioning (`DevicePolicyManager` via QR/DPC)** on company-owned wiped hardware.
    2. Silent/passive scraping of private photo galleries, full personal SMS/Messages, and personal contacts violates Google Play / OS privacy boundaries and FRIDAY's `R05`/`R06` security model. Any enterprise telemetry added for managed work devices must use an explicit work-device consent disclosure banner, visible active status indicator, and Android Enterprise DPC controls (never covert monitoring).

## Deferred Milestone 3: Laptop / PC Desktop GUI (`A1` — Save for Later)

- **Target Host:** Kali Linux GNOME Wayland workstation (`clients/linux`).
- **Planned Scope:**
  - Upgrade minimal GTK4 helper (`clients/linux/scripts/panel_gtk4.py`) or build dedicated desktop GUI synced with `fridayd`.
  - Add **Devices** panel to select paired admin/company devices, view consented live status/check-in telemetry, and trigger authorized actions per device capability revision.
  - Add multi-turn AI **tool-calling** loop once coordinator is hosted on cloud VPS (`tool_choice` / structured server-gated tool declarations per `R04`/`R05`).
