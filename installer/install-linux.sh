#!/bin/bash
#
# Manager-MCP Linux Installer
# Installs the MCP Gateway Manager and configures autostart
#

set -e

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

# Default values
INSTALL_DIR="/usr/local/bin"
AUTOSTART_DIR="$HOME/.config/autostart"
BINARY_NAME="codeway-mcp"
APP_NAME="CodewayMCP"

# Parse arguments
SKIP_AUTOSTART=false
UNINSTALL=false

while [[ $# -gt 0 ]]; do
    case $1 in
        --no-autostart)
            SKIP_AUTOSTART=true
            shift
            ;;
        --uninstall)
            UNINSTALL=true
            shift
            ;;
        --install-dir)
            INSTALL_DIR="$2"
            shift 2
            ;;
        -h|--help)
            echo "Manager-MCP Linux Installer"
            echo ""
            echo "Usage: $0 [OPTIONS]"
            echo ""
            echo "Options:"
            echo "  --no-autostart    Skip autostart configuration"
            echo "  --uninstall       Remove Manager-MCP from system"
            echo "  --install-dir DIR Install to custom directory (default: /usr/local/bin)"
            echo "  -h, --help        Show this help message"
            exit 0
            ;;
        *)
            echo -e "${RED}Unknown option: $1${NC}"
            exit 1
            ;;
    esac
done

# Uninstall function
uninstall() {
    echo -e "${YELLOW}Uninstalling Manager-MCP...${NC}"
    
    # Remove binary
    if [ -f "$INSTALL_DIR/$BINARY_NAME" ]; then
        sudo rm -f "$INSTALL_DIR/$BINARY_NAME"
        echo -e "${GREEN}✓ Removed binary from $INSTALL_DIR${NC}"
    fi
    
    # Remove autostart entry
    if [ -f "$AUTOSTART_DIR/$BINARY_NAME.desktop" ]; then
        rm -f "$AUTOSTART_DIR/$BINARY_NAME.desktop"
        echo -e "${GREEN}✓ Removed autostart entry${NC}"
    fi
    
    # Remove config directory (ask first)
    CONFIG_DIR="$HOME/.config/codeway-mcp"
    if [ -d "$CONFIG_DIR" ]; then
        read -p "Remove configuration directory ($CONFIG_DIR)? [y/N] " -n 1 -r
        echo
        if [[ $REPLY =~ ^[Yy]$ ]]; then
            rm -rf "$CONFIG_DIR"
            echo -e "${GREEN}✓ Removed configuration directory${NC}"
        fi
    fi
    
    echo -e "${GREEN}Manager-MCP uninstalled successfully!${NC}"
    exit 0
}

# Run uninstall if requested
if [ "$UNINSTALL" = true ]; then
    uninstall
fi

echo -e "${GREEN}╔════════════════════════════════════════╗${NC}"
echo -e "${GREEN}║     Manager-MCP Linux Installer        ║${NC}"
echo -e "${GREEN}╚════════════════════════════════════════╝${NC}"
echo ""

# Find the binary
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BINARY_PATH=""

ARCH="$(uname -m)"
case "$ARCH" in
    x86_64|amd64) ARCH_SUFFIX="amd64" ;;
    aarch64|arm64) ARCH_SUFFIX="arm64" ;;
    *) ARCH_SUFFIX="$ARCH" ;;
esac
BIN_ASSET="codeway-mcp-linux-${ARCH_SUFFIX}"

# Check common locations
for path in \
    "$SCRIPT_DIR/../bin/$BIN_ASSET" \
    "$SCRIPT_DIR/$BIN_ASSET" \
    "$SCRIPT_DIR/../$BIN_ASSET" \
    "./$BIN_ASSET" \
    "./bin/$BIN_ASSET"
do
    if [ -f "$path" ]; then
        BINARY_PATH="$(realpath "$path")"
        break
    fi
done

if [ -z "$BINARY_PATH" ]; then
    echo -e "${RED}Error: Could not find $BIN_ASSET binary${NC}"
    echo "Please run this script from the repository root or installer directory"
    exit 1
fi

echo -e "Binary found: ${GREEN}$BINARY_PATH${NC}"
echo -e "Install directory: ${GREEN}$INSTALL_DIR${NC}"
echo ""

# Check if running with sudo for /usr/local/bin
if [ "$INSTALL_DIR" = "/usr/local/bin" ] && [ "$EUID" -ne 0 ]; then
    echo -e "${YELLOW}Installing to $INSTALL_DIR requires sudo privileges${NC}"
    SUDO_CMD="sudo"
else
    SUDO_CMD=""
fi

# Install binary
echo -e "${YELLOW}Installing binary...${NC}"
$SUDO_CMD cp "$BINARY_PATH" "$INSTALL_DIR/$BINARY_NAME"
$SUDO_CMD chmod +x "$INSTALL_DIR/$BINARY_NAME"
echo -e "${GREEN}✓ Binary installed to $INSTALL_DIR/$BINARY_NAME${NC}"

# Configure autostart
if [ "$SKIP_AUTOSTART" = false ]; then
    echo ""
    echo -e "${YELLOW}Configuring autostart...${NC}"
    
    # Create autostart directory if it doesn't exist
    mkdir -p "$AUTOSTART_DIR"
    
    # Create .desktop file
    cat > "$AUTOSTART_DIR/$BINARY_NAME.desktop" << EOF
[Desktop Entry]
Type=Application
Name=$APP_NAME
Comment=MCP Gateway Manager - Manage and monitor MCP servers
Exec=$INSTALL_DIR/$BINARY_NAME desktop --no-open
Icon=network-server
Terminal=false
Categories=Development;Network;
StartupNotify=false
X-GNOME-Autostart-enabled=true
EOF
    
    echo -e "${GREEN}✓ Autostart configured at $AUTOSTART_DIR/$BINARY_NAME.desktop${NC}"
fi

# Create default config directory
CONFIG_DIR="$HOME/.config/codeway-mcp"
if [ ! -d "$CONFIG_DIR" ]; then
    mkdir -p "$CONFIG_DIR"
    echo -e "${GREEN}✓ Created config directory at $CONFIG_DIR${NC}"
fi

echo ""
echo -e "${GREEN}════════════════════════════════════════${NC}"
echo -e "${GREEN}Installation complete!${NC}"
echo ""
echo "You can now:"
echo "  • Run manually:     $BINARY_NAME desktop"
echo "  • Run with browser: $BINARY_NAME desktop --open"
if [ "$SKIP_AUTOSTART" = false ]; then
    echo "  • Auto-starts on login (disable in System Settings > Startup Applications)"
fi
echo ""
echo "Configuration: $CONFIG_DIR"
echo "Logs: journalctl --user -u codeway-mcp (if using systemd)"
echo ""
echo -e "${GREEN}Enjoy! 🚀${NC}"
