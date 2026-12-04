; Close the installed instance before the installer checks for locked files.
!define LOCALINK_INSTALLER_DIR "${__FILEDIR__}"
!macro customInit
  InitPluginsDir
  File /oname=$PLUGINSDIR\close-localink.ps1 "${LOCALINK_INSTALLER_DIR}\close-localink.ps1"
  System::Call 'Kernel32::SetEnvironmentVariable(t "LOCALINK_INSTALL_EXE", t "$INSTDIR\Localink.exe")'
  StrCpy $0 "$WINDIR\Sysnative\WindowsPowerShell\v1.0\powershell.exe"
  IfFileExists "$0" +2
    StrCpy $0 "$SYSDIR\WindowsPowerShell\v1.0\powershell.exe"
  nsExec::ExecToStack '"$0" -NoProfile -NonInteractive -ExecutionPolicy Bypass -File "$PLUGINSDIR\close-localink.ps1"'
  Pop $0
  Pop $1
  System::Call 'Kernel32::SetEnvironmentVariable(t "LOCALINK_INSTALL_EXE", t "")'
  StrCmp $0 "0" +4
    MessageBox MB_OK|MB_ICONSTOP "无法关闭正在运行的 Localink，请退出后重试。" /SD IDOK
    SetErrorLevel 2
    Quit
!macroend
