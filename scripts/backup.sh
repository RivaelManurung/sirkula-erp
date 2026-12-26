#!/usr/bin/env bash
set -euo pipefail

# ADM-09: Backup terenkripsi PostgreSQL untuk deployment Docker / server produksi
BACKUP_DIR="${BACKUP_DIR:-./backups}"
BACKUP_PASSPHRASE="${BACKUP_PASSPHRASE:?BACKUP_PASSPHRASE wajib diisi}"
DATABASE_MIGRATE_URL="${DATABASE_MIGRATE_URL:?DATABASE_MIGRATE_URL wajib diisi}"

mkdir -p "$BACKUP_DIR"
STAMP="$(date -u +%Y%m%dT%H%M%SZ)"
OUT="$BACKUP_DIR/sirkula-${STAMP}.sql.gz.enc"

pg_dump --no-owner --no-privileges "$DATABASE_MIGRATE_URL" \
  | gzip -9 \
  | openssl enc -aes-256-cbc -salt -pbkdf2 -pass env:BACKUP_PASSPHRASE -out "$OUT"

sha256sum "$OUT" > "${OUT}.sha256" 2>/dev/null || shasum -a 256 "$OUT" > "${OUT}.sha256"
echo "Backup terenkripsi dibuat: $OUT"
