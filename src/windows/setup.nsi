Unicode true
RequestExecutionLevel user
ManifestDPIAware true
SetCompressor /SOLID lzma
SetCompressorDictSize 32
CRCCheck force
!include "MUI2.nsh"
!include "x64.nsh"
!define APP "轻同步 LumaSync"
!define VERSION "0.3.1"
!define REMOVEKEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\LumaSync"
Name "${APP}"
OutFile "LumaSync-Windows-x64-Setup.exe"
InstallDir "$LOCALAPPDATA\Programs\LumaSync"
BrandingText "LumaSync    ${VERSION}"
VIProductVersion "${VERSION}.0"
VIAddVersionKey /LANG=2052 ProductName "${APP}"
VIAddVersionKey /LANG=2052 FileDescription "轻同步安装程序"
VIAddVersionKey /LANG=2052 FileVersion "${VERSION}"
VIAddVersionKey /LANG=2052 ProductVersion "${VERSION}"
VIAddVersionKey /LANG=2052 LegalCopyright "LumaSync"
!define MUI_ICON "icon.ico"
!define MUI_UNICON "icon.ico"
!define MUI_WELCOMEPAGE_TITLE "安装轻同步 ${VERSION}"
!define MUI_WELCOMEPAGE_TEXT "在电脑和手机之间同步文件。安装后，只要打开轻同步，就可以添加设备并选择文件夹。$\r$\n$\r$\n本次安装仅面向当前 Windows 用户。桌面和开始菜单会添加轻同步快捷方式。$\r$\n$\r$\n关闭窗口后，轻同步会留在系统托盘。右键单击托盘图标，可以设置登录启动或退出程序。"
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_TITLE "轻同步已安装"
!define MUI_FINISHPAGE_TEXT "升级后会保留已有设备和文件夹。配对新设备时，请将双方都更新到 ${VERSION}，再扫码或复制配对 ID。"
!define MUI_FINISHPAGE_RUN "$INSTDIR\LumaSync.exe"
!define MUI_FINISHPAGE_RUN_TEXT "打开轻同步"
!insertmacro MUI_PAGE_FINISH
!define MUI_UNCONFIRMPAGE_TEXT_TOP "卸载将移除轻同步程序和快捷方式，并保留同步文件、设备身份及本机设置。"
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "SimpChinese"

!macro checkApp
  SetShellVarContext current
  SetRegView 64
  check:
    FindWindow $0 "LumaSync.Desktop.v1"
    StrCmp $0 0 ready
    MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "轻同步正在运行。请右键单击任务栏托盘中的轻同步图标，选择「退出并停止同步」，然后重试。" /SD IDCANCEL IDRETRY check
    Abort
  ready:
!macroend

Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_OK|MB_ICONSTOP "需要 64 位 Windows 10 或 Windows 11。" /SD IDOK
    Abort
  ${EndIf}
  !insertmacro checkApp
FunctionEnd
Function un.onInit
  !insertmacro checkApp
FunctionEnd

Section "安装轻同步"
  SetOutPath "$INSTDIR"
  File "LumaSync.exe"
  File "bridge.exe"
  File "syncthing.exe"
  File "Notices.txt"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortCut "$DESKTOP\${APP}.lnk" "$INSTDIR\LumaSync.exe"
  CreateShortCut "$SMPROGRAMS\${APP}.lnk" "$INSTDIR\LumaSync.exe"
  WriteRegStr HKCU "${REMOVEKEY}" "DisplayName" "${APP}"
  WriteRegStr HKCU "${REMOVEKEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${REMOVEKEY}" "DisplayIcon" "$INSTDIR\LumaSync.exe"
  WriteRegStr HKCU "${REMOVEKEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${REMOVEKEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegDWORD HKCU "${REMOVEKEY}" "NoModify" 1
  WriteRegDWORD HKCU "${REMOVEKEY}" "NoRepair" 1
SectionEnd

Section "Uninstall"
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "LumaSync"
  DeleteRegKey HKCU "${REMOVEKEY}"
  Delete "$DESKTOP\${APP}.lnk"
  Delete "$SMPROGRAMS\${APP}.lnk"
  Delete "$INSTDIR\LumaSync.exe"
  Delete "$INSTDIR\bridge.exe"
  Delete "$INSTDIR\syncthing.exe"
  Delete "$INSTDIR\Notices.txt"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
SectionEnd
