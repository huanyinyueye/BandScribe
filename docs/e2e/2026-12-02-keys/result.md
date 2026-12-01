# 批 7 鍵盤與移調樂器：大譜表、左右手、延音踏板、記譜音高

2026-12-02，分支 `parity/keys`（自 `claude/guitarpro-ui` 537b122）。測試專案是 `a18b002092e397f0`（6 軌樂團曲，219 小節）的複本，放在 session scratchpad，原資料夾與主 checkout 都沒有寫入。

## 做了什麼

- **資料模型**（`internal/score/keyboard.go`）：沿用 `track.info`，score.json 仍是 schema 1。
  - `grand_staff`（bool，明確開關）；沒有時看設定頁寫入的 `notation_preference == "grand_staff"`，再沒有就是 `family == "piano"` 的五線譜軌。
  - `keyboard_split_point`（MIDI 音高）：設定頁的分手點已由 pipeline 寫在這個鍵，修訂操作也改這個鍵；沒有就是 60（C4）。
  - 單一音符的 flag `hand:left`／`hand:right` 固定手別。
  - `sustain_pedal`：`[{bar, pos_q, end_bar, end_pos_q}]`，依時間排序、不可重疊，位置用小節內四分音符（`"3/2"` 或整數）。
  - `transposition`：記譜音 → 實音的半音數（B♭ 樂器 −2、E♭ 中音薩克斯風 −9）。只用於五線譜軌。
- **左右手分配**：同一起音的和弦只切一刀（下半左手、上半右手），在所有切點中取成本最低者。成本 = 越過分手點的半音數 + 0.5 × 與該手前一個手位的距離 + 單手跨度超過 16 半音的懲罰（每半音 3）。手位用前一個值與本次平均各半更新。最後套用單音覆寫。
- **匯出**
  - GP（`internal/export/gp/keyboard.go`）：先照舊把左右手當兩軌建構、寫出並做 alphaTab 讀回驗證，再把左手軌的 `Staff` 併入右手軌（一軌兩行譜，左手 F4 譜號），重編 Track id、`MasterTrack/Tracks`，重寫 PartConfiguration／LayoutConfiguration。延音踏板寫成 Track `Automations` 的 `SustainPedal`（`0 1` 踩下、`0 3` 放開）。移調寫 `Transpose`（Octave／Chromatic，與 alphaTab GpifWriter 相同算法），並把每個音的 `TransposedPitch` 改成記譜音。
  - MusicXML（`internal/export/musicxml/keyboard.go`）：先寫兩個 part，再合併成 `<staves>2</staves>`，左手音符加 `<staff>2</staff>`、聲部改 5／6，小節中間加 `<backup>`。踏板是 `<direction><pedal type="start|stop" line="yes"/>` 加 `<offset>` 與 `<staff>`。移調樂器寫記譜音高、`<transpose><diatonic/><chromatic/></transpose>`，並把每個 `<key><fifths>` 換成記譜調號。
  - GP5（`internal/export/gp5/keyboard.go`）：GP5 一軌只有一行譜，所以拆成「Piano RH」「Piano LH」兩軌。GP5 沒有踏板與顯示移調欄位，這兩項只在 .gp 和 MusicXML。
  - MIDI：不動（照任務要求），播放仍是實音。
  - 既有匯出器只加了呼叫掛鉤：`gp.go` 約 10 行、`musicxml.go` 5 行、`gp5.go` 1 行。
- **修訂操作**（`internal/scoreops/keyboard.go`，GUI 與 CLI 共用）
  - `set-hand-split {track_id, split_pitch?, grand_staff?, overrides?:[{note_index, hand: left|right|auto}]}`
  - `set-sustain-pedal {track_id, pedals? | add? | remove?}`（三選一）
  - `set-transposition {track_id, preset? | semitones?}`；preset：`c bb a f eb g bb_tenor eb_baritone octave_down octave_up`
  - 查詢 `scoreops.Keyboard`：HTTP `GET /api/projects/{project}/review/keyboard?track_id=`，CLI `bandscribe-cli keys show <project-dir> --track <id> [--hands]`。修改一律走既有的 `POST …/review/score/edit` 與 `bandscribe-cli score edit`。
- **GUI**：`gui/src/KeyboardEditor.tsx`（＋ `.css`、`keyboardIcons.tsx`），尚未掛載。圖示按鈕加 title，全部繁中，錯誤訊息不顯示後端英文。

## 實際執行與數字

環境：`BANDSCRIBE_AUDIOCPP`、`BANDSCRIBE_BSDSP`、`BANDSCRIBE_BSINFER` 指向主 checkout，`D:\Music\BandScribe\bin` 加進 PATH。讀回用 `gui/node_modules/@coderline/alphatab` 1.9.0 的 `ScoreLoader.loadScoreFromBytes`（node）。

1. `bandscribe-cli score export <copy> --format gp|musicxml|gp5|midi --out …`（revision 0，分手點預設 C4）
   - .gp 與 MusicXML 讀回 Piano 都是 **1 軌 2 行譜**，兩種格式數字完全一致：

     | | 音符 | 比例 | 音域 | 譜號 |
     |---|---|---|---|---|
     | 右手（上行） | 1164 | 50.2% | E3–F♯7（52–102） | G2 |
     | 左手（下行） | 1157 | 49.8% | D1–D5（26–74） | F4 |

   - 交錯：兩手同時有音的 316 個起音中 **0** 處左手高於右手。
   - 越過分手點的音：左手 ≥ C4 的 196 個（多為 C♯4／E4），右手 < C4 的 86 個（多為 B3／A3）。左手最高到 D5，是因為同一拍上有 E7 一類的極高音，右手撐不到兩個八度，演算法把中間的音交給左手；這些極高音大多是轉譜雜訊。
   - 其他 5 軌的音符數與音高總和，和改動前 `run/exports/input.gp`／`input.musicxml` 逐軌相同；Piano 未連音的音符 1164 + 1157 = 2321，與 score.json 相同。
   - GP 匯出通過既有的 alphaTab 讀回驗證（`writeExport` 在驗證失敗時會報錯）。
   - GP5：Piano RH 1795、Piano LH 1830 個音（含連音延續），其餘軌與舊檔相同。
   - MIDI：與舊檔逐位元組相同（`cmp`）。
2. CLI 改分手點：`score edit`，`set-hand-split {split_pitch: 55}` → revision 1。`keys show`：右手 1501／左手 820（舊 1164／1157）。匯出後讀回 64.6% / 35.4%，右手 B♭2(49)–F♯7，左手 26–74，交錯 0／264。
3. CLI 踏板：`set-sustain-pedal pedals:[3 段]`、`add` 第 31–32 小節一段；重疊的 `add` 被拒絕（`sustain_pedal 3 overlaps or precedes the previous pedal`），超出 3/8 小節長度的位置也被拒絕。匯出讀回：.gp 在 Piano 第 1 行有 8 個踏板標記（4 段 × 踩下／放開），MusicXML 在第 2 行有 8 個。
4. CLI 單音覆寫：note 0 → left；再把同一拍 [A4, E5] 的 E5（note 6）指定左手，`keys show` 交錯 1，.gp 與 MusicXML 讀回都是交錯 1／317、比例 50.1／49.9；`score undo` 後交錯回到 0。
5. CLI 移調：`set-transposition {track_id: vocals, preset: bb}`。讀回 Vocals 的 `displayTranspositionPitch` 在 .gp 與 MusicXML 都是 −2，實音音域仍為 50–94、音高總和不變；MusicXML 寫 `<diatonic>-1</diatonic><chromatic>-2</chromatic>`，調號從 A 大調（3♯）變成記譜的 B 大調（5♯）；.gp 寫 `<Transpose><Chromatic>10</Chromatic><Octave>-1</Octave>`。MIDI 仍與舊檔相同。
6. HTTP：`.cache/guidev`（埠 8871）對複本專案跑 `GET …/review/keyboard` 與 `POST …/review/score/edit`：分手點 62 → 右手 1074／左手 1247；鼓軌查詢回 400「not a staff track」；`split_pitch: 200` 回 400。
7. GUI：臨時 harness（已刪除，未提交）用 vite 代理到 8871，實際點擊：滑桿設 C4 並套用（右 1163／左 1158）、移除一段踏板、新增第 26 小節 3.5 拍到第 27 小節第 4 拍的踏板、把音符 0 指定右手、再加一段重疊踏板顯示中文錯誤。截圖：`keyboard-panel.png`、`keyboard-panel-overlap.png`。
8. `go build ./...`、`gui/` 的 `npm run build` 通過。

## 決定

- 屬性放在 `track.info` 與音符 flag，不升 schema；設定頁的 `keyboard_split_point` 直接當預設值。
- GP 先以兩軌建構並驗證，再合併成兩行譜：沿用既有、已對 alphaTab 驗證過的寫檔與讀回驗證，不改 gTrack 的單一 staff 結構。
- 踏板放在左手（下行）的 MusicXML `<staff>2`；GP 的踏板自動化依 alphaTab 規則只掛在第 1 行。
- MusicXML 的移調樂器寫記譜音高加 `<transpose>`；GP 存實音加 `Transpose`（GP 本身的做法）。
- 和弦符號只留在右手。
- 沒有加測試：這批沒有出現過的 bug，邏輯也不屬於解析、安全或金額。

## 掛載方式（交給 lead）

與 `SongScoreEditor` 同一組 props，放在審譜抽屜同一區：

```tsx
import KeyboardEditor from './KeyboardEditor';
<KeyboardEditor projectId={projectId} version={{ score_hash, revision }} track={selectedTrack}
  firstBar={firstBar} lastBar={lastBar} selectedNote={selectedNoteIndex}
  disabled={busy} onBusy={setBusy} onChanged={reloadReview} />
```

`track` 不是五線譜軌時元件不顯示；`selectedNote` 是該軌 `notes` 的索引，沒有選音就不顯示手別按鈕。

## 沒有驗證的

- 沒有用 Guitar Pro 8、MuseScore 開過匯出檔；只用 alphaTab 1.9.0 讀回。`TransposedPitch` 是否被 GP8 採用未確認。
- 沒有重新轉譜：新轉譜的 `exports/input.gp` 會經過同一個 `gp.Write`，應自動是大譜表，但沒有實跑。
- `ScoreView` 載入的 .gp 現在 Piano 有兩行譜；點選第 2 行音符時能否對回 score.json 的音符沒有測（`ScoreView.tsx` 不在本批範圍）。
- 左右手分配沒有人工標註的參考可算準確率，只有上面的分布與交錯數。
- 同一軌同時是大譜表又設移調時，alphaTab 讀 GPIF 只把移調套到第 1 行（`Transpose` 在 `Staves` 之前解析）。
- GP5 沒有踏板與移調；MIDI 不送 CC64。
