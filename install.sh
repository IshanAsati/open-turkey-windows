#!/bin/bash
# =============================================================================
# Open Turkey - Installation Script
# Productivity blocker for Linux
#
# Automates building and installing Open Turkey.
# Must be run as root (or through sudo).
# =============================================================================

set -euo pipefail

# --- Make sure the script is running as root ---
# Open Turkey needs root privileges to:
#   - copy the binary into /usr/local/bin
#   - install the systemd service
#   - create the database directory
if [ "$(id -u)" -ne 0 ]; then
    echo "Error: this script must be run as root."
    echo "Usage: sudo ./install.sh"
    exit 1
fi

# --- Move into the project directory ---
# Ensures the make commands find the Makefile
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

# --- Build the binary ---
echo "==> Step 1/2: Building Open Turkey..."
make build

# --- Install the binary, the service and configure systemd ---
echo "==> Step 2/2: Installing Open Turkey..."
make install

# --- Success message with usage instructions ---
echo ""
echo "============================================="
echo "  Open Turkey installed successfully!"
echo "============================================="
echo ""
echo "Useful commands:"
echo "  open-turkey block create <block>                     - Create a block"
echo "  open-turkey block add-site <block> <domains...>      - Add sites to a block"
echo "  open-turkey block remove-site <block> <domains...>   - Remove sites from a block"
echo "  open-turkey start <block>                            - Activate a block"
echo "  open-turkey stop <block>                             - Deactivate a block (if not locked)"
echo "  open-turkey status                                   - Show the status of every block"
echo ""
echo "Service management:"
echo "  systemctl status open-turkey   - Service status"
echo "  systemctl restart open-turkey  - Restart the service"
echo "  journalctl -u open-turkey -f   - Follow the logs in real time"
echo ""
