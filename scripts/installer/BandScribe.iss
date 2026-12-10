; BandScribe installer: a per-user install (no administrator prompt) in
; %LOCALAPPDATA%\Programs\BandScribe with a Start menu entry and an entry in
; Windows' installed apps. scripts/package_app.ps1 compiles it:
;   ISCC.exe /DAppVersion=0.5.0 /DFlavor=gpu /DStage=<stage dir> /DOutDir=<dir> BandScribe.iss
; Uninstalling asks whether to remove the models, projects and settings too
; (bandscribe-cli uninstall); exported scores always stay.

#ifndef AppVersion
  #error Pass /DAppVersion=x.y.z
#endif
#ifndef Flavor
  #define Flavor "gpu"
#endif
#ifndef Stage
  #error Pass /DStage=<staged BandScribe folder>
#endif
#ifndef OutDir
  #define OutDir "."
#endif

[Setup]
AppId={{6C1F5B0E-8C2A-4F6B-9E3D-B5A2C9D41E77}
AppName=BandScribe
AppVersion={#AppVersion}
AppVerName=BandScribe {#AppVersion}
AppPublisher=BandScribe
AppPublisherURL=https://github.com/huanyinyueye/BandScribe
AppSupportURL=https://github.com/huanyinyueye/BandScribe/issues
DefaultDirName={autopf}\BandScribe
DisableProgramGroupPage=yes
DisableReadyPage=yes
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0.22000
WizardStyle=modern
ShowLanguageDialog=auto
CloseApplications=force
SetupIconFile=..\..\desktop\BandScribe.ico
UninstallDisplayIcon={app}\BandScribe.exe
UninstallDisplayName=BandScribe
OutputDir={#OutDir}
OutputBaseFilename=BandScribe-{#AppVersion}-windows-x64-{#Flavor}-setup
VersionInfoProductName=BandScribe
VersionInfoVersion={#AppVersion}
VersionInfoDescription=BandScribe Setup
Compression=lzma2/ultra64
SolidCompression=yes

[Languages]
Name: "zh"; MessagesFile: "ChineseTraditional.isl"; InfoBeforeFile: "privacy-zh.txt"
Name: "en"; MessagesFile: "compiler:Default.isl"; InfoBeforeFile: "privacy-en.txt"

[CustomMessages]
zh.RemoveData=也要刪除 BandScribe 的模型、專案和設定嗎？%n%n它們在 %1。%n選「否」會保留，重新安裝後可以繼續用。匯出的樂譜不會被刪除。
zh.NoShare=不分享任何資料（資料貢獻和共享修正都關閉，第一次開啟時不再詢問，之後可在設定開啟）
en.NoShare=Do not share any data (data contribution and shared corrections stay off and are not asked about on first launch; you can turn them on in Settings)
zh.Privacy=隱私
en.Privacy=Privacy
en.RemoveData=Also remove BandScribe's models, projects and settings?%n%nThey are in %1.%nChoose No to keep them for a later install. Exported scores are never removed.

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked
Name: "noshare"; Description: "{cm:NoShare}"; GroupDescription: "{cm:Privacy}"; Flags: unchecked

[InstallDelete]
; An upgrade replaces the app's own folders, so files a newer version dropped do not linger.
Type: filesandordirs; Name: "{app}\audiocpp"
Type: filesandordirs; Name: "{app}\gui"
Type: filesandordirs; Name: "{app}\licenses"
Type: filesandordirs; Name: "{app}\models"

[Files]
Source: "{#Stage}\*"; DestDir: "{app}"; Excludes: "Uninstall.cmd"; Flags: recursesubdirs ignoreversion

[Icons]
Name: "{autoprograms}\BandScribe"; Filename: "{app}\BandScribe.exe"
Name: "{autodesktop}\BandScribe"; Filename: "{app}\BandScribe.exe"; Tasks: desktopicon

[Run]
Filename: "{app}\BandScribe.exe"; Description: "{cm:LaunchProgram,BandScribe}"; Flags: nowait postinstall skipifsilent

[Code]
// The contribution and shared-corrections services read these files
// (internal/contrib and internal/shared, state.json): a recorded "declined"
// means the app never asks and never goes online for them. An existing choice is kept.
procedure DeclineIn(const Name, Json: String);
var
  StateFile: String;
begin
  StateFile := ExpandConstant('{localappdata}\BandScribe\') + Name + '\state.json';
  if FileExists(StateFile) then
    Exit;
  ForceDirectories(ExtractFileDir(StateFile));
  SaveStringToFile(StateFile, Json, False);
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if (CurStep <> ssPostInstall) or not WizardIsTaskSelected('noshare') then
    Exit;
  DeclineIn('contribution', '{"consent":"declined","consent_version":1,"records":[]}');
  DeclineIn('shared', '{"consent":"declined","share_consent_version":1,"records":[]}');
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
var
  ResultCode: Integer;
  Data: String;
begin
  if CurUninstallStep <> usUninstall then
    Exit;
  Exec(ExpandConstant('{sys}\taskkill.exe'), '/f /im BandScribe.exe', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
  Exec(ExpandConstant('{sys}\taskkill.exe'), '/f /im audiocpp_cli.exe', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
  if UninstallSilent then
    Exit;
  Data := ExpandConstant('{localappdata}\BandScribe');
  if MsgBox(FmtMessage(CustomMessage('RemoveData'), [Data]), mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES then
    Exec(ExpandConstant('{app}\bandscribe-cli.exe'), 'uninstall --yes', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
end;
