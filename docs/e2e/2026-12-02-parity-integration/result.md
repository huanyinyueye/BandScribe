# Guitar Pro 差距補齊：整合驗收

2026-12-02，分支 `claude/guitarpro-ui`。

## 來源

- Codex 做完批 1 後用量用完（workspace credits depleted），未完成的部分存成檢查點 `50949f0`。
- 其餘由 8 個 agent 平行完成，各自在一個分支上：`parity/song-ui`、`pdf`、`practice`、`settings`、`keys`、`drums`、`gp-checklist`、`cli`。
- 合併、掛進審譜頁與原生畫面、修正衝突與跨分支的問題，由 Claude 在本分支完成。

## 合併時處理的衝突

| 衝突 | 處理 |
| --- | --- |
| 7 支都在 `cmd/bandscribe/main_windows.go` 加 CLI 子指令 | 全部保留：`score`、`song`、`projects`、`practice`、`config`、`keys`、`drums`、`pdf` |
| `scoreops.Preview` 重名：cli 的是函式，song-ui 的是型別 | 型別改名為 `SongPreview` |
| `noteTarget` 重名：gp-checklist 的是型別，song-ui 的是函式 | 函式改名為 `toNoteTarget` |
| drums、keys、song-ui、gp-checklist 都改到 GP／GP5／MusicXML 的同一段寫入程式 | 各自的功能都保留（鼓的雙聲部、大譜表、和弦與歌詞、力度與倚音），並把簽名合併 |
| GP 的 grace 欄位，drums 用布林值，gp-checklist 用結構 | drums 那個改名為 `flam` |
| MusicXML `child()` 重名，兩者行為不同 | keyboard 那個改名為 `findChild` |
| 鼓的鬼音在 GP 會被寫兩次（drums agent 事先提醒） | 鼓軌由 `writeDrumNote` 寫，通用的奏法寫入器略過鼓軌 |
| tenuto 只在 gp-checklist 的舊寫法裡 | 補進 song-ui 的 MusicXML 記號寫入 |

合併後：`go build ./...` 通過，`go test ./internal/...` 全部通過，`npm run build` 通過。

## 整合後修正的問題

**移調指法：** song-ui 的預覽顯示，貝斯 A1（第 3 弦 2 格）移調後會跑到 B1（第 4 弦 11 格）。

| 改動 | 內容 |
| --- | --- |
| `shiftFingering` | TAB 音維持原本的弦，品格跟著加減。只有跑出指板的音才換到最近的弦；真的放不下就移八度並標成低信心，不再整軌重排 |
| `separateStrings` | 同一條弦上前一個音還在響時，只有 4 格以內才換弦，否則截短前一個音（跟實際彈法一樣） |
| `transposeSong` | 一併更新 `key.tonic`（cli agent 回報過這個值沒有更新） |

**專案複本上 CLI 整首移調的結果：**

| 移調 | 吉他保留原弦 | 貝斯保留原弦 | 調號 |
| --- | --- | --- | --- |
| +2 | 2494／2501 | 1616／1728（修正前 1173） | A → B 大調 |
| +5 | 2498／2501 | 1493／1728 | → D♭ 大調 |
| −3 | 1841／2501 | 1637／1728 | → A♭ 大調 |

- −3 時，低把位的音（0–2 格）降 3 個半音會跑到指板外，換到低一條弦是正確的彈法。
- 移調 +2 後，GP、GP5、MusicXML 都匯出成功，GP 的回讀自我檢查也通過。

## 掛載與實際操作

**審譜頁**：在開發伺服器上，用專案複本以 1440×900 開啟。

- 工具列 8 個圖示：改音、選區、對齊、樂曲、奏法與記號、混音、練習、匯出。四個新面板都有正確載入內容。
- **樂曲面板：** 在介面上按兩次「升半音」，再按「預覽移調」，預覽逐軌列出改動。例如：
  - 吉他 2501 個音改了音高與指法。
  - 貝斯 1 個音超出把位，已移八度並標成低信心。
  - 套用後出現「已套用到修訂譜，可用復原撤銷」。
- **奏法與記號面板：** 依軌道類型顯示奏法、力度 ppp–fff、反覆跳躍記號（Segno、Coda、D.C.／D.S. 各種組合）。
- **匯出面板：** 新增 PDF（整份或單軌，可下載或列印）和練習伴奏（速度、移調、MP3／WAV）。
- **練習面板：** 頂部顯示「已使用高品質音色庫」。practice agent 測試時已下載 GeneralUser GS，所以這裡直接顯示已就緒。

**原生「樂器設定」頁**：用 `go build -tags e2e` 搭配 `mygo-automation` 測試，截圖在本資料夾。

- 6 種樂器可以排序、開關，並顯示各自的預設記譜方式。
- 展開貝斯後，有記譜方式、量化格線、三連音、低信心門檻、預設調弦、移調夾，以及 7 項奏法偵測的開關和門檻。
- 頁面上註明：偵測到的奏法只列為建議，由使用者確認後才寫進譜。

## 各分支的實測數字（摘要，詳見各自的 result.md）

| 分支 | 實測結果 |
| --- | --- |
| drums | 鼓的低信心比例 30.8% → 22.4%（同一首歌只重轉鼓）。原因是兩個模型只要有一個沒抓到，該音就被壓到 0.5 以下。參考 GP 都沒有鼓軌，所以 F1 是用合成參考量的 |
| keys | 鋼琴寫成大譜表（GP、MusicXML 為 1 軌 2 譜表，GP5 拆成左右手 2 軌），左右手交叉 0 次。MIDI 與修改前逐位元組相同 |
| practice | 拿掉吉他、80% 速度、−2 半音的 MP3：長度 342.36 s，符合 273.9 / 0.8 的預期。音高從 440 Hz 變成 392.1 Hz（預期 392.0） |
| pdf | 吉他標準譜＋TAB 23 頁 A4。CLI 用系統 Edge 無頭模式輸出整份 176 頁，耗時 13.5 s |
| cli | 錯誤碼固定（conflict 5、invalid 4、usage 2、not_found 8）。`score render` 用純 Go 產生診斷用 PNG |

## 沒有驗證的部分

- 沒有用 Guitar Pro 8 或 MuseScore 打開匯出檔，只用 alphaTab 回讀。
- 沒有重新完整轉譜一首歌，所以 Neo-Aspect 吉他 F1 沒有重跑。批 2–8 沒有改動吉他的轉譜路徑；鼓的信心規則有改，但只重轉了鼓。
- 審譜頁在桌面版 WebView2 裡的畫面沒有截到（自動截圖是白的）。審譜頁以瀏覽器窗格的實測為準。
- PDF 和伴奏沒有在介面上實際按下下載，這兩項以各 agent 的 CLI 與 HTTP 實測為準。
- 移調後的指法品質只量了「保留原弦的比例」，沒有請人彈過。
- 奏法的自動偵測仍然不可行：目前沒有授權可用、又有權重的模型，偵測結果只能當建議。
- 數字輸入的 MyGo 元件，按鈕文字還是英文的 Increase／Decrease。
