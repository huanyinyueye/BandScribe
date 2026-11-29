# Phase 5 Go 桌面驗收

用解包的 `BandScribe.exe` 啟動實際 MyGo／WebView2 視窗。工作目錄是 Windows 系統目錄，PATH 只有 Windows 系統路徑，安裝目錄沒有 Python 或 `.venv`。模型快取從空目錄開始。在 GUI 匯入 `Ringing Bloom.mp3`，執行快速分析，以 balanced、Drop D 跑完整首多樂器轉譜。BS-RoFormer SW 與 MuScriptor 走 CUDA，Beat This!、Basic Pitch 和 ADTOF 走 ONNX Runtime。九個畫面階段均到 100%。

在 GUI 點「開始審譜」，WebView2 顯示 `input.gp`、五軌和 237 個小節。四種匯出皆存在，`.gp` 另通過 7-Zip 完整性檢查。

| 匯出 | 位元組 |
|---|---:|
| `input.gp` | 411,861 |
| `input.gp5` | 243,800 |
| `input.mid` | 126,662 |
| `input.musicxml` | 8,560,244 |

透過實際桌面伺服器附加 `ringing-final.gp`、寫入 0.125 秒對齊偏移、改寫吉他的第 10 小節並匯出 `corrected.gp`。關窗退出再重啟後，API 讀回參考譜、對齊版本 2 與改音版本 1。過期對齊寫入回傳 409。另一個專案的隊列驗收中，WebSocket 和 REST 長輪詢都收到 `queued` 到 `cancelled` 的更新，`POST /api/shutdown` 回傳 403。

程式碼審查後，用純系統 PATH 再啟動桌面版。缺少音符索引的校譜回傳 400，同一專案用大寫 ID 重複排隊回傳 409，取消未開始的工作後既有 `config.json` 的 SHA-256 完全一致。`/api/doctor` 回傳版本、整體狀態、CPU／CUDA 裝置及可用磁碟空間。

## 準確度

兩邊都使用 balanced 和 Drop D。Go 桌面重新分軌，選五個樂器。Python 基準 `.cache/e2e-bsdsp/ringing-band` 另選殘差軌 `other`，從先前的 Torch 分軌快取轉譜。Phase 6 補做五軌回放與正式包六軌對照。見 [執行環境驗收](../2026-11-29-go-runtime/result.md)。

| Ringing Bloom 吉他 note F1 | Python | Go 桌面 |
|---|---:|---:|
| 全曲 | 0.792401910 | 0.792574825 |
| 30–90 秒 | 0.797601199 | 0.812220566 |

拍點、強拍和拍號一致。前 236 個小節的起點和拍號逐一相同。Go 在 330.95 秒找到一個延伸到 331.20 秒的貝斯音，因此多出 330.86 秒開始的小節。逐軌與 torch 分軌做 SI-SDR 對照，六軌取樣數都相同。

| 分軌 | SI-SDR（dB） |
|---|---:|
| bass | 57.889 |
| drums | 56.883 |
| guitar | 54.730 |
| other | 52.482 |
| piano | 53.262 |
| vocals | 61.143 |

## 決策與紀錄

桌面視窗和 HTTP 共用一個程序，以關窗作為退出入口，等處理中的 HTTP 請求結束再釋放原生執行環境。既有專案、匯出與校譜檔案沿用原本資料格式，工作隊列隨程序結束。維持 `null` 沿用設定檔預設值的 API 行為。沿用原有前端做驗收。Go 桌面工作未量測個別工作的 VRAM，欄位回傳 0。

`go build ./...`、`go test ./...`、GUI `npm run build` 和 Ruff 通過。Python pytest 為 220 通過、1 跳過。

本機驗收產物在 `.cache/runtime-e2e/`，包含 `installed-running.png`、`installed-review.png`、`installed-api-job.log` 和 `installed-edits.json`。
