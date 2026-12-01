# BandScribe Windows 首次啟動與轉檔驗證

2026-12-01（日本時間）。官方 `v0.1.0` 已發佈。以下 `v0.2.0` 為本機候選包。

## 安裝與首次使用

- `BandScribe-windows-x64-cuda.7z` 為 622,026,129 bytes，SHA-256 為 `5a636ba05d3caa0af45e403f88585ef67d0c04051a69464ad996d8845a02f14a`。
- 兩次全新解壓縮後，以系統 PATH、獨立的空專案和空模型目錄啟動桌面版，兩次皆停用 Hugging Face 權杖。透過實際 WebView2 頁面操作，檔案挑選與下載目的地由自動化指定。
- 第一輪從「音訊模型」開始，取消後重試，五個基本模型均完成準備。接著匯入 12 秒 MP3，六類分軌完成，可開啟吉他 TAB，並產生 `.gp`、`.gp5`、`.mid`、`.musicxml` 與 QA 紀錄。
- 第二輪直接匯入同一檔案並按「開始轉譜」，程式自動補齊模型，工作狀態為 `done`。審譜已呈現六軌，從匯出頁下載的 `.gp` 和專案產物相符。
- 音源分離使用 CUDA 與 DirectML。沒有 MuScriptor 時，Basic Pitch 和 ADTOF 完成辨識。

## 樂譜轉檔

- 匯入實際轉譜產生的 MusicXML，預覽樂譜並下載 `.gp` 和 `.mid`。重新匯入 `.gp` 可預覽，`.mid` 有標準 MIDI 檔頭。
- 載入 Audiveris 官方範例 `Dichterliebe01.pdf`，確認可預覽與翻頁。Audiveris 5.11.0 Windows Console 版以 MSI 解出的執行檔進行本機辨識，下載的 `.mxl` 可重新匯入。第二輪無 Audiveris 時仍可預覽 PDF，畫面提供安裝入口。
- 驗證涵蓋一份雙頁印刷譜。尚未逐一驗證 GP 舊版、alphaTex、手寫譜、純六線譜、CPU 轉譜、缺少 WebView2 的電腦及 Windows 預設下載對話框。

記錄和截圖位於本機 `.cache/e2e-2026-12-01-onboarding/`。`webview-e2e.log` 記錄第一輪，`webview-automatic-e2e.log` 與 `webview-automatic-export.log` 記錄第二輪。第二輪自動化曾在已呈現樂譜後因過窄的頁面選擇器超時，接續同一個桌面視窗確認審譜和下載。

後續工作樹的 CPU、選區、匯入與分譜實測見[桌面工作流程](../2026-12-01-workflows/result.md)。
