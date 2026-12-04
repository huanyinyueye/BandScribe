A 的主要缺口是**可對照原始擊點的鼓時間線、鋼琴卷簾，以及 MIDI 匯入**。A 已有麥克風調音、原曲波形和完整的外觀選擇；這些不應算成缺功能。

以下工期是粗估的工程人日，含串接與基本端到端驗證；實際取決於資料是否已保留及匯入格式的相容範圍。B 路徑均相對於 `hear-score/src/`。

| B 功能與證據 | A 狀態與證據 | 對審譜的價值 | 估計工期／可能修改的 A 檔案 |
|---|---|---|---|
| **鋼琴卷簾**：時間、音高雙軸縮放以游標為錨點，中鍵可平移（`components/PianoRoll.tsx:182, 196, 214, 280`）；按琴鍵或音高列可試聽（`:349, 374`；`lib/piano-preview.ts:9`）。點音符矩形也是試聽該**音高列**，不是按原音符時值播放（`PianoRoll.tsx:443`）。 | **缺少卷簾／鍵盤視圖**。A 的 [KeyboardEditor.tsx](D:/Music/BandScribe/gui/src/review/KeyboardEditor.tsx:151) 是左右手範圍與分手點等設定；[ScoreView.tsx](D:/Music/BandScribe/gui/src/review/ScoreView.tsx:1789) 將其接入譜面編輯，並非時間×音高視圖。 | **高**：鍵盤手、吉他手可直觀看出旋律輪廓、和弦疊音及音長；點音高可快速辨認錯音。 | **4–8 日**；`gui/src/review/ScoreView.tsx`、新增 `PianoRoll.tsx`／樣式與試聽模組；若現有審譜資料不足，再調整 `gui/src/review/songScoreApi.ts`、`internal/gui/score_windows.go`。 |
| **鼓時間線**：原音／鼓聲波形、頻譜、五線及各鼓件軌道共用時間軸；拍格只是讀譜輔助，顯示的落點未量化（`components/DrumTimeline.tsx:31, 33, 103, 114`）。 | **部分有**：A 用鼓譜及鼓件編輯器呈現轉譜後的鼓音，可更換鼓件、檢視數量與低信心數（[DrumNoteEditor.tsx](D:/Music/BandScribe/gui/src/review/DrumNoteEditor.tsx:104)、[ScoreView.tsx](D:/Music/BandScribe/gui/src/review/ScoreView.tsx:1797)）；未找到與鼓譜並列的**原始 onset 軌道／頻譜**。A 確有 onset 處理（[drums.go](D:/Music/BandScribe/internal/transcription/drums.go:67)），但不能據此推定原始候選有供 UI 取用。 | **高**：鼓手能對照鼓聲瞬態與記譜位置，查漏打、誤判及量化偏移。 | **5–10 日**；`gui/src/review/ScoreView.tsx`、新增鼓時間線、`internal/gui/` 的資料 API；若原始候選未持久化，還需改 `internal/transcription/drums.go` 及管線輸出。 |
| **鼓譜產生／合併預覽**：B 將鼓件分聲部、補休止符，依拍號生成符槓；保留首拍前的擊點於前置小節，按所需寬度換行，並提示同鼓件量化後的合併數（`lib/drum-score.ts:53, 65, 73`、`lib/drum-score-pdf.ts:58, 75, 81, 153`、`components/DrumPdfDialog.tsx:74`）。 | **部分有**：A 已產生鼓譜，MusicXML 也寫入鼓件位置、符頭及 flam（[drums.go](D:/Music/BandScribe/internal/export/musicxml/drums.go:32)）。但本次未能證實 A 對**首拍前擊點、符槓／休止符、依密度換行**的行為與 B 等價；也未找到專屬的同鼓件合併數預覽。 | **高**：出版或排練前能察覺量化吞掉的擊點；前置擊點與可讀排版對鼓手尤其重要。 | **3–7 日**，先做實曲對照再補差異；可能涉及 `internal/export/musicxml/drums.go`、`internal/export/gp/drums.go`、譜面量化流程及 `gui/src/review/DrumNoteEditor.tsx`。 |
| **哼唱轉音符**：麥克風擷取後即時估測音高、組成音符，錄完可回聽及輸出 MIDI（`lib/humming-recorder.ts:28, 33, 57`、`HummingPage.tsx:225, 230, 233`）。 | **部分有**：A 的調音器已呼叫麥克風並辨識音高（[PracticePanel.tsx](D:/Music/BandScribe/gui/src/review/PracticePanel.tsx:128)）；未找到錄下哼唱並生成音符的流程。 | **中**：方便團員哼出替代旋律或記錄修譜想法；對既有多軌錄音審核較間接。 | **5–10 日**；`gui/src/review/PracticePanel.tsx`、`gui/src/review/practice.ts`、新增錄音與音符組裝模組；若要寫回專案，還需 `songScoreApi.ts`／`internal/scoreops/`。 |
| **外觀選擇**：亮、暗、跟隨系統並保存設定（`components/ThemePicker.tsx:6`、`lib/theme.ts:1`）。 | **已有**：A 同樣提供三種模式，另有配色選擇與保存（[models_windows.go](D:/Music/BandScribe/desktop/models_windows.go:332)、[style_windows.go](D:/Music/BandScribe/desktop/style_windows.go:484)）。 | **低**：改善長時間閱讀舒適度。 | **0 日**；不需為 B 這項能力修改。 |
| **開啟並播放 MIDI**：B 匯入 `.mid/.midi`、將各軌音符合併為卷簾資料，再以簡單合成器播放（`App.tsx:153, 171, 220`、`lib/midi.ts:20`、`lib/midi-player.ts:113`）。 | **部分有**：A 可輸出 MIDI（[ScoreConverter.tsx](D:/Music/BandScribe/gui/src/scoreio/ScoreConverter.tsx:300)），亦可合成播放支援的參考譜（[ScoreView.tsx](D:/Music/BandScribe/gui/src/review/ScoreView.tsx:1441)）；但開譜與參考譜格式清單**沒有 MIDI**（[ScoreConverter.tsx](D:/Music/BandScribe/gui/src/scoreio/ScoreConverter.tsx:14)、[app_windows.go](D:/Music/BandScribe/desktop/app_windows.go:202)）。因此目前不能直接開 `.mid` 播放或附為參考譜。 | **高**：可直接聽團員或 DAW 提供的 MIDI，與轉譜結果對照。 | **5–10 日**；`desktop/app_windows.go`、`gui/src/scoreio/ScoreConverter.tsx`、`gui/src/scoreio/reference.ts`、`gui/src/review/ScoreView.tsx`，以及匯入／參考譜 API。需處理 MIDI 缺少記譜資訊與多軌映射。 |
| **音訊波形**：B 在卷簾上方畫波形，可點選定位（`components/AudioWaveform.tsx:16, 84`；`PianoRoll.tsx:316`）。 | **部分有**：A 審譜頁已有**原曲**波形時間軸，在譜面區之前而非每行譜下（[ScoreView.tsx](D:/Music/BandScribe/gui/src/review/ScoreView.tsx:1523)、[繪製處](D:/Music/BandScribe/gui/src/review/ScoreView.tsx:1948)）。分軌頁能同步播放各 stem，但顯示的是模型一致性色塊，未找到逐 stem 波形（[Stems.tsx](D:/Music/BandScribe/gui/src/app/Stems.tsx:42)、[色塊](D:/Music/BandScribe/gui/src/app/Stems.tsx:123)）；目前專案波形資料來自輸入音訊（[projects_windows.go](D:/Music/BandScribe/internal/gui/projects_windows.go:182)）。 | **高**：逐 stem 看瞬態，能更快定位某樂器錯拍及空白段。 | **3–6 日**；`internal/gui/projects_windows.go`、`gui/src/shared/api.ts`、`gui/src/shared/wave.ts`、`gui/src/app/Stems.tsx`；若審譜也要切換波形，加 `ScoreView.tsx`。 |
| **其他：卷簾手勢設定**：B 可指定不同修飾鍵滾輪的水平／垂直縮放或捲動，並切換中鍵拖曳（`components/SettingsDialog.tsx:14, 48, 54`、`lib/settings.ts:2`）。 | **缺少 B 這組卷簾手勢設定**；A 目前沒有卷簾，設定要隨新視圖一併設計。 | **低**：常用卷簾時可配合使用者習慣。 | **1–2 日**，以卷簾已完成為前提；新增卷簾設定 UI，並串接其互動與偏好儲存。 |

**建議優先順序**

1. **鼓原始落點對照**：直接解決鼓手核對節奏與誤判的問題；先確認原始候選是否留存。
2. **逐 stem 波形**：沿用 A 已有波形與分軌播放，讓各樂器都能更快定位。
3. **鋼琴卷簾與音高試聽**：補上現有五線／六線譜之外的直觀審核方式。
4. **MIDI 開啟與參考譜匯入**：改善與團員、DAW 交換資料；需先定好多軌和記譜映射。
5. **鼓譜合併提示與排版差異驗證**：先用實曲確認 A 哪些情況有問題，再針對差異補強。

本次僅做唯讀原始碼盤點，**未啟動兩個程式、實際播放或產出鼓譜比對**；「未找到」是依目前程式碼搜尋與入口檢查的結論。