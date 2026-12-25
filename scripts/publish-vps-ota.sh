#!/usr/bin/env bash
# Build bumped Admin & Teammate APKs locally and publish them directly to the live VPS OTA server.
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
COORD_URL="${FRIDAY_COORDINATOR_URL:-https://43.204.217.190:18443}"
CA_CERT="${FRIDAY_CA_CERT:-$REPO_ROOT/clients/android/app/src/main/res/raw/friday_ca.crt}"
VERSION_CODE="${1:-$(date +%s)}"
VERSION_NAME="${2:-0.8.$VERSION_CODE}"
NOTES="${3:-Auto-published build v$VERSION_CODE}"

if [[ -f "$REPO_ROOT/.env" ]]; then
  set -a
  # shellcheck disable=SC1091
  source "$REPO_ROOT/.env"
  set +a
fi

cd "$REPO_ROOT/clients/android"
JAVA_HOME="${JAVA_HOME:-$HOME/.local/jdk-21}" ./gradlew \
  -PFRIDAY_VERSION_CODE="$VERSION_CODE" \
  -PFRIDAY_VERSION_NAME="$VERSION_NAME" \
  :app:assembleAdminDebug :app:assembleTeammateDebug

TOKEN="${FRIDAY_UPDATE_SECRET:-}"
AUTH_ARGS=()
if [[ -n "$TOKEN" ]]; then
  AUTH_ARGS=(-H "X-Friday-Update-Key: $TOKEN")
else
  LOGIN_JSON="$(curl -fsS --cacert "$CA_CERT" -H 'Content-Type: application/json' \
    -d "{\"username\":\"${FRIDAY_ADMIN_USER:-ajaypratap}\",\"password\":\"${FRIDAY_ADMIN_PASS:-}\"}" \
    "$COORD_URL/v1/auth/login")"
  BEARER="$(python3 -c 'import json,sys; print(json.load(sys.stdin)["access_token"])' <<<"$LOGIN_JSON")"
  AUTH_ARGS=(-H "Authorization: Bearer $BEARER")
fi

for flavor in admin teammate; do
  APK="$REPO_ROOT/clients/android/app/build/outputs/apk/$flavor/debug/app-$flavor-debug.apk"
  echo "Publishing $flavor v$VERSION_CODE ($APK) -> $COORD_URL ..."
  curl -fsS --cacert "$CA_CERT" "${AUTH_ARGS[@]}" \
    -F "flavor=$flavor" \
    -F "version_code=$VERSION_CODE" \
    -F "version_name=$VERSION_NAME" \
    -F "release_notes=$NOTES" \
    -F "file=@$APK" \
    "$COORD_URL/v1/updates/admin/publish"
  echo ""
done
