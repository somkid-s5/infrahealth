; InfraHealth Public Edition — per-user Windows 10/11 x64 installer.
; Build with: makensis /DBUILD_ROOT=dist /DAPP_VERSION=0.1.0 installer.nsi
; Signing is intentionally a release-pipeline step after NSIS output.
!include "MUI2.nsh"
!include "LogicLib.nsh"

!ifndef APP_NAME
  !define APP_NAME "InfraHealth Public Edition"
!endif
!ifndef APP_VERSION
  !define APP_VERSION "0.1.0-dev"
!endif
!ifndef APP_VERSION_NUM
  !define APP_VERSION_NUM "0.1.0.0"
!endif
!ifndef BUILD_ROOT
  !define BUILD_ROOT "dist"
!endif

Name "${APP_NAME}"
OutFile "${BUILD_ROOT}\InfraHealth-Public-${APP_VERSION}-x64-setup.exe"
InstallDir "$LOCALAPPDATA\InfraHealthPublic"
InstallDirRegKey HKCU "Software\InfraHealthPublic\Desktop" "InstallDir"
RequestExecutionLevel user
Unicode True
ManifestSupportedOS win10
BrandingText "InfraHealth Public Edition"

VIProductVersion "${APP_VERSION_NUM}"
VIAddVersionKey /LANG=1054 "ProductName" "${APP_NAME}"
VIAddVersionKey /LANG=1054 "ProductVersion" "${APP_VERSION}"
VIAddVersionKey /LANG=1054 "FileVersion" "${APP_VERSION}"
VIAddVersionKey /LANG=1054 "FileDescription" "เครื่องมือตรวจสุขภาพระบบแบบอ่านอย่างเดียว"

!define MUI_ABORTWARNING
!define MUI_ICON "${BUILD_ROOT}\infrahealth.ico"
!define MUI_UNICON "${BUILD_ROOT}\infrahealth.ico"
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "Thai"

Section "Prerequisite: WebView2 Evergreen" SEC_WEBVIEW2
  ; WebView2 is checked at launch by the native host. If the bundled
  ; bootstrapper is present, install it only when the Evergreen runtime is
  ; missing. The product code and pv value are the documented Evergreen
  ; runtime registration locations.
  ReadRegStr $0 HKCU "Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${If} $0 == ""
    StrCpy $0 "0.0.0.0"
  ${EndIf}
  ${If} $0 == "0.0.0.0"
    ReadRegStr $0 HKLM "SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${EndIf}
  ${If} $0 == ""
    StrCpy $0 "0.0.0.0"
  ${EndIf}
  ${If} $0 == "0.0.0.0"
    ReadRegStr $0 HKLM "SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${EndIf}
  ${If} $0 == ""
    StrCpy $0 "0.0.0.0"
  ${EndIf}
  ${If} $0 == "0.0.0.0"
    InitPluginsDir
    SetOutPath "$PLUGINSDIR"
    ; Keep the official bootstrapper in NSIS's temporary plugin directory so
    ; a failed prerequisite does not leave a partially installed application.
    File /oname=WebView2Bootstrapper.exe "${BUILD_ROOT}\WebView2Bootstrapper.exe"
    ExecWait '"$PLUGINSDIR\WebView2Bootstrapper.exe" /silent /install' $1
    ${If} $1 != 0
      MessageBox MB_ICONSTOP|MB_OK "ติดตั้ง WebView2 Runtime ไม่สำเร็จ (รหัส $1) กรุณาติดตั้ง Evergreen Runtime แล้วเปิดตัวติดตั้งอีกครั้ง"
      Abort
    ${EndIf}
  ${EndIf}
SectionEnd

Section "Desktop Console" SEC_MAIN
  SetOutPath "$INSTDIR"
  File "${BUILD_ROOT}\infrahealth.exe"
  WriteRegStr HKCU "Software\InfraHealthPublic\Desktop" "InstallDir" "$INSTDIR"
  WriteUninstaller "$INSTDIR\uninstall.exe"
  CreateShortcut "$DESKTOP\InfraHealth Public Edition.lnk" "$INSTDIR\infrahealth.exe"
  CreateDirectory "$LOCALAPPDATA\InfraHealthPublic\reports"
  CreateDirectory "$LOCALAPPDATA\InfraHealthPublic\logs"
SectionEnd

Section "Uninstall"
  Delete "$DESKTOP\InfraHealth Public Edition.lnk"
  Delete "$INSTDIR\infrahealth.exe"
  Delete "$INSTDIR\uninstall.exe"
  RMDir "$INSTDIR"
  DeleteRegKey HKCU "Software\InfraHealthPublic\Desktop"
  ; Deliberately preserve $LOCALAPPDATA\InfraHealthPublic so reinstall/upgrade
  ; keeps SQLite, Credential Manager references, fingerprints, and settings.
SectionEnd
