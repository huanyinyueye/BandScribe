# 安裝、移除與儲存空間管理（2026-12-09）

## 改了什麼

- 使用者資料集中到 `%LOCALAPPDATA%\BandScribe`（`internal/appdata`）：模型、專案、設定、樂器設定、資料貢獻、音色庫、記錄、WebView2、MyGo 的 user data。舊版放在 `%APPDATA%\BandScribe` 和 `~\.cache\bandscribe\{models,projects}` 的資料，桌面版和 CLI 啟動時會搬過去。
- 啟動時刪掉 `%TEMP%\bandscribe-*` 裡超過一天的暫存。
- 設定 → 儲存位置：顯示模型、專案、暫存的佔用空間，提供「清除暫存」和「管理模型」。音訊模型頁每個已下載的模型都有刪除按鈕，按下後會先確認。新 API：`GET /api/storage`、`POST /api/storage/clear-scratch`、`DELETE /api/models/setup/{model}`。轉譜、下載或處理中時回 409。
- `bandscribe-cli uninstall [--yes]`：刪除上面所有資料和暫存。匯出的樂譜和自選的模型資料夾會保留。Windows 鎖住的檔案會列出來，不會中斷。
- 可攜版 7z 解壓後是單一個 `BandScribe\` 資料夾，裡面附 `Uninstall.cmd`。
- 安裝程式（Inno Setup，`scripts/installer/BandScribe.iss`）：
  - 按使用者安裝到 `%LOCALAPPDATA%\Programs\BandScribe`，不需要管理員權限。
  - 精靈有繁中和英文兩種介面，會建立開始功能表捷徑，桌面捷徑可選。
  - 會顯示隱私說明頁，並提供「不參與資料貢獻」選項。
  - 解除安裝時會問要不要一起刪除資料。
- `SHA256SUMS.txt`。CI 做 build provenance attestation，SignPath 簽章步驟已接好，但要等設定 `SIGNPATH_ORGANIZATION_ID` 才會執行。

## 實際跑過的

用 `scripts/package_app.ps1 -Flavor cpu` 打包，產生 `BandScribe-0.5.0-windows-x64-cpu-setup.exe`（30.9 MB）和 `BandScribe-0.5.0-windows-x64-cpu.7z`（28.4 MB）。

可攜版（解壓到 scratchpad）：
- 7z 解出來只有一個 `BandScribe` 資料夾。
- 搬移舊資料：先放假的 `%APPDATA%\BandScribe\settings.json` 和 `~\.cache\bandscribe\projects\legacytest0001`，啟動後兩者都搬到 `%LOCALAPPDATA%\BandScribe`，舊資料夾也刪掉了。
- 啟動時清暫存：2 天前的 `bandscribe-mus-agedtest` 被刪，剛建的 `bandscribe-sep-oldtest` 保留。
- e2e 版加 `mygo-automation`：
  - 模型頁下載輕量模式的基本模型（138.5 MB）。刪除 HTDemucs 時跳出確認視窗，按「刪除」後資料夾不見了，頁面顯示「已刪除 HTDemucs 6s (baseline)」，「下載並安裝基本模型（55.0 MB）」重新出現。截圖：`native-models-delete-buttons.png`。
  - 設定頁顯示「模型 166.8 MB　專案 0.0 MB　暫存 0.0 MB」。按「清除暫存」後，`bandscribe-sep-oldtest` 被刪，頁面顯示「已清除暫存」，按鈕變成停用。截圖：`native-settings-storage.png`。
- `Uninstall.cmd`：輸入 y 後刪掉資料和程式資料夾。輸入 n 時 exit 2，什麼都不刪。

安裝程式（靜默安裝，`/TASKS=nocontribution`）：
- 安裝到 `%LOCALAPPDATA%\Programs\BandScribe`，建立開始功能表捷徑。HKCU 的 Uninstall 有一筆紀錄：BandScribe 0.5.0，發行者 BandScribe。
- 安裝程式的版本資訊：ProductName 是 BandScribe，ProductVersion 是 0.5.0。
- 可以從安裝位置啟動。`/api/contribution` 回 `consent: declined`，第一次開啟不會詢問。
- `unins000.exe /VERYSILENT` 會關閉 App，刪除程式資料夾、捷徑和登錄紀錄；靜默模式下保留資料。

## 沒有驗證到的

- 安裝精靈的畫面沒有截圖：computer-use 抓不到可攜 exe 的視窗，安裝和移除都用靜默模式跑。所以還沒看過繁中精靈、隱私頁和解除安裝時的「也要刪除資料嗎？」對話框。
- GPU 版沒有打包：本機 `.cache\audiocpp-runtime` 是開發版，啟動時就會載入 CUDA，被 `package_app.ps1` 擋下。
- CI workflow 只改了檔案，還沒在 GitHub Actions 跑過（Inno Setup 升級、attestation、SignPath 步驟都是）。
- 沒有跑完整轉譜，只動到模型快取路徑，模型下載和驗證走的是新路徑。
- 這台機器的 `%LOCALAPPDATA%\BandScribe\a.sock` 是之前 e2e 把 `MYGO_AUTOMATION` 指到那裡留下的 AF_UNIX socket，Windows 拒絕存取，要重開機後才能刪。

## 2026-12-10：安裝選項也關閉共享修正

- 隱私頁（`privacy-zh/en.txt`）和 `docs/PRIVACY.md` 加上共享修正：會送出的音訊指紋和明文小節、不會送出的東西、在哪裡關閉或請伺服器刪除。
- 安裝選項改名為「不分享任何資料」（`/TASKS=noshare`），同時寫入 `contribution\state.json` 和 `shared\state.json` 的 `declined`。已經有的選擇不會被覆蓋。
- 重新打包 CPU 版，靜默安裝 `/TASKS=noshare`：兩個 state.json 都是 `declined`；啟動後 `/api/contribution` 和 `/api/shared` 都回 `consent: declined`、`ask: false`，所以合併的同意視窗不會出現。之後 `bandscribe-cli uninstall --yes` 加 `unins000.exe /VERYSILENT` 清乾淨，只剩舊的 `a.sock`。
- 沒有驗證：精靈畫面上的新選項文字，同樣只跑了靜默模式。
