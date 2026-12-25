; NSIS hooks for the VNVR installer (bundle.windows.nsis.installerHooks in
; tauri.bundle.conf.json). The installer runs per-machine and elevated, as the
; installing user, so `vnvr-core service install` picks up that user's SID,
; %LOCALAPPDATA%\VNVR and Videos folder (core/cmd/vnvr-core/service_windows.go).

!macro NSIS_HOOK_PREINSTALL
  ; Upgrade (also from the in-app updater, which runs this installer with
  ; /UPDATE): stop the running service so its files can be replaced. The core
  ; stops go2rtc and vnvr-ai as it exits; `service stop` waits up to 30 s.
  IfFileExists "$INSTDIR\vnvr-core.exe" 0 +2
    nsExec::ExecToLog '"$INSTDIR\vnvr-core.exe" service stop'
  ; A core that crashed can leave its helpers running: stop the ones in this
  ; folder only, so their files are not locked.
  nsExec::ExecToLog `powershell -NoProfile -NonInteractive -Command "Get-Process go2rtc,vnvr-ai -ErrorAction SilentlyContinue | Where-Object { $$_.Path -like '$INSTDIR\*' } | Stop-Process -Force"`
  Pop $0
!macroend

!macro NSIS_HOOK_POSTINSTALL
  DetailPrint "Registering the VNVR Core service"
  nsExec::ExecToLog '"$INSTDIR\vnvr-core.exe" service install'
  Pop $0
  ${If} $0 != 0
    MessageBox MB_OK|MB_ICONEXCLAMATION "VNVR could not register its background service (code $0). Run the installer again as an administrator." /SD IDOK
  ${EndIf}
  ; Hub: other computers on the local network may find this one, pair and
  ; connect without a relay (docs/reference/hub-discovery.md). Private networks
  ; and the local subnet only. The core listens there only while it is a Hub.
  nsExec::ExecToLog 'netsh advfirewall firewall delete rule name="VNVR Hub (local network)"'
  Pop $0
  nsExec::ExecToLog 'netsh advfirewall firewall add rule name="VNVR Hub (local network)" dir=in action=allow program="$INSTDIR\vnvr-core.exe" protocol=TCP profile=private remoteip=LocalSubnet'
  Pop $0
  nsExec::ExecToLog 'netsh advfirewall firewall add rule name="VNVR Hub (local network)" dir=in action=allow program="$INSTDIR\vnvr-core.exe" protocol=UDP profile=private remoteip=LocalSubnet'
  Pop $0
!macroend

!macro NSIS_HOOK_PREUNINSTALL
  ${If} $UpdateMode = 1
    ; Replaced by a newer version: the new installer registers it again.
    nsExec::ExecToLog '"$INSTDIR\vnvr-core.exe" service stop'
  ${Else}
    ; Counted only if the owner had agreed to anonymous statistics.
    nsExec::ExecToLog '"$INSTDIR\vnvr-core.exe" uninstall-ping'
    DetailPrint "Removing the VNVR Core service"
    nsExec::ExecToLog '"$INSTDIR\vnvr-core.exe" service uninstall'
    nsExec::ExecToLog 'netsh advfirewall firewall delete rule name="VNVR Hub (local network)"'
  ${EndIf}
!macroend
