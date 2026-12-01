# 批 5 練習伴奏與 SoundFont：端到端紀錄（2026-12-02）

分支 `parity/practice`（從 `claude/guitarpro-ui` 537b122 開出）。測試專案是 `a18b002092e397f0` 的**複本**（放在 session scratchpad），原資料夾與主 checkout 都沒有寫入。

## 做了什麼

- `internal/practice/soundfont.go`：下載有進度回報（背景下載給 GUI 輪詢、前景下載給 CLI），驗證大小與 SHA-256，存在使用者快取 `%LOCALAPPDATA%\BandScribe\soundfont\`。驗證結果依檔案大小與修改時間快取，不會每次都重算 32 MB 的雜湊。
- `internal/practice/export.go`：新增 `Stems()`、`FileName()`，選項錯誤改成繁中訊息。
- HTTP（`internal/gui/practice_windows.go`，`server_windows.go` 的 `Open()` 只多一行 `server.registerPracticeRoutes(router)`）：
  - `GET  /api/projects/{project}/practice/stems`
  - `POST /api/projects/{project}/practice/backing-track` `{omit, speed, semitones, format}` → 寫到 `exports/practice/<名稱>`，回傳 `path`，由既有的 `/files/{path}` 下載
  - `GET  /api/soundfont`（ready / downloading / received / total / error）
  - `POST /api/soundfont/download`（開始或接續背景下載）
  - `GET  /api/soundfont/file`（已驗證的 SF2，支援 Range）
- CLI（`cmd/bandscribe/practice.go`，`main_windows.go` 只多一個分派判斷）：
  - `bandscribe-cli practice export <project-dir> --without guitar --speed 0.8 --semitones -2 --format mp3 --output <file>`（`--without` 可重複或用逗號分隔）
  - `bandscribe-cli practice stems <project-dir>`
  - `bandscribe-cli practice soundfont [--status]`
- GUI（獨立檔案，還沒掛載）：`gui/src/BackingTrackExport.tsx`、`gui/src/SoundFontSetup.tsx`、`gui/src/soundfont.ts`、`gui/src/backingTrack.css`。

## 決定

- **SoundFont 改成 GeneralUser GS v2.0.3**（32,319,396 bytes，SHA-256 `9575028c…688cfe`，釘在 GitHub commit `684543d5`）。Codex 原本寫的下載來源是 alphaTab 的 Sonivox，但那和 GUI 已經內建的 `/soundfont/sonivox.sf2` 是同一個檔案，下載它沒有意義。GeneralUser GS 的授權允許在軟體中使用，而且有獨立的破音吉他、貝斯與 GM 鼓組。沒有下載時仍用內建的 Sonivox。
- 伴奏的變調方式沿用 `asetrate` 加 `atempo`。開發機的 ffmpeg 雖然有 rubberband，但打包的 ffmpeg 不一定有，所以不依賴它。
- UI 預設移除吉他。分軌開關只用圖示，提示文字放在 `title`。

## 實際執行與數據

### CLI 伴奏輸出（吉他移除、80%、−2 半音、MP3）

```
bandscribe-cli practice export <copy> --without guitar --speed 0.8 --semitones -2 --format mp3 --output out/backing.mp3
```
- 耗時 4.8 秒。混入的分軌是 bass、drums、other、piano、vocals
- ffprobe：原曲 `input.flac` 長 273.907 s，輸出 342.361 s。預期 273.907 / 0.8 = 342.383 s，差 −0.022 s（0.006%）
- volumedetect：mean −11.5 dB，max 0.0 dB（alimiter 0.99），不是靜音

### 吉他確實被移除（1× 速度、不移調的 WAV，用 numpy 比對）
- 輸出與保留分軌總和的相關係數：1.0000
- 輸出與吉他分軌的相關係數：0.1554，與保留分軌總和本身對吉他的相關係數（0.1554）相同。含吉他的完整混音則是 0.371

### 音高不變的變速（合成的 440 Hz 單軌專案，0.8×、−2 半音）
- 頻譜峰值 392.1 Hz，預期 392.0 Hz
- 長度 24.9986 s，預期 25.0 s

### HTTP（暫時性 dev server，127.0.0.1:8853，指向複本）
- `POST practice/backing-track` 同樣的設定 → `exports/practice/backing-no-guitar-80pct-down2.mp3`，透過 `/files/` 下載得到 200、8,251,533 bytes、`audio/mpeg`
- speed 0.3 → 400「伴奏設定無效：速度必須介於 50% 到 100%」；六軌全部移除 → 400「…至少要保留一個分軌」
- 跨站 POST（`Sec-Fetch-Site: cross-site`）→ 403
- SoundFont：`GET` 一開始是 ready=false。`POST download` 之後輪詢看到 received 0 → 20,134,656 → ready，約 3 秒。`GET /api/soundfont/file` 回 200、32,319,396 bytes，SHA-256 相符；Range 請求回 206
- CLI `practice soundfont`：把檔案移開後重新下載，進度 0–100% 每 10% 印一行，下載結果與先前的檔案逐位元組相同

### GUI 元件（暫時性 Vite harness，測完已刪除）
- `BackingTrackExport` 讀到 6 個分軌，預設移除吉他。在 UI 上把速度設成 80%、按兩次降半音、按下載後，觸發的下載是 `backing-no-guitar-80pct-down2.mp3`（8,251,533 bytes、200）
- `SoundFontSetup`：按鈕 →「正在下載音色庫 0.0 / 32.3 MB」→「20.9 / 32.3 MB」→「已使用高品質音色庫」，`onReady` 有觸發。`soundFontUrl()` 從 `/soundfont/sonivox.sf2` 變成 `/api/soundfont/file`

### alphaTab 讀取 GeneralUser GS（node，alphaTab 1.9.0 `AlphaSynth.exportAudio`，前 30 秒）
| 曲目／音色庫 | RMS | 頻譜重心 | 2 kHz 以上能量 |
|---|---|---|---|
| Neo-Aspect（3 軌破音吉他）GeneralUser | −33.5 dBFS | 2463 Hz | 64.7% |
| Neo-Aspect Sonivox | −23.9 dBFS | 915 Hz | 9.1% |
| Ringing Bloom（吉他 + 貝斯）GeneralUser | −29.8 dBFS | 255 Hz | 3.3% |
| Ringing Bloom Sonivox | −23.7 dBFS | 203 Hz | 0.8% |

GeneralUser GS 解析成功。破音吉他的高頻泛音明顯多很多，符合破音的特性。但整體音量比 Sonivox 低 6–10 dB。

## 驗證
- `go build ./...` 通過；`go vet` 檢查 practice、gui、cmd 通過
- `npm run build`（gui）通過；`tsc --noEmit` 通過

## 沒有驗證到
- 元件還沒掛進 `ScoreView`，所以沒有在真正的 WebView 裡用 GeneralUser GS 播放，也沒有實際聽過。上面的音色差異只來自 node 裡 alphaTab 的離線渲染數據
- GeneralUser GS 比 Sonivox 小聲 6–10 dB，播放時可能需要提高 alphaTab 的 `masterVolume`，還沒有調
- 打包版的 ffmpeg 有沒有 libmp3lame 沒有確認，這次用的是開發機 PATH 上的 ffmpeg
- 沒有用打包版從乾淨解壓縮開始跑
