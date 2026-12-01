# Guitar Pro 差距補齊：分批計畫（Codex multi-agent）

2026-12-01。執行者：Codex（`codex/gpt-6.2-sol`，multi-agent），監控與接手：Claude Code session「功能與效果對標 GuitarPro」。

先讀 `AGENTS.md`（audio.cpp 優先、Neo-Aspect 驗收、權重不打包、驗證指令）與 `~/.codex/AGENTS.md`（Rule 0：每批要有真實 E2E 紀錄；測試只寫抓真 bug 的；不做假資料；UI 不用文字膠囊或標題列標籤）。

## Goal

依本文件五批，補齊 BandScribe 與 Guitar Pro 的七項差距：速度與拍號、奏法、小節級編輯、播放、輸出（PDF／和弦／歌詞）、練習工具、整首移調與換調弦。速度與拍號最重要，但每批都要和其他批共用同一個樂譜模型與修訂（revision）機制，整體一起設計，不做各自為政的外掛。每批完成條件：功能在桌面版從「開啟專案 → 審譜 → 匯出」真實跑過、`docs/e2e/<date>-<slug>/result.md` 有截圖與數字、`go build ./...` 與 `gui/` 的 `npm run build` 通過、Neo-Aspect 吉他 30–90 s note F1 ≥ 0.655、已 commit。

## 工作環境與協作規則

- 只在這個 worktree（`D:\Music\BandScribe\.cache\worktrees\gp-parity`，分支 `codex/guitarpro-parity`）工作。**不要碰 `D:\Music\BandScribe` 主 checkout 的檔案**：另一個 session 有未提交的 UI 修正，接著要做整體視覺改版（Material 風格、導覽列、`styles.css`、`ScoreView.tsx` 工具列與版面、`DesktopPanel.tsx`、`desktop/views_windows.go`）。
- 為了減少之後 rebase 衝突：
  - 新 UI 一律放在新的元件檔與新的 CSS 檔（例如 `gui/src/TempoMapEditor.tsx`、`gui/src/practice.css`），`ScoreView.tsx`、`styles.css`、`desktop/views_windows.go` 只做最小掛載（一個按鈕或一行 import）。
  - 不改既有的顏色、版面、導覽結構。
- 大檔與快取從主 checkout 用絕對路徑讀，不要複製：
  - `BANDSCRIBE_AUDIOCPP=D:\Music\BandScribe\.cache\audiocpp-runtime`
  - 參考譜與音檔：`D:\Music\BandScribe\out\reference\`、`D:\Music\BandScribe\out\`（Neo-Aspect、Ringing Bloom、Sing Alive 等）。
  - 輸出寫到這個 worktree 的 `out/`。
- 每批結束：
  - 用 `type(scope): summary` 拆成邏輯 commit，不 push，不開 PR。
  - 更新下方「進度」表，並在同一個 commit 裡提交，讓監控方能隨時接手。
- 若主 checkout 的 `master` 有新 commit，在批與批之間 `git rebase master`。衝突時保留對方的視覺改動，再把自己的功能接回去。
- 產品決策（會改變使用者操作路徑、無法回頭的格式選擇）遇到時，選一個合理預設，寫進該批 `result.md` 的「決策」段落，繼續做，不要停下來等。

## 分批

### 批 1：樂譜時間結構（速度、拍號、小節）——先做，其他批都依賴它

偵測端：
- 速度標記精簡：只在持續數小節的實際變速處寫速度，其他段用穩定值。前奏不再出現 750／55／356／739 這種值。
- 拍號推斷：
  - 整首先判一個主拍號（多數流行／搖滾是 4/4）。
  - 只有證據充足且持續時才換拍號，要有遲滯，不要每小節換。
- 驗收：在 Neo-Aspect 與 Ringing Bloom 上，比對參考譜的速度與拍號變化次數、平均 BPM 誤差、小節線位置誤差。修改前後的數字都記錄下來，吉他 F1 不可退步。

編輯端（存成修訂，可撤銷，匯出時生效）：
- 選取小節範圍後設定固定速度或拍號。
- 合併、拆分小節，在指定位置插入或刪除小節。
- Tap tempo。
- 段落標記（前奏、主歌、副歌…，可手動、可用自相似矩陣自動建議）。
- 反覆記號（開始、結束、次數、1./2. 房）。
- 小節複製、貼上、清空。
- 連音（三連音等）。

匯出：GP、GP5、MIDI、MusicXML 都帶出 tempo map、拍號、段落、反覆、連音。alphaTab 讀回要一致。

### 批 2：奏法（技巧）

- **資料模型與匯出：**
  - 支援推弦（含釋放、預推）、滑音（上滑、下滑、滑入、滑出）、搥弦、勾弦、泛音（自然、人工）、揉弦、悶音（Palm mute）、鬼音、Let ring、Dead note、點弦。
  - 寫入 GP、GP5、MusicXML，alphaTab 要畫得出來。
- **編輯：** 改音側欄可以設定和清除上述奏法，選區可以批次套用。
- **辨識：**
  - 從分離後的吉他、貝斯分軌抽音高曲線，用規則判推弦、滑音、揉弦，用起音能量判搥勾與鬼音。
  - 規則式 DSP 寫在 Go。若需要新的音高模型，依 `AGENTS.md` 走 audio.cpp。
  - 用參考 GP 裡的奏法標註量 precision／recall。數字還低時，預設只把高信心的寫進譜，其他當成低信心提示。

### 批 3：整首移調、換調弦與和弦、歌詞

- 整首移調、換調弦（Drop D、半音降等）、Capo，TAB 用 `internal/tab` 重新指派指法。
- 和弦名稱：從音符推和弦，可沿用並擴充 `gui/src/chordSuggestions.ts`。在譜上方標和弦，可以手動改；匯出時寫進 GP 的和弦與和弦圖。
- 歌詞：人聲軌可以逐音輸入或貼上歌詞自動分配音節，匯出 GP 與 MusicXML。不做自動歌詞辨識。

### 批 4：PDF 與列印輸出（在批 1–3 之後）

- 用 alphaTab 排版輸出 PDF：整份樂譜或單軌，可選標準＋TAB／只有 TAB／只有五線譜。
- 要包含標題、速度、段落、反覆、和弦圖、歌詞、奏法。
- 放進現有的匯出流程，作為多一個格式選項，不另開頁面。

### 批 5：播放與練習（可與批 2、3 平行）

- **合成音：** 換成 SoundFont 播放。SF2 首次使用時下載，不打包，延續 `AGENTS.md` 的權重規則。要聽得出吉他破音、貝斯、鼓組。
- **慢速不變調：** 原曲與分軌都支援 50–100%，用 time-stretch，音高不變。
- **A–B 循環與速度訓練：** 每循環 N 次加快 X%，直到目標速度。
- **其他：** 預備拍。調音器用麥克風，在 WebView 裡用 `getUserMedia`。
- **伴奏輸出：** 去掉指定樂器的分軌，可選慢速與移調，輸出 WAV／MP3。

## 平行方式（multi-agent）

- 主 agent 先做批 1 的樂譜模型與修訂 API 設計（Go 端 `internal/score`、`internal/notation`、`internal/export`，前端 `editableScoreImport.ts`），定好介面後：
  - 批 1 剩下的編輯 UI、批 2、批 3、批 5 交給子 agent 平行做。
  - 每個子 agent 有明確的檔案擁有範圍，兩個子 agent 不改同一個檔案。共用檔案（`ScoreView.tsx` 掛載點、`export/gp/writer.go`）由主 agent 整合。
- 批 4 等批 1–3 合入後再做。
- 主 agent 負責每批的真實 E2E、F1 回歸、commit 和進度表。

## 進度

| 批 | 狀態 | commit | E2E 紀錄 | 備註 |
| --- | --- | --- | --- | --- |
| 1 時間結構 | 未開始 | | | |
| 2 奏法 | 未開始 | | | |
| 3 移調、和弦、歌詞 | 未開始 | | | |
| 4 PDF | 未開始 | | | |
| 5 播放與練習 | 未開始 | | | |
