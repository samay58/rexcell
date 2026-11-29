#!/bin/bash
# Build rexcell and install it into ~/.local/bin.
set -euo pipefail
cd "$(dirname "$0")"

mkdir -p "$HOME/.local/bin"
go build -o rexcell .
rm -f "$HOME/.local/bin/rexcell"
cp rexcell "$HOME/.local/bin/rexcell"
chmod +x "$HOME/.local/bin/rexcell"
"$HOME/.local/bin/rexcell" --version
