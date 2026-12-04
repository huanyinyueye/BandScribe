# hear-score 借鏡功能：鋼琴捲簾與逐分軌波形

日期：2026-12-04。參考 hear-score（LiRenTech/hear-score，淺層 clone 在 scratchpad），Codex 唯讀盤點見 `codex-inventory.md`（排除先前 `2026-12-04-hear-score-inventory` 已列的項目）。

## 選了什麼、為什麼

盤點的缺口依審譜價值排序：鼓擊點對照原始音訊、逐分軌波形、鋼琴捲簾、MIDI 匯入、鼓譜合併提示。

- **做了**：鋼琴捲簾（含鼓件時間線模式與分軌波形帶）、分軌頁逐軌波形。鼓擊點對照用「鼓譜擊點 + 鼓分軌波形在同一時間軸」達成，不必先保存模型的原始 onset。
- **沒做**：MIDI 開啟／附為參考譜（落在 `gui/src/scoreio/`，另一個 session 正在改匯入）；鼓譜 PDF 換行與合併提示（PDF 匯出由另一個 session 負責）；哼唱轉音符（對審譜價值低）；主題選擇（A 已有外觀設定）。

## 改了什麼

- `gui/src/review/PianoRoll.tsx`（新）：審譜工具列的捲簾按鈕打開，接在譜面下方，可拖上緣調高度（記在 localStorage）。
  - 顯示目前顯示的軌道音符，時間軸用樂譜↔錄音的同一套對齊（`tickToSec`），連結線合併成一個長音；每軌用軌道色，低信心音（譜上 `?`）畫成空心、橘框。
  - 只顯示鼓軌時自動變成鼓件時間線：每列一個鼓件（中文名同 `internal/drumkit`），擊點畫成三角形。
  - 上方一條錄音波形帶：只看單一樂器時用該樂器的分軌（鼓 → 鼓分軌），否則用正在播放的來源。
  - 操作：滾輪捲音高、Shift+滾輪捲時間、Ctrl+滾輪以游標為錨點縮放時間、Alt+滾輪以游標為錨點縮放列高、中鍵拖曳平移；按住左側琴鍵試聽（滑過換音），鼓件名稱也可按來聽；點音符試聽並把播放與譜面游標移到該音；點空白或尺規處跳到該時間；播放時跟著翻頁，手動捲動後 2.5 秒內不搶畫面。
- `internal/gui/envelope_windows.go`（新）：`GET /api/projects/{id}/envelope?source=input|<stem>&rate=<1..1000>`，回傳 min/max 包絡（預設每秒 200 欄）。`source` 只接受 `[a-z0-9_]+` 的分軌名。
- `gui/src/app/Stems.tsx`：分軌頁每軌加一條波形（同一時間軸，含播放頭），點波形跳到該位置；載入中／失敗有文字狀態。
- 其他：`api.envelope`、`I.roll` 圖示、`.stage-main` 版面（讓浮動提示留在譜面區，不壓在捲簾上）、`drawWave` 接受任何 min/max/peak。

## 實際跑過的端到端

開發伺服器：`.cache/guidev/guidev.exe`（PORT=8768）指向 scratchpad 的專案複本 `a18b002092e397f0`（01 - OP - Trust in you），瀏覽 `http://127.0.0.1:8768`，視窗 1440×900。

| 步驟 | 結果 | 證據 |
|---|---|---|
| 審譜 → 捲簾按鈕 | 捲簾出現在譜面下，吉他分軌波形帶在上方，吉他音符與分軌起音對齊 | `roll-guitar-note-click.jpg` |
| Ctrl+滾輪 ×5（游標在第 85 小節線） | 放大後第 85 小節線仍在游標下 | 互動截圖（未存檔） |
| 按兩個琴鍵 | 建立 2 個試聽振盪器（攔截 `createOscillator` 計數 = 2） | console 計數 |
| 點一個音符 | 試聽 1 次，錄音從 102.72 s 跳到 104.26 s（該音起點），譜面游標到第 85 小節 | `roll-guitar-note-click.jpg` |
| 只顯示鼓軌 | 變成鼓件列，波形帶自動換成鼓分軌；放大後大鼓三角形落在鼓分軌的起音上 | `roll-drums-zoomed-transients.png` |
| 中鍵拖曳（合成 pointer 事件，攔截 setPointerCapture） | 視窗往前平移 | `roll-drums-middle-pan.png` |
| 播放 6 秒 | 播放頭在捲簾內持續前進，捲簾跟隨 | `roll-drums-playing.jpg` |
| 分軌頁 | 六軌各有波形；點吉他波形，全部分軌跳到 2:16 | `stems-waveforms-seek.jpg` |
| envelope API | 鼓分軌 200 OK、640 KB、0.26 s；`source=../x` → 400；不存在的分軌 → 404 | curl |

驗證指令：`go build ./...` 通過；`gui/` 下 `npm run build`（含 `tsc --noEmit`）通過。

## 沒驗證到的

- 試聽聲音只驗證了 WebAudio 節點有建立，沒有實際聽到音色。
- 中鍵拖曳用合成事件測，沒有用真的滑鼠中鍵。
- 原生 MyGo 桌面殼（WebView2）裡沒跑，只在內建瀏覽器跑。
- 只有吉他與鼓兩種軌實測；鍵盤、貝斯與「全部軌道」疊在一起的顯示沒有跑過，也沒有逐音核對音高。按鼓件名稱試聽沒有測。
- 只有樂譜專案（無錄音）時按鈕隱藏，未另外開這類專案確認。
