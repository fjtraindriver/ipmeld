#!/usr/bin/env bash
# Download the four database files into the data directory.
# Only needed when IPMELD_AUTO_UPDATE=false or for seeding a volume before
# the first start; otherwise the service downloads everything itself.
#
# Usage: scripts/download-data.sh [data-dir]   (default: ./data)
set -euo pipefail

DATA_DIR="${1:-./data}"
mkdir -p "$DATA_DIR"

MONTH="$(date +%Y-%m)"
download_dbip() {
    local kind="$1" out="$2" period url
    for period in "$MONTH" "$(date -d '1 month ago' +%Y-%m 2>/dev/null || date -v-1m +%Y-%m)"; do
        url="https://download.db-ip.com/free/dbip-${kind}-lite-${period}.mmdb.gz"
        echo "==> $url"
        if curl -fL "$url" | gunzip > "$DATA_DIR/$out.tmp"; then
            mv "$DATA_DIR/$out.tmp" "$DATA_DIR/$out"
            return 0
        fi
    done
    echo "failed to download DB-IP $kind lite" >&2
    return 1
}

download_dbip city dbip-city-lite.mmdb
download_dbip asn  dbip-asn-lite.mmdb

for f in ip2region_v4.xdb ip2region_v6.xdb; do
    echo "==> ip2region $f"
    curl -fL "https://raw.githubusercontent.com/lionsoul2014/ip2region/master/data/$f" -o "$DATA_DIR/$f.tmp"
    mv "$DATA_DIR/$f.tmp" "$DATA_DIR/$f"
done

ls -lh "$DATA_DIR"
