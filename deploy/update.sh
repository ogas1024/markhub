#!/usr/bin/env bash
set -euo pipefail

# Safe pull-based auto-updater for a single-host MarkHub Docker Compose deployment.
# Checks GHCR for a newer image digest, restarts only when updated, verifies /healthz,
# and automatically rolls back to the previous local image if healthcheck fails.

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

if [[ -n "${MARKHUB_DEPLOY_DIR:-}" ]]; then
  DEPLOY_DIR="${MARKHUB_DEPLOY_DIR}"
elif [[ -f "${SCRIPT_DIR}/docker-compose.yml" || -f "${SCRIPT_DIR}/compose.yaml" ]]; then
  DEPLOY_DIR="${SCRIPT_DIR}"
elif [[ -f "${SCRIPT_DIR}/../docker-compose.yml" || -f "${SCRIPT_DIR}/../compose.yaml" ]]; then
  DEPLOY_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
else
  DEPLOY_DIR="${PWD}"
fi

SERVICE="${MARKHUB_SERVICE:-markhub}"
HEALTH_URL="${MARKHUB_HEALTH_URL:-http://127.0.0.1:8080/healthz}"
HEALTH_TIMEOUT="${MARKHUB_HEALTH_TIMEOUT:-30}"
LOCK_DIR="${MARKHUB_LOCK_DIR:-/tmp/markhub-update.lock}"

log() {
  printf '[%s] [markhub-update] %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$*"
}

check_health() {
  if command -v curl >/dev/null 2>&1; then
    curl -fsS --max-time 3 "${HEALTH_URL}" >/dev/null 2>&1
  elif command -v wget >/dev/null 2>&1; then
    wget -qO- --timeout=3 "${HEALTH_URL}" >/dev/null 2>&1
  else
    log "ERROR: neither curl nor wget is available for health checks"
    return 1
  fi
}

wait_healthy() {
  local deadline=$((SECONDS + HEALTH_TIMEOUT))
  while (( SECONDS < deadline )); do
    if check_health; then
      return 0
    fi
    sleep 1
  done
  return 1
}

if ! mkdir "${LOCK_DIR}" 2>/dev/null; then
  log "Another update is already running (${LOCK_DIR}); skipping."
  exit 0
fi
trap 'rmdir "${LOCK_DIR}" 2>/dev/null || true' EXIT

cd "${DEPLOY_DIR}"

IMAGE_REF="${MARKHUB_IMAGE:-$(docker compose config --images "${SERVICE}" 2>/dev/null | head -n 1 || true)}"
if [[ -z "${IMAGE_REF}" ]]; then
  IMAGE_REF="ghcr.io/ogas1024/markhub:latest"
fi

CONTAINER_ID="$(docker compose ps -q "${SERVICE}" 2>/dev/null | head -n 1 || true)"
OLD_IMAGE_ID=""
CONTAINER_RUNNING="false"
if [[ -n "${CONTAINER_ID}" ]]; then
  OLD_IMAGE_ID="$(docker inspect --format='{{.Image}}' "${CONTAINER_ID}" 2>/dev/null || true)"
  CONTAINER_RUNNING="$(docker inspect --format='{{.State.Running}}' "${CONTAINER_ID}" 2>/dev/null || echo false)"
fi

docker compose pull --quiet "${SERVICE}"
NEW_IMAGE_ID="$(docker image inspect --format='{{.Id}}' "${IMAGE_REF}" 2>/dev/null || true)"

if [[ -n "${OLD_IMAGE_ID}" && "${OLD_IMAGE_ID}" == "${NEW_IMAGE_ID}" && "${CONTAINER_RUNNING}" == "true" ]]; then
  exit 0
fi

log "Updating ${SERVICE} (${OLD_IMAGE_ID:-none} -> ${NEW_IMAGE_ID:-unknown})"
docker compose up -d "${SERVICE}"

if wait_healthy; then
  log "Update succeeded; ${HEALTH_URL} is healthy."
  exit 0
fi

log "ERROR: ${SERVICE} failed health check within ${HEALTH_TIMEOUT}s. Recent container logs:"
docker compose logs --tail=40 "${SERVICE}" >&2 || true

if [[ -n "${OLD_IMAGE_ID}" && "${OLD_IMAGE_ID}" != "${NEW_IMAGE_ID}" ]]; then
  log "Rolling back ${IMAGE_REF} to previous image ${OLD_IMAGE_ID}..."
  docker tag "${OLD_IMAGE_ID}" "${IMAGE_REF}"
  docker compose up -d --no-deps "${SERVICE}"
  if wait_healthy; then
    log "Rollback succeeded; previous version is healthy again."
  else
    log "ERROR: rollback container is still unhealthy; manual inspection required (check /data/pre-migrate-backups/)."
  fi
fi

exit 1
