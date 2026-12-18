package desktop

import _ "embed"

// iconBytes is the system tray icon in ICO format (required by systray on Windows).
// Source: assets/icon.png converted to a multi-size .ico (16..256 px).
//
//go:embed icon.ico
var iconBytes []byte
