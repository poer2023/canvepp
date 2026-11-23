Unicode true
!include "MUI2.nsh"
!include "x64.nsh"
!define APP "Canvepp Native.exe"
!define UNINSTALL "Software\Microsoft\Windows\CurrentVersion\Uninstall\app.canvepp.native"
!define PROTOCOL "Software\Classes\canvepp"
!define APPID "Software\Classes\AppUserModelId\app.canvepp.native"

Name "Canvepp"
OutFile "${OUTPUT}"
InstallDir "$LOCALAPPDATA\Programs\Canvepp"
InstallDirRegKey HKCU "${UNINSTALL}" "InstallLocation"
RequestExecutionLevel user
SetCompressor /SOLID lzma
ManifestDPIAware true

!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "SimpChinese"

Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_OK|MB_ICONSTOP "Canvepp 需要 64 位 Windows。" /SD IDOK
    SetErrorLevel 1
    Quit
  ${EndIf}
FunctionEnd

Section
  SetOutPath "$INSTDIR"
  IfFileExists "$INSTDIR\${APP}" 0 copy_files
  ClearErrors
  Rename "$INSTDIR\${APP}" "$INSTDIR\Canvepp.rollback"
  IfErrors busy

  copy_files:
  ClearErrors
  File /r "${PAYLOAD}/*"
  IfErrors failed
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  WriteRegStr HKCU "${UNINSTALL}" "DisplayName" "Canvepp"
  WriteRegStr HKCU "${UNINSTALL}" "DisplayVersion" "${CANVEPP_VERSION}"
  WriteRegStr HKCU "${UNINSTALL}" "DisplayIcon" "$INSTDIR\${APP}"
  WriteRegStr HKCU "${UNINSTALL}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKCU "${UNINSTALL}" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
  WriteRegDWORD HKCU "${UNINSTALL}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL}" "NoRepair" 1
  WriteRegStr HKCU "${PROTOCOL}" "" "URL:Canvepp"
  WriteRegStr HKCU "${PROTOCOL}" "URL Protocol" ""
  WriteRegStr HKCU "${PROTOCOL}\shell\open\command" "" '"$INSTDIR\${APP}" "%1"'
  WriteRegStr HKCU "${APPID}" "DisplayName" "Canvepp"
  CreateShortCut "$SMPROGRAMS\Canvepp.lnk" "$INSTDIR\${APP}"
  ExecWait '"$INSTDIR\${APP}" --nsgo-register-toast="$SMPROGRAMS\Canvepp.lnk"'
  Delete "$INSTDIR\Canvepp.rollback"
  Goto done

  busy:
  MessageBox MB_OK|MB_ICONSTOP "请先从托盘退出 Canvepp，然后重新安装。" /SD IDOK
  SetErrorLevel 2
  Abort

  failed:
  IfFileExists "$INSTDIR\Canvepp.rollback" 0 +3
  Delete "$INSTDIR\${APP}"
  Rename "$INSTDIR\Canvepp.rollback" "$INSTDIR\${APP}"
  SetErrorLevel 3
  Abort

  done:
SectionEnd

Section "Uninstall"
  ExecWait '"$INSTDIR\${APP}" --nsgo-unregister-toast'
  ClearErrors
  Delete "$INSTDIR\${APP}"
  IfErrors busy
  Delete "$SMPROGRAMS\Canvepp.lnk"
  Delete "$DESKTOP\Canvepp.lnk"
  DeleteRegKey HKCU "${UNINSTALL}"
  DeleteRegKey HKCU "${PROTOCOL}"
  DeleteRegKey HKCU "Software\Classes\canvepp-result"
  DeleteRegKey HKCU "${APPID}"
  RMDir /r "$INSTDIR\runtime"
  RMDir /r "$INSTDIR\Licenses"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  Goto done

  busy:
  MessageBox MB_OK|MB_ICONSTOP "请先从托盘退出 Canvepp，然后重新卸载。" /SD IDOK
  SetErrorLevel 2
  Abort

  done:
SectionEnd
