//go:build windows

package desktop

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

const autoStartKey = `Software\Microsoft\Windows\CurrentVersion\Run`
const autoStartValueName = "codeway-mcp"

// SetAutoStart enables or disables auto-start on Windows login by writing to HKCU\...\Run.
func SetAutoStart(enable bool) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, autoStartKey, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()

	if enable {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		exe, _ = filepath.Abs(exe)
		// Start in desktop mode minimized to tray
		return key.SetStringValue(autoStartValueName, `"`+exe+`" desktop --no-open`)
	}

	// Disable: delete the value (ignore error if not found)
	_ = key.DeleteValue(autoStartValueName)
	return nil
}

// IsAutoStartEnabled checks if auto-start is currently enabled.
func IsAutoStartEnabled() bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, autoStartKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	_, _, err = key.GetStringValue(autoStartValueName)
	return err == nil
}
