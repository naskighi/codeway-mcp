# Manager-MCP Installers

This directory contains installation scripts and configurations for Manager-MCP.

## Quick Install (Download from Releases)

The easiest way to install is to download pre-built installers from the [GitHub Releases](https://github.com/naskighi/codeway-mcp/releases) page.

## Windows Installation

### Option 1: Windows Installer (Recommended)
Download `codeway-mcp-X.X.X-setup.exe` from Releases and run it. The installer:
- Installs to `%ProgramFiles%\CodewayMCP` (or user's choice)
- Optionally creates desktop shortcut
- Optionally configures autostart on login
- Adds Start Menu entries

### Option 2: Portable (No Install)
1. Download from Releases:
   - `codeway-mcp-desktop-windows-amd64.exe` (GUI: tray + window, no console). Rename to `codeway-mcp-desktop.exe`.
   - `codeway-mcp-windows-amd64.exe` (CLI for the terminal). Rename to `codeway-mcp.exe`.
2. Place them anywhere you like
3. Double-click `codeway-mcp-desktop.exe` to start

#### Manual Autostart (Portable)
To enable autostart manually, add a registry entry:
```powershell
# PowerShell (run as your user)
$exe = "C:\path\to\codeway-mcp-desktop.exe"
Set-ItemProperty -Path "HKCU:\Software\Microsoft\Windows\CurrentVersion\Run" `
    -Name "CodewayMCP" -Value "`"$exe`" desktop --no-open"
```

Or use the built-in command:
```powershell
# Enable autostart
codeway-mcp.exe desktop --autostart enable

# Disable autostart  
codeway-mcp.exe desktop --autostart disable
```

## Linux Installation

### Option 1: Install Script (Recommended)
```bash
# Download and run the installer
curl -fsSL https://github.com/naskighi/codeway-mcp/releases/latest/download/install-linux.sh | bash

# Or clone the repo and run locally
git clone https://github.com/naskighi/codeway-mcp.git
cd codeway-mcp
./installer/install-linux.sh
```

The script:
- Installs binary to `/usr/local/bin/codeway-mcp`
- Configures autostart via `~/.config/autostart/codeway-mcp.desktop`
- Creates config directory at `~/.config/codeway-mcp`

### Options
```bash
# Install without autostart
./install-linux.sh --no-autostart

# Install to custom directory
./install-linux.sh --install-dir ~/bin

# Uninstall
./install-linux.sh --uninstall
```

### Option 2: Manual Install
```bash
# Download binary
curl -LO https://github.com/naskighi/codeway-mcp/releases/latest/download/codeway-mcp-linux-amd64

# Install
sudo mv codeway-mcp-linux-amd64 /usr/local/bin/codeway-mcp
sudo chmod +x /usr/local/bin/codeway-mcp

# Run
codeway-mcp desktop
```

#### Manual Autostart (Desktop Entry)
Create `~/.config/autostart/codeway-mcp.desktop`:
```ini
[Desktop Entry]
Type=Application
Name=CodewayMCP
Exec=/usr/local/bin/codeway-mcp desktop --no-open
Terminal=false
X-GNOME-Autostart-enabled=true
```

## Building Installers from Source

### Prerequisites
- Go 1.21+
- Node.js 18+ (for frontend)
- Inno Setup 6+ (Windows installer only)

### Build Steps

```bash
# 1. Build frontend
cd web && npm install && npm run build && cd ..

# 2. Build binaries
# Windows CLI (console)
go build -o bin/codeway-mcp.exe ./cmd/codeway-mcp
# Windows Desktop (GUI, no console)
go build -ldflags "-H windowsgui" -o bin/codeway-mcp-desktop.exe ./cmd/codeway-mcp-desktop

# Linux (cross-compile from Windows)
$env:GOOS="linux"; $env:GOARCH="amd64"; $env:CGO_ENABLED="0"
go build -o bin/codeway-mcp-linux-amd64 ./cmd/codeway-mcp

# Linux (native)
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o bin/codeway-mcp-linux-amd64 ./cmd/codeway-mcp
```

### Create Windows Installer
Requires [Inno Setup](https://jrsoftware.org/isinfo.php) installed.

```powershell
# From repo root
& "C:\Program Files (x86)\Inno Setup 6\ISCC.exe" installer\codeway-mcp.iss
# Output: dist\codeway-mcp-X.X.X-setup.exe
```

## Configuration

Manager-MCP stores configuration in:
- **Windows:** `%APPDATA%\codeway-mcp\`
- **Linux:** `~/.config/codeway-mcp/`

## Uninstall

### Windows
- Use "Add/Remove Programs" in Windows Settings, or
- Run the uninstaller from Start Menu

### Linux
```bash
./install-linux.sh --uninstall
```

## Troubleshooting

### Windows: Autostart not working
1. Check Task Manager > Startup tab for "CodewayMCP"
2. Verify registry entry exists:
   ```powershell
   Get-ItemProperty "HKCU:\Software\Microsoft\Windows\CurrentVersion\Run" | Select-Object "CodewayMCP"
   ```

### Linux: Autostart not working
1. Check if `.desktop` file exists: `ls ~/.config/autostart/codeway-mcp.desktop`
2. Verify file permissions: `chmod +x ~/.config/autostart/codeway-mcp.desktop`
3. Some DEs require logout/login to pick up new autostart entries

### Port already in use
Manager-MCP uses ports 9800 (gateway) and 9801 (admin) by default. If these are in use:
```bash
codeway-mcp desktop --port 9900 --admin-port 9901
```
