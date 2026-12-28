; The Windows installer of SRT Studio (NSIS 3), packed by tools/build-windows.sh.
; It installs, for everyone on this computer, in Program Files:
;   SRT Studio.exe (the window), srt.exe (the command line, put on PATH);
;   OpenVPN 2.7 (its core, the Interactive Service and its network drivers; no OpenVPN GUI), unless
;   the service is there already, so VPNs start without admin rights afterwards;
;   and lets the person signed in to Windows start VPNs through that service.
; It asks for admin rights once, for OpenVPN's drivers and service. Uninstalling removes the program,
; and never your data (%LOCALAPPDATA%\SRT Studio: the vault, notes, logs) or OpenVPN.

Unicode true
ManifestDPIAware true
SetCompressor /SOLID lzma
RequestExecutionLevel admin

!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "x64.nsh"
!include "WinVer.nsh"
!include "FileFunc.nsh"

!define APP "SRT Studio"
!define UNINST "Software\Microsoft\Windows\CurrentVersion\Uninstall\SRTStudio"
!ifndef VERSION
  !define VERSION "0.0.0"
!endif

Name "${APP}"
OutFile "${OUTFILE}"
InstallDir "$PROGRAMFILES64\${APP}"
BrandingText "${APP} ${VERSION}"

VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "${APP}"
VIAddVersionKey "FileDescription" "${APP} setup"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "CompanyName" "SRT Studio project"
VIAddVersionKey "LegalCopyright" "SRT Studio project"

!define MUI_ICON "${ICON}"
!define MUI_UNICON "${ICON}"
!define MUI_ABORTWARNING
!define MUI_WELCOMEPAGE_TITLE "Install ${APP} ${VERSION}"
!define MUI_WELCOMEPAGE_TEXT "SSH terminals and file transfer to your servers, with their VPNs.$\r$\n$\r$\nThis also installs OpenVPN 2.7 (its service and network drivers, without OpenVPN GUI), so a VPN starts without admin rights afterwards. Windows asks for admin rights once, now.$\r$\n$\r$\nYour data stays on this computer, in your own folder."
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_TEXT "${APP} is installed. Open it from the Start menu.$\r$\n$\r$\nrconnect works in a new terminal window."
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_ICONSTOP "${APP} needs 64-bit Windows 10 or 11." /SD IDOK
    Abort
  ${EndIf}
  ${IfNot} ${AtLeastWin10}
    MessageBox MB_ICONSTOP "${APP} needs Windows 10 or 11." /SD IDOK
    Abort
  ${EndIf}
  SetRegView 64
  ; an upgrade goes where the last install went, unless /D= names a folder
  ReadRegStr $0 HKLM "${UNINST}" "InstallLocation"
  ${If} $0 != ""
  ${AndIf} $INSTDIR == "$PROGRAMFILES64\${APP}"
    StrCpy $INSTDIR $0
  ${EndIf}
FunctionEnd

; ServiceDir: the folder of the program in a service's command line ($R0, quoted or up to ".exe"),
; in $R0; "" for an empty line.
Function ServiceDir
  Push $R1
  Push $R2
  ExpandEnvStrings $R0 $R0
  StrCpy $R1 $R0 1
  StrCpy $R2 0
  ${If} $R1 == '"'
    StrCpy $R0 $R0 "" 1
    ${Do}
      StrCpy $R1 $R0 1 $R2
      ${If} $R1 == '"'
      ${OrIf} $R1 == ""
        ${ExitDo}
      ${EndIf}
      IntOp $R2 $R2 + 1
    ${Loop}
    StrCpy $R0 $R0 $R2
  ${Else}
    ${Do}
      StrCpy $R1 $R0 4 $R2
      ${If} $R1 == ".exe"
        IntOp $R2 $R2 + 4
        StrCpy $R0 $R0 $R2
        ${ExitDo}
      ${EndIf}
      ${If} $R1 == ""
        ${ExitDo}
      ${EndIf}
      IntOp $R2 $R2 + 1
    ${Loop}
  ${EndIf}
  ${If} $R0 != ""
    ${GetParent} $R0 $R0
  ${EndIf}
  Pop $R2
  Pop $R1
FunctionEnd

; MoveAside: a running .exe ($R0) can't be written over but can be renamed: it is renamed to
; .old (.2.old while an older .old still runs), which goes now, or when Windows restarts.
Function MoveAside
  Push $R1
  Delete "$R0.old"
  Delete "$R0.2.old"
  StrCpy $R1 "$R0.old"
  ${If} ${FileExists} "$R1"
    StrCpy $R1 "$R0.2.old"
  ${EndIf}
  ${If} ${FileExists} "$R0"
  ${AndIfNot} ${FileExists} "$R1"
    Rename "$R0" "$R1"
    Delete /REBOOTOK "$R1"
  ${EndIf}
  Pop $R1
FunctionEnd

Section "Install"
  SetShellVarContext all
  SetOutPath "$INSTDIR"
  StrCpy $R0 "$INSTDIR\SRT Studio.exe"
  Call MoveAside
  StrCpy $R0 "$INSTDIR\srt.exe"
  Call MoveAside
  ; a copy still running goes at the next restart, or with the next upgrade: no restart is asked for it
  SetRebootFlag false
  File "/oname=SRT Studio.exe" "${BIN}\SRT Studio.exe"
  File "${BIN}\srt.exe"
  File "/oname=THIRD-PARTY.txt" "${THIRDPARTY}"

  ; OpenVPN, unless OpenVPN's own is there already: its Interactive Service, and openvpn.exe where
  ; its installer recorded it, in the service's own folder (as the app checks). Some VPN programs
  ; (Sophos Connect) install a service of their own under OpenVPN's service name: OpenVPN can't go
  ; next to it, so it isn't added, and setup says so.
  ReadRegStr $2 HKLM "SOFTWARE\OpenVPN" "exe_path"
  ReadRegStr $R0 HKLM "SYSTEM\CurrentControlSet\Services\OpenVPNServiceInteractive" "ImagePath"
  Call ServiceDir
  StrCpy $3 ""
  ${If} $2 != ""
    ${GetParent} "$2" $3
  ${EndIf}
  ; $4: the service runs from openvpn.exe's folder (or its line can't be read: the app then lets it be)
  StrCpy $4 0
  ${If} $R0 == ""
  ${OrIf} $R0 == $3
    StrCpy $4 1
  ${EndIf}
  nsExec::Exec 'sc.exe query OpenVPNServiceInteractive'
  Pop $0
  ${If} $0 == 0
  ${AndIf} $2 != ""
  ${AndIf} ${FileExists} "$2"
  ${AndIf} $4 == 1
    DetailPrint "OpenVPN is there already ($2)."
  ${ElseIf} $0 == 0
    DetailPrint "Another VPN program has a service by OpenVPN's name: OpenVPN isn't added."
    MessageBox MB_ICONINFORMATION "Another VPN program on this PC (such as Sophos Connect) uses OpenVPN's service, so OpenVPN isn't added.$\r$\n$\r$\nSSH and files work. For a server behind that VPN, connect with that program, then use the server without a route." /SD IDOK
  ${Else}
    DetailPrint "Installing OpenVPN ${OVPN_VERSION} (its service and drivers)…"
    InitPluginsDir
    File "/oname=$PLUGINSDIR\openvpn.msi" "${OVPN_MSI}"
    ExecWait 'msiexec.exe /i "$PLUGINSDIR\openvpn.msi" /qn /norestart ADDLOCAL=OpenVPN,Drivers,Drivers.TAPWindows6,Drivers.OvpnDco' $1
    ${If} $1 == 3010
      SetRebootFlag true
    ${ElseIf} $1 != 0
      MessageBox MB_ICONEXCLAMATION "OpenVPN didn't install (msiexec said $1). SSH works; VPNs need OpenVPN 2.6 or later: install it from openvpn.net, then run this setup again." /SD IDOK
    ${EndIf}
  ${EndIf}

  ; let the person signed in start VPNs through the service; srt on PATH
  nsExec::ExecToLog '"$INSTDIR\srt.exe" windows-setup install "$INSTDIR"'
  Pop $0
  ${If} $0 != 0
    DetailPrint "Some setup steps didn't finish ($0): see the lines above."
  ${EndIf}

  CreateShortcut "$SMPROGRAMS\${APP}.lnk" "$INSTDIR\SRT Studio.exe"

  WriteUninstaller "$INSTDIR\uninstall.exe"
  WriteRegStr HKLM "${UNINST}" "DisplayName" "${APP}"
  WriteRegStr HKLM "${UNINST}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKLM "${UNINST}" "Publisher" "SRT Studio project"
  WriteRegStr HKLM "${UNINST}" "DisplayIcon" '"$INSTDIR\SRT Studio.exe",0'
  WriteRegStr HKLM "${UNINST}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKLM "${UNINST}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegDWORD HKLM "${UNINST}" "NoModify" 1
  WriteRegDWORD HKLM "${UNINST}" "NoRepair" 1

  ; the window needs the WebView2 runtime (part of Windows 11, and of Windows 10 with its updates)
  ReadRegStr $0 HKLM "SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ReadRegStr $1 HKCU "Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${If} $0 == ""
  ${AndIf} $1 == ""
    MessageBox MB_ICONINFORMATION "The window needs Microsoft Edge WebView2 Runtime, which this Windows doesn't have yet. Install it from Microsoft (developer.microsoft.com/microsoft-edge/webview2), then open ${APP}." /SD IDOK
  ${EndIf}
SectionEnd

Section "Uninstall"
  SetShellVarContext all
  SetRegView 64
  nsExec::ExecToLog '"$INSTDIR\srt.exe" windows-setup uninstall "$INSTDIR"'
  Delete "$INSTDIR\SRT Studio.exe"
  Delete "$INSTDIR\srt.exe"
  ; copies an upgrade moved aside while they ran
  Delete /REBOOTOK "$INSTDIR\SRT Studio.exe.old"
  Delete /REBOOTOK "$INSTDIR\SRT Studio.exe.2.old"
  Delete /REBOOTOK "$INSTDIR\srt.exe.old"
  Delete /REBOOTOK "$INSTDIR\srt.exe.2.old"
  Delete "$INSTDIR\THIRD-PARTY.txt"
  Delete "$INSTDIR\uninstall.exe"
  RMDir /REBOOTOK "$INSTDIR"
  Delete "$SMPROGRAMS\${APP}.lnk"
  DeleteRegKey HKLM "${UNINST}"
  ; reset links (Settings) are this Windows user's: their handler goes when it is this copy
  ReadRegStr $0 HKCU "Software\Classes\srtstudio\shell\open\command" ""
  StrLen $1 '"$INSTDIR\'
  StrCpy $2 $0 $1
  StrLen $1 '$INSTDIR\'
  StrCpy $3 $0 $1
  ${If} $2 == '"$INSTDIR\'
  ${OrIf} $3 == '$INSTDIR\'
    DeleteRegKey HKCU "Software\Classes\srtstudio"
  ${EndIf}
  DetailPrint "Your data (%LOCALAPPDATA%\SRT Studio) and OpenVPN stay. Remove OpenVPN in Settings › Apps if nothing else uses it."
SectionEnd
