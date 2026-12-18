; CodewayMCP Windows Installer
; Inno Setup Script
; 
; Requires Inno Setup 6.x: https://jrsoftware.org/isinfo.php
; Compile with: ISCC.exe codeway-mcp.iss

#define MyAppName "CodewayMCP"
; Version can be overridden from the command line: ISCC /DMyAppVersion=1.2.3 codeway-mcp.iss
#ifndef MyAppVersion
  #define MyAppVersion "0.1.0"
#endif
#define MyAppPublisher "naskighi"
#define MyAppURL "https://github.com/naskighi/codeway-mcp"
; GUI (tray, no console) used by shortcuts/autostart
#define MyAppExeName "codeway-mcp-desktop.exe"
; CLI (console) for terminal use
#define MyCliExeName "codeway-mcp.exe"

[Setup]
; NOTE: AppId uniquely identifies this application. Do not use the same AppId in installers for other applications.
AppId={{B4E9C210-7D3A-4F8B-9C1E-6A2D5F8E3B41}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppVerName={#MyAppName} {#MyAppVersion}
AppPublisher={#MyAppPublisher}
AppPublisherURL={#MyAppURL}
AppSupportURL={#MyAppURL}/issues
AppUpdatesURL={#MyAppURL}/releases
DefaultDirName={autopf}\{#MyAppName}
DefaultGroupName={#MyAppName}
AllowNoIcons=yes
; Output settings
OutputDir=..\dist
OutputBaseFilename=codeway-mcp-{#MyAppVersion}-setup
; Compression
Compression=lzma2/ultra64
SolidCompression=yes
LZMANumBlockThreads=4
; UI settings
WizardStyle=modern
DisableWelcomePage=no
; Privileges - install for current user by default (no admin required)
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog
; Architecture
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
; Uninstall info
UninstallDisplayIcon={app}\{#MyAppExeName}
UninstallDisplayName={#MyAppName}

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"
Name: "portuguese"; MessagesFile: "compiler:Languages\Portuguese.isl"
Name: "brazilianportuguese"; MessagesFile: "compiler:Languages\BrazilianPortuguese.isl"

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked
Name: "autostart"; Description: "Start {#MyAppName} when Windows starts"; GroupDescription: "Startup:"; Flags: checkedonce

[Files]
; Desktop (GUI) and CLI executables
Source: "..\bin\codeway-mcp-desktop.exe"; DestDir: "{app}"; DestName: "{#MyAppExeName}"; Flags: ignoreversion
Source: "..\bin\codeway-mcp.exe"; DestDir: "{app}"; DestName: "{#MyCliExeName}"; Flags: ignoreversion
; If you have additional files (icons, docs), add them here:
; Source: "..\assets\icon.ico"; DestDir: "{app}"; Flags: ignoreversion
; Source: "..\README.md"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{group}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"
Name: "{group}\{#MyAppName} (No Browser)"; Filename: "{app}\{#MyAppExeName}"; Parameters: "desktop --no-open"
Name: "{group}\{cm:UninstallProgram,{#MyAppName}}"; Filename: "{uninstallexe}"
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; Tasks: desktopicon

[Registry]
; Autostart entry - only if task selected
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: string; ValueName: "{#MyAppName}"; ValueData: """{app}\{#MyAppExeName}"" desktop --no-open"; Flags: uninsdeletevalue; Tasks: autostart

[Run]
; Option to launch after install
Filename: "{app}\{#MyAppExeName}"; Description: "{cm:LaunchProgram,{#StringChange(MyAppName, '&', '&&')}}"; Flags: nowait postinstall skipifsilent

[UninstallRun]
; Clean shutdown before uninstall (optional - graceful stop)
Filename: "{sys}\taskkill.exe"; Parameters: "/F /IM {#MyAppExeName}"; Flags: runhidden; RunOnceId: "StopDesktop"

[Code]
// Custom code for additional logic during install/uninstall

function InitializeSetup(): Boolean;
begin
  Result := True;
  // Add any pre-install checks here
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep = ssPostInstall then
  begin
    // Post-install actions
    // For example, create default config directory
    ForceDirectories(ExpandConstant('{userappdata}\codeway-mcp'));
  end;
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usUninstall then
  begin
    // Pre-uninstall cleanup
    // Note: Config directory is preserved by default for user data
  end;
end;
