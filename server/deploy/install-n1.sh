#!/usr/bin/env bash
set -euo pipefail

BIN_SRC="${1:-./orttp-server-linux-arm64}"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

if [[ ! -f "$BIN_SRC" ]]; then
  echo "Binary not found: $BIN_SRC"
  exit 1
fi

sudo mkdir -p /opt/orttp/data/files
sudo cp "$BIN_SRC" /opt/orttp/orttp-server
sudo chmod +x /opt/orttp/orttp-server
sudo cp "$SCRIPT_DIR/orttp.service" /etc/systemd/system/orttp.service

if [[ ! -f /opt/orttp/orttp.env ]]; then
  cat <<'EOF' | sudo tee /opt/orttp/orttp.env >/dev/null
# 可选访问口令，留空表示局域网免密直连
ORTTP_TOKEN=
EOF
fi

sudo systemctl daemon-reload
sudo systemctl enable --now orttp.service
sudo systemctl status orttp.service --no-pager
