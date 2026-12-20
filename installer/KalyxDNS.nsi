; KalyxDNS Windows installer (NSIS 3.x, Unicode).
; Compile from the installer directory, for example:
;   makensis /V2 KalyxDNS.nsi

Unicode True
SetCompressor /SOLID lzma

!define APP_NAME "KalyxDNS"
!ifndef VERSION
  !define VERSION "1.0.0"
!endif
!ifndef VERSION_NUMERIC
  !define VERSION_NUMERIC "1.0.0.0"
!endif
!define PUBLISHER "AxonFlix"
!define PROJECT_URL "https://github.com/AxonFlix/KalyxDNS"

!define APP_EXE "KalyxDNS.exe"
!define UNINSTALLER "Uninstall.exe"
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\${APP_NAME}"

!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "x64.nsh"

!define MUI_ICON "..\assets\logo.ico"
!define MUI_UNICON "..\assets\logo.ico"
!define MUI_ABORTWARNING
!define MUI_FINISHPAGE_RUN "$INSTDIR\${APP_EXE}"
!define MUI_FINISHPAGE_RUN_NOTCHECKED
!define MUI_FINISHPAGE_RUN_TEXT "KalyxDNS'yi şimdi çalıştır"
!define MUI_WELCOMEPAGE_TITLE "KalyxDNS ${VERSION} kurulumu"
!define MUI_WELCOMEPAGE_TEXT "Bu sihirbaz KalyxDNS'yi bilgisayarınıza kurar.$\r$\n$\r$\nKalyxDNS, Windows için yerel DNS proxy ve kontrol panelidir. Kurulumdan sonra bir DoH, DoT veya UDP sunucusu ekleyip sistem DNS yönlendirmesini etkinleştirebilirsiniz.$\r$\n$\r$\nDevam etmek için İleri'ye tıklayın."

Name "${APP_NAME} ${VERSION}"
OutFile "..\dist\${APP_NAME}-Setup-${VERSION}.exe"
InstallDir "$PROGRAMFILES64\${APP_NAME}"
InstallDirRegKey HKLM "Software\${APP_NAME}" "InstallDir"
RequestExecutionLevel admin
BrandingText "${APP_NAME} ${VERSION}"
ShowInstDetails show
ShowUninstDetails show

VIProductVersion "${VERSION_NUMERIC}"
VIAddVersionKey "ProductName" "${APP_NAME}"
VIAddVersionKey "CompanyName" "${PUBLISHER}"
VIAddVersionKey "FileDescription" "${APP_NAME} kurulumu"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "MIT License"
VIAddVersionKey "Comments" "${PROJECT_URL}"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_LICENSE "..\LICENSE"
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "Turkish"

; Return 0 in $0 when a process with the requested image name is running.
Function IsKalyxDNSRunning
  nsExec::ExecToStack '"$SYSDIR\cmd.exe" /C tasklist /FI "IMAGENAME eq ${APP_EXE}" /NH | findstr /I "${APP_EXE}"'
  Pop $0
  Pop $1
FunctionEnd

Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_ICONSTOP|MB_OK "KalyxDNS yalnızca 64 bit Windows 10/11 üzerinde çalışır."
    Abort
  ${EndIf}
  SetRegView 64
  Call IsKalyxDNSRunning
  ${If} $0 == 0
    ${IfNot} ${Silent}
      MessageBox MB_ICONSTOP|MB_OK "KalyxDNS şu anda çalışıyor. Kurulumdan önce sistem tepsisindeki Çıkış (DNS Geri Yükle) seçeneğiyle uygulamayı kapatın."
    ${EndIf}
    Abort
  ${EndIf}
  SetShellVarContext all
FunctionEnd

Function un.IsKalyxDNSRunning
  nsExec::ExecToStack '"$SYSDIR\cmd.exe" /C tasklist /FI "IMAGENAME eq ${APP_EXE}" /NH | findstr /I "${APP_EXE}"'
  Pop $0
  Pop $1
FunctionEnd

Function un.onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_ICONSTOP|MB_OK "KalyxDNS yalnızca 64 bit Windows 10/11 üzerinde çalışır."
    Abort
  ${EndIf}
  SetRegView 64
  Call un.IsKalyxDNSRunning
  ${If} $0 == 0
    ${IfNot} ${Silent}
      MessageBox MB_ICONSTOP|MB_OK "KalyxDNS şu anda çalışıyor. Kaldırmadan önce sistem tepsisindeki Çıkış (DNS Geri Yükle) seçeneğiyle uygulamayı kapatın."
    ${EndIf}
    Abort
  ${EndIf}
  SetShellVarContext all
FunctionEnd

Section "KalyxDNS uygulaması" SecCore
  SectionIn RO

  SetOutPath "$INSTDIR"
  SetOverwrite on
  File "..\${APP_EXE}"
  File "..\LICENSE"

  ; A previous portable launch may have created a per-user shortcut. The common
  ; shortcut installed below becomes the single Start Menu entry.
  Delete "$APPDATA\Microsoft\Windows\Start Menu\Programs\${APP_NAME}.lnk"
  CreateShortcut "$SMPROGRAMS\${APP_NAME}.lnk" "$INSTDIR\${APP_EXE}" "" "$INSTDIR\${APP_EXE}" 0

  WriteUninstaller "$INSTDIR\${UNINSTALLER}"

  WriteRegStr HKLM "Software\${APP_NAME}" "InstallDir" "$INSTDIR"
  WriteRegStr HKLM "Software\${APP_NAME}" "Version" "${VERSION}"

  WriteRegStr HKLM "${UNINSTALL_KEY}" "DisplayName" "${APP_NAME}"
  WriteRegStr HKLM "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKLM "${UNINSTALL_KEY}" "Publisher" "${PUBLISHER}"
  WriteRegStr HKLM "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\${APP_EXE}"
  WriteRegStr HKLM "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKLM "${UNINSTALL_KEY}" "UninstallString" "$\"$INSTDIR\${UNINSTALLER}$\""
  WriteRegStr HKLM "${UNINSTALL_KEY}" "QuietUninstallString" "$\"$INSTDIR\${UNINSTALLER}$\" /S"
  WriteRegStr HKLM "${UNINSTALL_KEY}" "URLInfoAbout" "${PROJECT_URL}"
  WriteRegStr HKLM "${UNINSTALL_KEY}" "HelpLink" "${PROJECT_URL}#readme"
  WriteRegDWORD HKLM "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKLM "${UNINSTALL_KEY}" "NoRepair" 1
SectionEnd

Section /o "Masaüstü kısayolu" SecDesktop
  CreateShortcut "$DESKTOP\${APP_NAME}.lnk" "$INSTDIR\${APP_EXE}" "" "$INSTDIR\${APP_EXE}" 0
SectionEnd

!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${SecCore} "KalyxDNS uygulaması ve Başlat Menüsü kısayolu (gerekli)."
  !insertmacro MUI_DESCRIPTION_TEXT ${SecDesktop} "Masaüstüne KalyxDNS kısayolu ekler."
!insertmacro MUI_FUNCTION_DESCRIPTION_END

Section "Uninstall"
  ; Remove the per-user logon task that the application may have created. This
  ; is best-effort; missing tasks are harmless.
  nsExec::ExecToLog '"$SYSDIR\schtasks.exe" /Delete /TN "${APP_NAME}" /F'

  Delete "$INSTDIR\${APP_EXE}"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\${UNINSTALLER}"
  RMDir "$INSTDIR"

  Delete "$SMPROGRAMS\${APP_NAME}.lnk"
  Delete "$DESKTOP\${APP_NAME}.lnk"
  Delete "$APPDATA\Microsoft\Windows\Start Menu\Programs\${APP_NAME}.lnk"

  DeleteRegKey HKLM "${UNINSTALL_KEY}"
  DeleteRegKey HKLM "Software\${APP_NAME}"
SectionEnd
