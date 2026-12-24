# Phase 2 Staging & Backup/Restore Runbook

## 1. Build Pinned Coordinator Binary

```sh
CGO_ENABLED=0 go build -trimpath -o dist/fridayd ./cmd/fridayd
```

## 2. Install Under Dedicated Unprivileged Account

```sh
sudo useradd --system --no-create-home --shell /usr/sbin/nologin fridayd || true
sudo install -m 0755 dist/fridayd /usr/local/bin/fridayd
sudo install -d -o fridayd -g fridayd -m 0750 /var/lib/fridayd
sudo install -m 0644 ops/systemd/fridayd.service /etc/systemd/system/fridayd.service
sudo systemctl daemon-reload
sudo systemctl enable --now fridayd.service
```

Keep one tested prior binary (e.g., `/usr/local/bin/fridayd.prev`) alongside backups before upgrading (`reference/vps.md` 40 MiB rollback allocation).

## 3. Online Backup & Isolated Restore Verification (R22)

```sh
# Consistent snapshot without stopping writes:
fridayd --db /var/lib/fridayd/fridayd.db --backup-to /tmp/fridayd-backup.db

# Isolated verification (checks B-tree + FK integrity, invalidates running leases/grants/pushes):
fridayd --restore-verify /tmp/fridayd-backup.db
```

## 4. Resource Measurement (on systemd host)

```sh
systemctl show fridayd.service -p MemoryCurrent -p MemoryPeak
du -sh /var/lib/fridayd
```
