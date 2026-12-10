#!/usr/bin/env sh
set -eu

CONTAINER="${1:-btc-gateway-regtest-postgres}"
DB_USER="${2:-btcgateway}"
DB_NAME="${3:-btcgateway_regtest}"
OUT_DIR="${4:-./backups}"

mkdir -p "$OUT_DIR"
STAMP="$(date -u +%Y%m%dT%H%M%SZ)"
OUT_FILE="${OUT_DIR}/${DB_NAME}_${STAMP}.sql.gz"

echo "Backing up ${DB_NAME} from ${CONTAINER} to ${OUT_FILE}..."
docker exec "$CONTAINER" pg_dump -U "$DB_USER" -d "$DB_NAME" --clean --if-exists | gzip > "$OUT_FILE"
echo "Backup complete: ${OUT_FILE}"
