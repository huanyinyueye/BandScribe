# 2026-12-12 更新檢查（GitHub Releases）

做法 (a)：啟動時背景查 `huanyinyueye/BandScribe` 的 `releases/latest`，24 小時內用快取（`%LOCALAPPDATA%\BandScribe\update.json`，帶 ETag），有新版在「設定」側欄項目亮小圓點，設定頁版本列出現「下載 x.y.z」，按下開啟 release 頁。設定頁有「自動檢查更新」開關，預設開。

## 實際跑過

`go build -tags e2e ./desktop`，從 repo 根目錄啟動，用 mygo-automation 操作。

1. 沒有快取時啟動：app 打到 GitHub，寫入 `update.json`（latest `0.5.1`、ETag、release 頁網址）。設定頁顯示「檢查更新」按鈕和「已是最新版本 · 上次檢查 …」。截圖 `settings-latest.png`（版本列在畫面外，以 snapshot 文字為準）。
2. 把快取裡的 latest 改成 `0.5.2` 再重啟：沒有重新連線，側欄是「設定（有新版本 0.5.2）」並亮圓點，設定頁出現「下載 0.5.2」和「有新版本 0.5.2 · 上次檢查 …」。截圖 `settings-newer.png`。
3. 測完把快取改回真實內容。

途中發現：PowerShell 5.1 `Set-Content -Encoding utf8` 寫出 BOM，`json.Unmarshal` 讀不了，結果當作沒有快取、重新查詢。這只發生在手改檔案，app 自己寫的檔沒有 BOM。

## 沒驗證

- 沒有實際按「下載」開瀏覽器（沿用既有的 `mygo.Shell.OpenExternal`）。
- 沒有測離線與 GitHub 403/429；程式路徑是記錄 error、保留上次結果，顯示「無法檢查更新」。
- 沒有測 304 路徑（ETag 未變時）。
- 沒有重新打包安裝程式，所以安裝程式隱私頁的新段落沒在安裝程式裡看過。
