# 批 8：Guitar Pro 8 功能清單

2026-12-02。對照 Guitar Pro 8 的功能，逐項標出 BandScribe 的現況。上層計畫見 `docs/plans/2026-12-01-guitarpro-parity.md`，功能盤點見 `docs/plans/2026-12-01-feature-inventory.md`。

**狀態欄**
- ✅ 已有：在這批之前就做好了。
- 🆕 本批：這批完成。CLI 和 HTTP 都能用，GP、GP5、MusicXML 的支援情況寫在「匯出」欄。
- ⏳ 其他批：由批 1–7 負責，這裡只列出對應的批次。
- ✗ 不做：後面附上原因。

**怎麼操作**
- 本批的操作全部掛在共用的修訂層上（`internal/scoreops/notation.go`）：
  - CLI：`bandscribe-cli score edit <project-dir> --input -`
  - HTTP：`POST /api/projects/{project}/review/score/edit`
- 兩者的 JSON 都是 `{score_hash, revision, operation, options, dry_run}`，可以撤銷，也會列進修訂歷史。
- 選音符有三種寫法：
  - `note_index`：軌內從 0 起算的音符索引。
  - `bar` 加 `pos_q`，可再加 `pitch`：選那個位置開始的音。和弦會全部選到。
  - `first_bar` 加 `last_bar`：選整個範圍。
- 小節一律從 0 起算。

## 1. 記譜符號

| 功能 | 狀態 | CLI 操作（`operation`） | 匯出 | 貝斯 | 鼓 | 鍵盤 |
| --- | --- | --- | --- | --- | --- | --- |
| 力度 ppp–fff | 🆕 | `set-dynamic {dynamic}`，填 `""` 清除 | GP 寫在拍上，效力延續到下一個記號。GP5 改用音符力度。MusicXML 寫 `<dynamics>` | 同吉他 | 同吉他。GP5 的鼓也會改力度 | 同吉他 |
| 漸強、漸弱（hairpin） | 🆕 | `set-hairpin {hairpin: crescendo\|decrescendo\|""}`，通常配 `first_bar`／`last_bar` | GP 寫 `Hairpin`，MusicXML 寫 `<wedge>`。GP5 格式沒有這個記號 | 同 | 同 | 同 |
| 延長記號（fermata） | 🆕 | `set-fermata {bar, pos_q, kind: short\|medium\|long, remove}` | GP 寫在 MasterBar 的 `Fermatas`，MusicXML 寫在每一軌該拍的 `<fermata>`。GP5 沒有 | 整首共用 | 整首共用 | 整首共用 |
| 斷音、重音、強重音 | ✅ | 已有修音側欄。本批另外補上 CLI：`set-articulations {staccato, accent}` | GP、GP5、MusicXML | 同 | 鼓的重音就是 accent | 同 |
| 保持音（tenuto） | 🆕 | `set-articulations {tenuto: true}` | GP 的 Accent 旗標 16，MusicXML 寫 `<tenuto>`。GP5 沒有 | 同 | 同 | 同 |
| 倚音（grace，拍前、正拍） | 🆕 | `set-grace {grace: {interval\|pitch\|fret, on_beat}}`，`grace: null` 清除 | GP 插入倚音拍，GP5 寫成音符效果，MusicXML 寫 `<grace>` | 和主音同一條弦，放不下就換弦 | 同一鼓就是 flam，可以指定別的鼓 | 一般倚音 |
| 文字註記（beat text） | 🆕 | `set-note-text {text}` | GP 寫 `FreeText`，MusicXML 寫 `<words>`。GP5 寫拍文字，但中文會變成 `?`（cp1252 限制） | 同 | 同 | 同 |
| 指法數字（左右手） | 🆕 | `set-fingering {left_finger, right_finger}`。手指名稱是 thumb、index、middle、ring、little | GP 寫 `LeftFingering`／`RightFingering`。GP5 寫在音符上。MusicXML 寫 `<fingering>`、`<pluck>` | 左手 T、1–4，右手 p i m a | 拒絕（鼓沒有指法） | 1–5（1 是拇指），只用左手欄位 |
| 連結線（tie） | ✅ | 改音側欄 | 全部 | 同 | 同 | 同 |
| 圓滑線（slur）、搥勾連線 | ⏳ 批 2 | 搥勾在 `set_techniques`。一般圓滑線 ✗：alphaTab 1.9 的 GP 匯入只有搥勾的 legato，沒有獨立的 slur | | | | |
| 連音（三連音等） | ✅ 批 1 | `set-tuplet` | 全部 | | | |
| Slash／節奏記譜 | ✗ | 轉譜一定有實際音高，改成斜線會丟資訊。日後要做，可以加成軌道顯示設定，不必動資料 | | | | |
| 多聲部（最多 4 聲部） | ◐ | 模型和匯出只支援兩個聲部（`voice` 0–2），對應 GP 的 Voice 1、2 | | 兩聲部 | 手腳分聲部歸批 7 | 左右手歸批 7 大譜表 |
| 八度記號（8va／8vb） | ✗ 本批 | 有多種寫法，牽動 layout 和指法，留待批 7 鍵盤大譜表一起做 | | | | |
| 譜號、調號 | ✅ | 調號：小節 `key` | | | | |
| 移調樂器 | ⏳ 批 7 | | | | | |
| 封閉和弦（barre） | ✗ 本批 | 需要和弦圖與指法一起推斷。等批 3 的和弦圖接上以後，再用 Beat `BarreFret` 補 | | | | |
| 琶音、撥弦方向、Tremolo picking | ⏳ 批 2／8 下一輪 | 屬於奏法，留在奏法資料模型裡做 | | | | |

## 2. 結構與反覆

| 功能 | 狀態 | CLI 操作 | 匯出 | 備註 |
| --- | --- | --- | --- | --- |
| 段落標記（rehearsal mark） | ✅ 批 1 | `set-section` | 全部 | |
| 反覆、1./2. 房 | ✅ 批 1 | `set-repeat` | 全部 | |
| Segno、Segno Segno、Coda、Double Coda、Fine | 🆕 | `set-directions {bar, directions:[…]}` | GP 寫 `Directions/Target`。GP5 寫在檔頭的方向表。MusicXML 只寫 segno、coda、fine，其他寫成文字並附 `<sound>` | 同一個目標記號只能出現一次 |
| D.C.、D.S.、D.S.S.，以及 al Fine、al Coda、al Double Coda、To Coda | 🆕 | 同上：`da_capo*`、`dal_segno*`、`dal_segno_segno*`、`to_coda`、`to_double_coda` | GP 和 GP5 完整保留。MusicXML 的 `<sound>` 只分得出 D.C.、D.S.、To Coda | 跳躍記號可以出現多次 |
| 依跳躍記號播放 | ✗ 本批 | | | BandScribe 的 MIDI 和合成音播放只展開反覆。alphaTab 播放器讀得懂 GP 的跳躍記號 |

## 3. 速度與時間

| 功能 | 狀態 | CLI 操作 | 匯出 |
| --- | --- | --- | --- |
| 速度標記、速度自動化 | ✅ 批 1 | `set-tempo` 和 tempo map | 全部 |
| 拍號變化 | ✅ 批 1 | `set-meter` | 全部 |
| 漸快（accel.）、漸慢（rit.） | 🆕 | `set-tempo-change {bar, change: accelerando\|ritardando\|""}` | GP：在該小節的速度自動化加上文字並設成 Linear，沒有自動化就以當時速度補一個。MusicXML：`<words>`。GP5 沒有 |
| Tap tempo | ⏳ 批 1 UI | | |
| 自由拍（free time） | ✗ | 轉譜一定有拍點，不需要 | |

## 4. 聲音與混音

| 功能 | 狀態 | 備註 |
| --- | --- | --- |
| 樂器音色選擇（MIDI program） | ✅ | 軌道的 `midi_program`。GP 寫 `Sound` 自動化。這批也修好 MusicXML：補上 `score-instrument`，讀取端才會把 `midi-instrument` 對到軌道 |
| 音量、Pan 自動化 | ✗ 本批 | 混音在播放器端（批 5）。寫進譜檔要先有自動化的資料模型，下一輪再做 |
| SoundFont 播放、慢速不變調、伴奏輸出 | ⏳ 批 5 | |
| RSE 音色、效果器鏈 | ✗ | Guitar Pro 專有的音色引擎，不打算複製 |
| Line-in（錄音輸入） | ✗ | 我們從音檔轉譜，不在譜面上錄音；調音器另由批 5 處理 |

## 5. 版面與輸出

| 功能 | 狀態 | 備註 |
| --- | --- | --- |
| 多軌排版、單軌、只顯示 TAB 或五線譜 | ✅、批 4 | |
| PDF、列印 | ⏳ 批 4 | |
| 和弦名稱、和弦圖、和弦庫 | ⏳ 批 3 | 和弦庫：用 `score.ChordQualities` 推和弦名稱 |
| 音階庫、指板上的音階顯示 | ✗ 本批 | 練習工具，屬於批 5 之後的 UI |
| 歌詞 | ⏳ 批 3 | |
| 樣式表（字級、間距） | ⏳ 批 4 | |

## 本批不做的原因（摘要）

- **Slash 記譜**：轉譜一定有實際音高，改成斜線會丟資訊。
- **八度記號、封閉和弦**：要先有大譜表或和弦圖，否則只是空的標記。
- **依跳躍記號播放**：會改動播放時間軸，和反覆展開的邏輯要一起設計。
- **音量、Pan 自動化**：要先決定混音資料存在譜檔還是播放器設定，屬於產品決策。
- **RSE、Line-in**：不是我們的產品方向。

## 介面掛載

元件 `gui/src/NotationMarksEditor.tsx` 已經寫好，但還沒掛到畫面上，由主 agent 整合：
- 搭配的檔案：`NotationMarksEditor.css`、`notationIcons.tsx`。
- 元件只放圖示，滑過會顯示說明。
- 每個按鈕對應一個上面列出的 CLI 操作。
