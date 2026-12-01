# 批 8：Guitar Pro 記譜細項（gp-checklist）E2E 紀錄

2026-12-02，分支 `parity/gp-checklist`，從 `claude/guitarpro-ui`（537b122）開出。完整功能清單見 `docs/plans/2026-12-02-gp-checklist.md`。

## 做了什麼

**資料模型**（`internal/score/notation.go`）
- 音符上的記號放在 `marks`：力度、漸強／漸弱、文字、左右手指法、倚音。
- 倚音存成「和主音相差幾個半音」，整首移調、換調弦時會跟著主音走。
- 保持音沿用既有的 `flags`（`tenuto`），和斷音、重音放在同一處。
- 小節上的記號放在 `marks`：反覆跳躍記號、延長記號、漸快／漸慢。
- 小節插入、刪除時，這些記號跟著小節一起移動。

**修訂操作**（`internal/scoreops/notation.go`）
- 共 9 個：`set-dynamic`、`set-hairpin`、`set-articulations`、`set-fingering`、`set-grace`、`set-note-text`、`set-fermata`、`set-directions`、`set-tempo-change`。
- CLI（`bandscribe-cli score edit`）和 HTTP（`POST …/review/score/edit`）走同一套程式，都支援 dry-run、撤銷和修訂歷史。

**匯出**：邏輯寫在各匯出器新增的 `notation.go`，既有 writer 只加掛點。
- GP：
  - Beat 加上 `Dynamic`、`Hairpin`、`FreeText`、`GraceNotes`，倚音另外插成一拍。
  - Note 加上 `LeftFingering`、`RightFingering`，保持音寫 Accent 旗標 16。
  - MasterBar 加上 `Directions`、`Fermatas`。
  - 速度自動化加上 `Text`（rit.／accel.），並設成 `Linear`。
  - read-back 驗證也會比對倚音。
- GP5：
  - 力度改寫音符的 velocity，效力延續到下一個力度記號。
  - 指法寫音符旗標 0x80，倚音寫成音符效果。
  - 文字寫在拍上，反覆跳躍記號寫進檔頭的方向表。
- MusicXML：
  - `<dynamics>`、`<wedge>`、`<fermata>`、`<grace>`、`<tenuto>`、`<fingering>`／`<pluck>`、`<words>`。
  - `<segno>`、`<coda>`，再加上 `<sound>` 的 dacapo、dalsegno、fine、tocoda。

**順手修的既有問題**
- MusicXML 原本沒有輸出 `score-instrument`，alphaTab 讀回時每軌都變成鋼琴（program 0）。
- 連帶影響：吉他、貝斯的指法被當成鋼琴編號，差了一號。補上之後，三種格式的指法都正確。

**介面**
- 新增 `gui/src/NotationMarksEditor.tsx`、`NotationMarksEditor.css`、`notationIcons.tsx`，還沒掛到畫面上，掛法見最後一節。
- 元件只放圖示，說明寫在 hover。
- 用一頁臨時 harness 渲染過一次，截圖是 `editor-harness.png`，harness 截完就刪了。

## 實際跑了什麼

**環境**
- 測試專案：把 `C:\Users\kidney\.cache\bandscribe\projects\a18b002092e397f0` 複製到 scratchpad 的 `gp-checklist/projects/`，只動這份副本。
- 歌曲：219 小節，6 軌（人聲、8 弦吉他、鋼琴、其他、4 弦貝斯、鼓）。

**1. 套用記號**
- 用 `run_ops.sh` 逐一呼叫 `bandscribe-cli score edit <project> --input -`，每次帶上當時的 `score_hash` 和 `revision`。
- 成功 28 次：修訂 1 → 28。完整紀錄在 `ops.log`。
- 四個故意送錯的請求都被拒絕，錯誤訊息正確：
  - 鼓加指法 → `fingering is not used on drum tracks`
  - 指定的位置沒有音 → `no note starts at bar 30 position 1/3`
  - Segno 重複 → `segno is already in bar 32`
  - 貝斯倚音超出音域 → `grace pitch 10 cannot be played on this tuning`

**2. 匯出**
- 指令：`bandscribe-cli score export <project> --format gp|gp5|musicxml|midi --out …`
- 四種格式都成功。GP 的 read-back 驗證通過；倚音也列入比對，驗證沒通過的話匯出會直接失敗。

**3. alphaTab 讀回**
- 在 node 用 `gui/node_modules` 的 alphaTab 1.9.0 跑 `readback.mjs`（`ScoreLoader.loadScoreFromBytes`），讀第 30–37 小節（0 起算 29–36）。
- 再用 `check.py` 逐項比對，產生下表。
- 下表的小節號從 1 起算（m31 就是 0 起算的 bar 30）。

| 項目 | GP | GP5 | MusicXML |
| --- | --- | --- | --- |
| 力度 吉他 m31 pp | ✓ PP | –（8 弦吉他不在 GP5） | ✓ PP |
| 力度 吉他 m33 fff | ✓ FFF | – | ✓ FFF |
| 力度 貝斯 m31 mf | ✓ MF | ✓ MF | ✓ MF |
| 力度 鼓 m31 ff | ✓ FF | ✓ FF | ✓ FF |
| 力度 鋼琴 m31 p | ✓ P | ✓ P | ✓ P |
| 漸強 吉他 m32 | ✓ Crescendo | – | ✓ Crescendo |
| 漸弱 鼓 m34 | ✓ Decrescendo | ✗ 格式沒有 | ✓ Decrescendo |
| 延長記號 m34 第 2 拍（長） | ✓ 960 ticks, Long | ✗ 格式沒有 | ✓ 960 ticks, Long |
| 倚音 吉他 m33（4 弦空弦） | ✓ BeforeBeat [50] | – | ✓ BeforeBeat（吉他譜高八度記譜，讀回 62） |
| 倚音 貝斯 m32 正拍 | ✓ OnBeat [41] | ✓ OnBeat [41] | ✓ OnBeat（高八度記譜，53） |
| 倚音 鼓 m33（flam） | ✓ [38] | ✓ [38] | ✓ [38] |
| 倚音 鋼琴 m32 | ✓ [62] | ✓ [62] | ✓ [62] |
| 保持音 吉他 m34 | ✓ | – | ✓ |
| 保持音 鋼琴 m31 | ✓ | ✗ 格式沒有 | ✓ |
| 文字 吉他 m32 | ✓「? 輕刷 light strum」 | – | ✓「輕刷 light strum」 |
| 文字 貝斯 m34 | ✓「? slap 重一點」 | ◐「? slap ???」（cp1252 無中文） | ✓「slap 重一點」 |
| 文字 鼓 m33 | ✓ | ✓ | ✓ |
| Segno m33 | ✓ | ✓ | ✓ |
| To Coda m41 | ✓ DaCoda | ✓ | ✓ |
| D.S. al Coda m61 | ✓ DaSegnoAlCoda | ✓ | ◐ 讀成 DaSegno |
| Coda m62 | ✓ | ✓ | ✓ |
| Fine m219 | ✓ | ✓ | ✓ |
| rit. m34 | ✓ 文字＋Linear | ✗ 格式沒有 | ◐ 檔案裡有，讀回時被同拍的「?」蓋掉 |
| accel. m36 | ✓ 文字＋Linear | ✗ 格式沒有 | ✓ |
| 左手指法 吉他 食指 | ✓ | – | ✓ |
| 右手指法 吉他 p | ✓ | – | ✓ |
| 左手指法 吉他 無名指 | ✓ | – | ✓ |
| 左手指法 鋼琴 1（拇指） | ✓ | ✓ | ✓ |
| 左手指法 貝斯 中指 | ✓ | ✓ | ✓ |
| 右手指法 貝斯 i | ✓ | ✓ | ✓ |

**合計**
- GP：30/30。
- MusicXML：28/30，兩項是 alphaTab 讀取端的限制，詳見最後一節。
- GP5：30 項中有 16 項讀得出來。其餘不是這批的錯誤，原因有兩種：
  - 吉他是 8 弦，GP5 最多 7 弦，既有的匯出器會整軌略過（有警告）。
  - 漸強漸弱、延長記號、保持音、漸快漸慢是 GP5 格式本身沒有的記號。

**4. 倚音跟著移調**
- 先套 `transpose-song {semitones: 2}`，匯出 MusicXML 和 GP5 後讀回，再用 `score undo` 撤銷。
- 結果：
  - 吉他倚音 62 → 64（MusicXML）。
  - 鋼琴 62 → 64。
  - 貝斯 41 → 43（GP5）、53 → 55（MusicXML）。
  - 鼓維持 38。

**5. HTTP**
- 用 `.cache/guidev`（gitignored）在 127.0.0.1:8818 起後端，`BANDSCRIBE_PROJECTS` 指向副本。
- 跑過的請求：
  - `GET …/review/score`：看得到 `marks`。
  - `POST …/edit`，dry-run：`set-directions` 回傳 bar_changes，沒有寫入。
  - `POST …/edit`：`set-fermata` 寫入修訂 29。
  - `POST …/undo`：產生修訂 30，延長記號移除。
  - 用舊的 revision 送出：回 `score or revision changed`。

**6. 沒有記號時輸出不變**
- 用 HEAD（537b122）和本分支分別編譯 CLI，各自匯出原始專案（修訂 0）。
- GP、GP5、MIDI 逐 byte 相同。
- MusicXML 只多了 `score-instrument` 這幾行。

**7. 建置**
- `go build ./...` 通過。
- `go vet` 對 score、scoreops、export 都通過。
- `gui/` 的 `npx tsc --noEmit` 和 `npm run build` 通過。

## 決策

- **倚音存成音程，不存弦和品。** 這樣整首移調、換調弦（Codex 的 `transpose-song`、`set-tuning`）不會留下錯的品位。匯出時再依調弦決定放哪條弦：主音那條弦放得下就放，否則換到品位最低的弦。
- **CLI 可以用 `fret` 指定倚音，但只在 TAB 軌、而且只限主音同一條弦。** 內部仍換算成音程存。
- **力度、文字、保持音用 `bar`＋`pos_q` 指定時，會套用到該位置的整個和弦。** 指法和倚音建議用 `note_index` 或加 `pitch`，只套到單一個音。
- **延長記號、反覆跳躍記號、漸快漸慢記在小節上，全曲各軌共用**，和 Guitar Pro 的 MasterBar 一樣。
- **有幾個情況，存檔仍可載入，只是匯出時跳過：**
  - 改拍號後，延長記號落在小節外。
  - 移調後，倚音超出音域或指板。
  - 原因：如果讀檔時當成錯誤，整份譜會打不開。
- **漸快、漸慢在 GP 裡的寫法：** 加在該小節的速度自動化（Text＋Linear）。如果那個小節沒有自動化，就用當時的速度補一個。這批不去推算目標速度。
- **GP5 遇到力度記號，改用記號決定 velocity，取代轉譜出來的值。** 從第一個記號開始，一直到下一個記號；沒有任何力度記號的軌道，輸出完全不變。
- **指法的寫法依樂器而不同：**
  - 吉他、貝斯：MusicXML 左手寫 T、1–4（食指是 1），右手寫 p i m a c。
  - 鍵盤：寫 1–5（拇指是 1）。
  - 鼓：拒絕指法。
- **Slash 記譜、八度記號、封閉和弦、依跳躍記號播放、音量／Pan 自動化這批不做。** 原因寫在功能清單。

## 沒有驗證到的

- **GUI 元件還沒掛進 ScoreView。** 依檔案擁有規則，由主 agent 整合。這次只在臨時 harness 截過圖，沒有在桌面 app 裡點按鈕實際送出修訂；修訂流程是另外用 curl 打 HTTP 驗的。
- **沒有用 Guitar Pro 8 本體開啟匯出檔**，只用 alphaTab 讀回。GP8 能不能接受 Linear 的速度文字和 `Fermata/Length=0.5` 沒有確認。
- **MusicXML 只用 alphaTab 讀回，沒有用 MuseScore 確認。** alphaTab 的限制有兩個：
  - `<sound dalsegno>` 只分得出 D.S.，分不出 al Coda。
  - 同一拍有兩個 `<words>` 時只留最後一個，所以 rit. 被低信心的「?」蓋掉。
- **既有問題，不是這批造成的。** 在 HEAD（537b122）上也重現：先 `transpose-song +2` 再匯出 GP，read-back 驗證失敗（`exported score failed GP read-back verification`）。這次的倚音移調測試因此改用 MusicXML 和 GP5 驗證。
- **`merge-bars`、`split-bar` 會整段重建小節，可能把小節記號丟掉。** 這個情況沒有測。
- **沒有 Neo-Aspect 的 F1 回歸。** 這批沒改轉譜，只改記譜和匯出。

## 介面掛載方式（給主 agent）

```tsx
import NotationMarksEditor from './NotationMarksEditor';
// 在改音側欄、TechniqueEditor 旁邊：
<NotationMarksEditor projectId={id} version={reviewVersion} trackId={track.id} trackKind={track.kind}
  keyboard={track.family === 'piano'} bar={selectedBar} barMarks={score.bars[selectedBar].marks}
  selection={barSelection /* {first,last} 0 起算，可省略 */}
  note={selected && { index: selected.index, pos_q: selected.pos_q, flags: selected.flags, marks: selected.marks }}
  disabled={saving} onBusy={setSaving} onSaved={reloadScore} />
```

## 檔案

- `run_ops.sh`、`apply.sh`：套用全部記號的 CLI 指令。
- `ops.log`：每個操作回傳的修訂號。
- `readback.mjs`、`check.py`：alphaTab 讀回和逐項比對。`check.py` 讀 `rb_<格式>.json`，這裡存成 `readback_<格式>.json`。
- `readback_gp.json`、`readback_gp5.json`、`readback_musicxml.json`：第 30–37 小節的讀回結果。
- `table.md`：`check.py` 的原始輸出。
- `editor-harness.png`：元件截圖。上面是吉他，下面是鼓：鼓沒有指法列，倚音只有正拍選項。
