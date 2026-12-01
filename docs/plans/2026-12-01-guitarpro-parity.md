# Guitar Pro 差距補齊：分批計畫（Codex multi-agent）

2026-12-01。執行者：Codex（`codex/gpt-6.2-sol`，multi-agent），監控與接手：Claude Code session「功能與效果對標 GuitarPro」。

先讀 `AGENTS.md`（audio.cpp 優先、Neo-Aspect 驗收、權重不打包、驗證指令）與 `~/.codex/AGENTS.md`（Rule 0：每批要有真實 E2E 紀錄；測試只寫抓真 bug 的；不做假資料；UI 不用文字膠囊或標題列標籤）。

## Goal

依本文件五批，補齊 BandScribe 與 Guitar Pro 的七項差距：速度與拍號、奏法、小節級編輯、播放、輸出（PDF／和弦／歌詞）、練習工具、整首移調與換調弦。速度與拍號最重要，但每批都要和其他批共用同一個樂譜模型與修訂（revision）機制，整體一起設計，不做各自為政的外掛。每批完成條件：功能在桌面版從「開啟專案 → 審譜 → 匯出」真實跑過、`docs/e2e/<date>-<slug>/result.md` 有截圖與數字、`go build ./...` 與 `gui/` 的 `npm run build` 通過、Neo-Aspect 吉他 30–90 s note F1 ≥ 0.655、已 commit。

## 方向（2026-12-01 使用者補充，優先於下方細節）

1. **Guitar Pro 有的功能，我們都要有。** 下面五批是最大的差距。批 8 用清單補齊其餘細項。
2. **差異化在 AI native。**
   - 小節、拍點、速度、拍號、段落、奏法都由模型偵測，不靠使用者手動標。
   - 規則只當後處理或備援。
   - 所有偵測結果帶信心值，低信心的才交給人審。
3. **Agent 能透過 CLI 完成所有事。**
   - `bandscribe-cli` 和 GUI 共用同一套操作 API（批 6）。
   - 每個 GUI 功能完成時，都要同時有 CLI 指令可做到。
   - 不要先做 GUI 專用邏輯、之後再補 CLI。
4. **我們做團譜，不只是吉他。**
   - 貝斯、鼓、鍵盤和其他樂器都要有同等品質的偵測、記譜、編輯與匯出（批 7）。
   - 每項功能都要說明它在非吉他樂器上的行為。例如：
     - 鼓的奏法是 flam、ghost、重音、開關鈸。
     - 貝斯的奏法是 slap、pop、悶音。
     - 鍵盤的處理是大譜表、左右手分配、延音踏板。
5. **設定頁要提供各樂器的預設值**（批 7），讓使用者自己調。

## 分工：Codex × Claude（2026-12-01 使用者決定）

Claude 在另一個 worktree 平行工作：`D:\Music\BandScribe\.cache\worktrees\gp-ui`，分支 `claude/guitarpro-ui`，從含風格 B 的 master 開出。完整的功能盤點與負責人表在該分支的 `docs/plans/2026-12-01-feature-inventory.md`。

**Codex 負責**
- 資料模型、偵測（模型）、匯出、修訂 API、CLI。
- 檔案範圍：`internal/**`、`cmd/**`、`desktop/api_windows.go`，以及你已建立的 `gui/src/TempoMapEditor.*`、`gui/src/tempoMapApi.ts`。
- 每完成一組 API，就在進度表的「備註」寫上 HTTP 端點和 CLI 指令。

**Claude 負責**
- 批 4（PDF 與版面）、批 5 中屬於瀏覽器端的部分：預備拍、A–B 速度訓練、調音器、音色、Pan。
- 批 7 的設定頁 UI，以及其他各批的 UI 精修與掛載。
- 檔案範圍：其他 `gui/src/**`、`desktop/views_windows.go`、`desktop/style_windows.go`。

**Codex 不要做的**
- 批 4 和批 5 的瀏覽器端 UI。
- 伴奏和音訊輸出的後端（ffmpeg 混音、time-stretch、移調）仍歸 Codex，做完後提供 API 和 CLI。

**界線**
- 其他批需要的 UI，Codex 可以先做到能用的最小版本，Claude 之後再接手美化。
- 兩邊不改對方的檔案。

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
- **2026-12-01 更新：** 另一個 session 的 UI 改版已經進 master。依序是 bd42127、8a9999e（風格 B 改版）、8c3da08、926be1c。
  - 批 1 commit 後立刻 `git rebase master`，之後每批都一樣。
  - 新 UI 一律沿用風格 B 的元件：
    - 原生畫面：用 `desktop/style_windows.go` 的 `actionButton`、`iconButton`、`hint` 和 icons map。
    - WebView：用 `gui/src/styles.css` 的 CSS 變數。有 `title` 的元素會自動套上樣式化的 tooltip。
    - 載入狀態：用 `gui/src/Loading.tsx`。
  - `ScoreView` 工具列現在只放圖示，側欄改成 insp-title 標題。新工具照這個樣式掛上去。
  - 圖示優先，說明文字只在 hover 時出現，不用文字膠囊或標籤。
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

### 批 6：AI native CLI（與批 1 同時設計 API，之後每批跟著補）

- **單一操作層：** 樂譜查詢與修訂操作放在 Go 的單一 package。GUI 的 HTTP API 和 CLI 都呼叫它，不准有兩份邏輯。
- **`bandscribe-cli` 子指令**（全部支援 `--json`，輸入也可以從 JSON 檔或 stdin 讀）：
  - 專案：列出、建立、轉譜、重跑某一階段或某段範圍。
  - 查詢：小節、音符、tempo map、拍號、段落、奏法、和弦、低信心清單（可依軌道與小節篩選）。
  - 編輯：批 1–3 的所有修訂操作。支援 dry-run 預覽 diff、套用、撤銷、列出修訂歷史。
  - 偵測：對指定軌道和小節範圍重跑拍點、奏法、和弦偵測，回傳候選與信心值。
  - 輸出：GP、GP5、MIDI、MusicXML、PDF。也能把指定小節渲染成 PNG，讓 agent 看圖確認。
  - 播放與練習相關：伴奏輸出、慢速輸出。
- **給 agent 的文件：** `docs/CLI.md` 寫明每個指令的輸入輸出 JSON 結構與錯誤碼，另附一份 agent skill 範例 `docs/agent-skill.md`。示範一個 agent 用 CLI 把前奏速度修好、標出推弦、匯出 GP 的完整對話腳本。
- **E2E：** 用 CLI 從頭到尾做完一首歌（轉譜 → 查低信心 → 改速度和拍號 → 加奏法 → 匯出）。把指令和輸出記在 result.md，再用 GUI 開同一個專案，確認看得到這些修訂。
- **選用：** 時間夠的話，用同一套操作層包一個 MCP stdio server。

### 批 7：團譜各樂器與設定

- **貝斯：**
  - 4、5、6 弦與調弦。
  - 指法指派要偏好低把位。
  - 奏法：slap、pop、悶音、滑音、搥勾，從模型偵測。
- **鼓：**
  - 鼓組對應（GM 鼓組，可自訂聲部對應）。
  - 記譜慣例：手腳分聲部、符桿方向、Hi-hat 開關、ghost、flam、重音、鈸的 choke。
  - 填充段偵測。
  - 鼓目前信心只有 31%，要先找原因，量出改善前後的數字。
- **鍵盤：**
  - 大譜表、左右手分配（自動，可手動改分界）、延音踏板、和弦記譜。
  - 數字簡譜和大譜表要能互換。
- **人聲與其他樂器：** 單旋律記譜、移調樂器（例如薩克斯風）的記譜音高。
- **設定頁（各樂器預設值）：**
  - 樂器的啟用與排序。
  - 弦數、調弦、Capo。
  - 量化格線、三連音偏好。
  - 奏法偵測：逐項開關、各自的信心門檻。
  - 預設記譜：五線譜、TAB、鼓譜、簡譜或大譜表。
  - 鼓組對應、鍵盤分手點。
  - 設定存在使用者設定檔，轉譜和 CLI（`--settings` 或 `config` 子指令）都會讀。
  - 這頁屬於設定區，新增檔案，不要改動另一個 session 的導覽列結構，只加入口。
- **驗收：** 至少一首有貝斯和鼓參考譜的歌（`out/reference` 裡有的），記錄貝斯 note F1、鼓 onset／類別 F1，改善前後都要記。

### 批 8：Guitar Pro 其他細項補齊

- 先列一份 Guitar Pro 功能清單：記譜符號、力度、延長記號、指法數字、節奏記譜（slash）、多聲部、Rehearsal mark、Coda／Segno、漸快漸慢、自動化音量與 pan、樂器音色選擇、多軌排版等。逐項標成「已有／本批做／不做（附原因）」，寫進 `docs/plans/`。
- 逐項補上。每一項同樣要有 CLI 指令，並說明在非吉他樂器上的行為。

## 平行方式（multi-agent）

- 主 agent 先做批 1 的樂譜模型與修訂 API 設計（Go 端 `internal/score`、`internal/notation`、`internal/export`，前端 `editableScoreImport.ts`），定好介面後：
  - 批 1 剩下的編輯 UI、批 2、批 3、批 5 交給子 agent 平行做。
  - 每個子 agent 有明確的檔案擁有範圍，兩個子 agent 不改同一個檔案。共用檔案（`ScoreView.tsx` 掛載點、`export/gp/writer.go`）由主 agent 整合。
- 批 6 的操作層和批 1 的修訂 API 一起設計。之後每批的子 agent 交付時，都要附上對應的 CLI 指令。
- 批 7 可與批 2、3、5 平行。批 8 最後做。
- 批 4 等批 1–3 合入後再做。
- 批 1 的拍點、強拍、小節偵測，以及批 2、7 的奏法偵測，優先評估現成模型：
  - 拍點類例如 Beat This!、all-in-one。
  - 奏法類例如吉他技巧分類模型。
  - 依 `AGENTS.md` 走 audio.cpp。規則式方法只當基準或備援。
  - 選用的模型、來源、授權、與基準的比較數字都要記錄。
- 主 agent 負責每批的真實 E2E、F1 回歸、commit 和進度表。

## 進度

| 批 | 狀態 | commit | E2E 紀錄 | 備註 |
| --- | --- | --- | --- | --- |
| 1 時間結構 | 修訂與雙曲驗收通過，段落模型待驗 | 本提交 | [時間結構驗收](../e2e/2026-12-02-score-timing/result.md) | `GET /api/projects/{project}/review/score[/history\|/sections]`；`POST …/review/score/{edit,undo,export}`；`bandscribe-cli score query\|sections\|edit\|undo\|history\|export <project-dir>` |
| 2 奏法 | 資料模型、編輯、GP/GP5/MusicXML 匯出完成；模型偵測評估 P/R 0%，只列建議不寫譜 | parity/song-ui | [song-ui](../e2e/2026-12-02-song-ui/result.md)、[模型評估](../e2e/2026-12-02-technique-model-evaluation/result.md) | `set_techniques`；審譜「奏法與記號」面板 |
| 3 移調、和弦、歌詞 | 完成，移調保留原弦指型 | parity/song-ui＋整合 | [song-ui](../e2e/2026-12-02-song-ui/result.md)、[整合](../e2e/2026-12-02-parity-integration/result.md) | `transpose-song`、`set-tuning`、`apply-chords`、`paste-lyrics`；`bandscribe-cli song` |
| 4 PDF | 完成（WebView 直接產 PDF，CLI 走系統 Edge 無頭模式） | parity/pdf | [pdf](../e2e/2026-12-02-pdf/result.md) | `bandscribe-cli pdf`；匯出面板 |
| 5 播放與練習 | 完成：預備拍、速度訓練、調音器、伴奏輸出、GeneralUser GS 音色 | claude/guitarpro-ui＋parity/practice | [練習面板](../e2e/2026-12-02-compact-ux/result.md)、[伴奏](../e2e/2026-12-02-practice/result.md) | `bandscribe-cli practice export\|stems\|soundfont` |
| 6 AI native CLI | 完成；`score render` 為純 Go 診斷圖 | parity/cli | [cli](../e2e/2026-12-02-cli/result.md) | `score summary\|low-confidence\|techniques\|song\|chords\|ops\|render`、`projects`；docs/CLI.md、docs/agent-skill.md |
| 7 團譜各樂器與設定 | 設定、鍵盤大譜表、移調樂器、鼓譜與鼓信心改善完成；填充段偵測未做 | parity/settings、keys、drums | [設定](../e2e/2026-12-02-settings/result.md)、[鍵盤](../e2e/2026-12-02-keys/result.md)、[鼓](../e2e/2026-12-02-drums/result.md) | `bandscribe-cli config\|keys\|drums`；原生「樂器設定」頁 |
| 8 GP 細項補齊 | 清單完成；力度、漸強弱、延長、倚音、保持音、文字、反覆跳躍記號、漸快漸慢、指法完成 | parity/gp-checklist | [清單](2026-12-02-gp-checklist.md)、[驗收](../e2e/2026-12-02-gp-checklist/result.md) | 審譜「奏法與記號」面板 |
