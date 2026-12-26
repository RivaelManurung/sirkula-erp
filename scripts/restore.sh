#!/usr/bin/env bash
set -euo pipefail

# ADM-09 & AC-19: Restore backup terenkripsi ke database kosong
FILE="${1:?Pemakaian: ./scripts/restore.sh <berkas.sql.gz.enc>}"
TARGET_URL="${2:?Pemakaian: ./scripts/restore.sh <berkas.sql.gz.enc> <target_database_url>}"
BACKUP_PASSPHRASE="${BACKUP_PASSPHRASE:?BACKUP_PASSPHRASE wajib diisi}"

if [ -f "${FILE}.sha256" ]; then
  sha256sum -c "${FILE}.sha256" 2>/dev/null || shasum -a 256 -c "${FILE}.sha256"
fi

openssl enc -d -aes-256-cbc -pbkdf2 -pass env:BACKUP_PASSPHRASE -in "$FILE" \
  | gunzip \
  | psql "$TARGET_URL" -v ON_ERROR_STOP=1

echo "Restore selesai ke target database."
