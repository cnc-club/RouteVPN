Unicode true
RequestExecutionLevel user
ManifestSupportedOS all
SetCompressor /SOLID lzma
!include "MUI2.nsh"
!include "WinVer.nsh"
!include "x64.nsh"

!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\RouteVPN"
!define RUN_KEY "Software\Microsoft\Windows\CurrentVersion\Run"
!define WEBVIEW_KEY "Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"
Name "RouteVPN"
OutFile "${OUTPUT}"
InstallDir "$LOCALAPPDATA\Programs\RouteVPN"
VIProductVersion "${FILEVERSION}"
VIAddVersionKey "ProductName" "RouteVPN"
VIAddVersionKey "CompanyName" "cnc-club"
VIAddVersionKey "FileDescription" "Установка RouteVPN"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "RouteVPN contributors, GPL-3.0-or-later"

!define MUI_ICON "${ICON}"
!define MUI_UNICON "${ICON}"
!define MUI_WELCOMEFINISHPAGE_BITMAP "${BANNER}"
!define MUI_WELCOMEPAGE_TITLE "Установка RouteVPN ${VERSION}"
!define MUI_WELCOMEPAGE_TEXT "RouteVPN будет установлен для текущего пользователя. Ярлык появится в меню «Пуск».$\r$\n$\r$\nПрофили и список исключений сохранятся при обновлении и удалении приложения."
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_RUN "$INSTDIR\RouteVPN.exe"
!define MUI_FINISHPAGE_RUN_NOTCHECKED
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "Russian"

; Same per-session mutex as cmd/desktop/window_windows.go. Never stop a live tunnel.
!macro CheckClosed
  System::Call 'kernel32::OpenMutexW(i 0x00100000, i 0, w "Local\RouteVPN.Instance") p.r0'
  ${If} $0 != 0
    System::Call 'kernel32::CloseHandle(p r0)'
    MessageBox MB_OK|MB_ICONEXCLAMATION "Сначала закройте RouteVPN и повторите попытку." /SD IDOK
    Abort
  ${EndIf}
!macroend

Function .onInit
  ${IfNot} ${AtLeastWin10}
  ${OrIfNot} ${IsNativeAMD64}
    MessageBox MB_OK|MB_ICONSTOP "Для этой сборки нужна Windows 10 или 11 x64." /SD IDOK
    Abort
  ${EndIf}
  !insertmacro CheckClosed
  ; Check Evergreen per-machine and per-user installations before offering a link.
  SetRegView 32
  ReadRegStr $0 HKLM "${WEBVIEW_KEY}" "pv"
  ${If} $0 == ""
  ${OrIf} $0 == "0.0.0.0"
    ReadRegStr $0 HKCU "${WEBVIEW_KEY}" "pv"
    ${If} $0 == ""
    ${OrIf} $0 == "0.0.0.0"
      MessageBox MB_YESNO|MB_ICONQUESTION "Для запуска RouteVPN нужен Microsoft Edge WebView2 Runtime. Открыть страницу загрузки Microsoft?" /SD IDNO IDNO skip
      ExecShell "open" "https://developer.microsoft.com/microsoft-edge/webview2/#download"
      skip:
    ${EndIf}
  ${EndIf}
FunctionEnd

Section "RouteVPN"
  !insertmacro CheckClosed
  SetRegView 64
  SetOutPath "$INSTDIR"
  File "${INPUT}/RouteVPN.exe"
  File "${INPUT}/route-agent.exe"
  File "${INPUT}/sing-box.exe"
  File "${INPUT}/libcronet.dll"
  File "${INPUT}/LICENSE"
  File "${INPUT}/NOTICES.txt"
  File "${INPUT}/README.txt"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortcut "$SMPROGRAMS\RouteVPN.lnk" "$INSTDIR\RouteVPN.exe"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "RouteVPN"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\RouteVPN.exe"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKCU "${UNINSTALL_KEY}" "URLInfoAbout" "https://github.com/cnc-club/RouteVPN"
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
SectionEnd

Section "Uninstall"
  !insertmacro CheckClosed
  SetRegView 64
  IfFileExists "$INSTDIR\RouteVPN.exe" 0 module_removed
  ClearErrors
  ExecWait '"$INSTDIR\RouteVPN.exe" --uninstall-windows-service' $1
  IfErrors module_failed
  StrCmp $1 0 module_removed
  module_failed:
    MessageBox MB_OK|MB_ICONEXCLAMATION "Не удалось удалить сетевую службу. Откройте RouteVPN, отключите VPN и удалите службу через меню «Служба»." /SD IDOK
    SetErrorLevel 1
    Abort
  module_removed:
  ReadRegStr $0 HKCU "${RUN_KEY}" "RouteVPN"
  ${If} $0 == '"$INSTDIR\RouteVPN.exe"'
    DeleteRegValue HKCU "${RUN_KEY}" "RouteVPN"
  ${EndIf}
  Delete "$SMPROGRAMS\RouteVPN.lnk"
  Delete "$INSTDIR\RouteVPN.exe"
  Delete "$INSTDIR\route-agent.exe"
  Delete "$INSTDIR\sing-box.exe"
  Delete "$INSTDIR\libcronet.dll"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\NOTICES.txt"
  Delete "$INSTDIR\README.txt"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  DeleteRegKey HKCU "${UNINSTALL_KEY}"
SectionEnd
