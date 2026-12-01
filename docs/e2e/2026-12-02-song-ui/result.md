# 批 3 UI 與接線：移調、調弦、和弦、歌詞、奏法（song-ui）

2026-12-02，分支 `parity/song-ui`（從 `claude/guitarpro-ui` 537b122 開出）。

## 這批做了什麼

- **匯出接上 Codex 寫好但沒接的函式。** GP（`.gp`）、GP5、MusicXML 現在都會寫出：
  - 和弦名稱與和弦圖。
  - 歌詞。
  - Capo。
  - 奏法：推弦四種、滑音六種、搥勾、泛音兩種、揉弦（一般與寬幅）、悶音、延續發聲、死音、鬼音、點弦。
- **新增奏法「寬幅揉弦」（`wide_vibrato`）。** 和一般揉弦同一組，一個音只能選其中一種。
- **HTTP 路由。** 在 `server_windows.go` 的 `Open()` 加了一行 `server.registerSongRoutes(router)`，註冊兩個端點：
  - `POST /api/projects/{project}/review/score/song`：查一個小節的和弦拍點、和弦建議、人聲音符，以及每個音的奏法。
  - `POST /api/projects/{project}/review/score/song/preview`：dry run，回傳每軌逐音的變更摘要。
- **CLI。** 新增 `bandscribe-cli song query|preview <project-dir>`。套用、撤銷、匯出沿用 `bandscribe-cli score edit|undo|export`，JSON 格式和 HTTP 相同。
- **兩個編輯器重寫。** `SongScoreEditor.tsx` 和 `TechniqueEditor.tsx` 都改成「預覽 → 套用 → 復原」：
  - 預覽走 dry run，套用後存成一個修訂，復原呼叫既有的 `/review/score/undo`。
  - 切換模式、軌道和奏法都用圖示按鈕，說明放在 hover 的 `title`。
  - 介面文字全部是繁中，沒有文字膠囊或標籤。
- **新檔案。**
  - `SongEditFlow.tsx`：共用的預覽、套用、復原流程與預覽面板。
  - `songScoreApi.ts`：型別與 API。
  - `songIcons.tsx`：新圖示。
- **測試。** 只加了 `internal/scoreops/lyrics_test.go`，對象是歌詞切分這個解析接縫。

## 實際跑過的流程

測試專案 `a18b002092e397f0`（6 軌樂團曲，219 小節，吉他是 8 弦）複製到 scratchpad，只在複本上操作。

環境：
- 開發用 headless server：`.cache/guidev`，埠 8843，已 gitignore。
- UI harness：`gui/.cache/harness`，已 gitignore，直接掛 `SongScoreEditor` 與 `TechniqueEditor`，打真的後端。
- 在內建瀏覽器操作；截圖見 `ui-transpose-preview.jpg`、`ui-chords-techniques.jpg`。

### GUI（harness 內真實點擊或 DOM click，打真後端）

| 修訂 | 操作 | 預覽顯示 | 結果 |
| --- | --- | --- | --- |
| 7 | 整首移調 +2 | 吉他 2501、貝斯 1728、其他 5181、鋼琴 2321、人聲 1922 個音改變音高；吉他和弦 A5→B5 等 36 個改名 | 套用 |
| 8 | 復原 | — | 第 21 小節第 1 拍由 F♯3（6 弦 14 格）回到 E3（4 弦 2 格） |
| 9 | 吉他移調夾 0→2 | 2501 個音改指法；6 個音移八度；和弦圖更新 | 套用 |
| 10 | 推斷吉他第 41–60 小節和弦 | 新增 28 個（Am7、F、Fmaj7…） | 套用 |
| 11 | 第 41 小節第 1 拍 Fmaj9 改成 Fmaj7，和弦圖 `0 1 2 3 3 -1 -1 -1` | 「Fmaj9 改為 Fmaj7」 | 套用 |
| 12–14 | 貼上歌詞，復原，修正後再貼一次 | 見下方說明 | 套用 |
| 15 | 把「今」改成「君」 | 1 個音改變歌詞 | 套用 |
| 16–31 | 吉他第 41 小節 16 個音逐一標奏法 | 每次 1 個音改變奏法 | 套用 |
| 32 | 範圍清除第 21–22 小節奏法 | 7 個音（原本的推弦） | 套用 |
| 33 | 範圍標悶音，第 43–44 小節 | 64 個音 | 套用 |
| 34 | 人聲第 41 小節第 1 音標寬幅揉弦 | 調色盤只出現揉弦、寬幅揉弦、死音、鬼音 | 套用 |

第 12–14 次修訂的經過：
- 貼上的文字是「響け今この声 Ring-ing bloom 光の中で _ shine on」。
- 第一次（修訂 12）共 15 個音節，但「こ」「の」落在同一拍的兩個人聲音上，因為轉譜在同一拍出了兩個音。
- 復原（修訂 13）後修正規則，再貼一次（修訂 14），這次一拍只放一個音節。

第 16–31 次修訂逐音標的奏法：
- 推弦後放弦（半音）加寬幅揉弦、搥弦、自然泛音、上滑加悶音、死音、鬼音加延續發聲。
- 點弦加預推（全音）、低音滑入加揉弦、勾弦、人工泛音、向低滑出、下滑。
- 預推後放弦（¼ 音）、高音滑入、向高滑出、推弦（兩個全音）。

### CLI（同一個專案）

```
bandscribe-cli song query <proj> --track bass --bar 40
echo '{"operation":"apply-chords","options":{"track_id":"bass","first_bar":40,"last_bar":59}}' | bandscribe-cli song preview <proj> --input -
  → bass 新增 18 個和弦
bandscribe-cli score edit <proj> --input -        (同上 JSON 加 score_hash/revision 34) → 修訂 35
bandscribe-cli song preview <proj> --input cli_capo.json   (bass capo 1)
bandscribe-cli score edit <proj> --input cli_capo.json      → 修訂 36
bandscribe-cli score edit <proj> --score-hash … --revision 36 --operation set_techniques \
  --options '{"track":"bass","note_index":196,"techniques":[{"kind":"slide_in_below"},{"kind":"vibrato"}]}' → 修訂 37
bandscribe-cli score export <proj> … --format gp   → 失敗：exported score failed GP read-back verification
bandscribe-cli score undo / score edit (bass capo 2)  → 修訂 38–42（見下方「發現並修正的 bug」）
```

完整修訂歷史在 `revision-history.json`。

### 匯出與 alphaTab 讀回

做法：
- 修訂 42 用 HTTP `POST …/review/score/export` 匯出 gp、gp5、musicxml、midi。
- 用 node 跑 `@coderline/alphatab` 1.9.0 的 `ScoreLoader.loadScoreFromBytes` 讀回。
- 讀回腳本是 `gui/.cache/harness/readback.mjs`，原始輸出在 `alphatab-readback-rev42.json`。

| 項目 | score.json（應有） | GP | GP5 | MusicXML |
| --- | --- | --- | --- | --- |
| 吉他 capo | 2 | 2 | 吉他 8 弦，GP5 不支援，整軌略過 | 2 |
| 吉他和弦拍數 | 64 | 64 | — | 64 |
| 第 41 小節和弦 | Fmaj7 `0 1 2 3 3 -1 -1 -1` | 相同 | — | 相同 |
| 貝斯 capo、和弦 | 2、18 | 2、18 | 2、18 | 2、18 |
| 人聲歌詞拍數 | 27 | 27 | 27 | 27 |
| 第 41 小節歌詞 | 響 け 君 こ の 声 Ring ing bloom 光 の 中 | 相同（Ring- 帶連字號） | 日文變成 `?`，英文正確 | 相同 |
| 吉他悶音、延續發聲、揉弦 | 73、6、6 | 73、6、6 | — | 73、6、7（寬幅讀成一般） |
| 寬幅揉弦 | 吉他 1、人聲 1 | 讀回 Wide（2） | 人聲讀回 beat vibrato | 讀成一般揉弦 |
| 推弦四種 | 各 1 | bendType 2/4/6/8 各 1 | — | 各 1 |
| 搥勾 | 2 | 2 | — | 0（下一個同弦音不是較高或較低的音，不寫連結） |
| 滑音 6 種 | 各 1 | slideOut 2×2、3、4，slideIn 1、2 | — | 0（alphaTab 不讀 scoop/plop/doit/falloff） |
| 泛音 自然/人工 | 1/1 | 1/1 | — | 1/0 |
| 死音、鬼音、點弦 | 1、1、1 | 1、1、1 | — | 1、1、1 |
| GP 寫入後自我驗證 | — | 通過（`verified: true`） | — | — |

## 發現並修正的 bug

1. **GP 與 MusicXML 寫入器沒有呼叫 Codex 寫的奏法、和弦、歌詞函式。**
   - 原本匯出時這些全部遺失，GP5 只接上了奏法。
   - 修法：在既有寫入器加最小的呼叫點，邏輯留在 `techniques.go` 和 `song_annotations.go`。
   - GP5 的和弦、歌詞、capo 是另外補寫的，放在 `gp5/song_annotations.go`。
2. **MusicXML 和弦全部寫在小節開頭，用 `<offset>` 定位。**
   - alphaTab 只把第一個和弦接到下一拍，讀回 64 個只剩 30 個。
   - 修法：和弦改寫在所屬拍之前，修正後 64/64。
3. **GP 的 capo 沒有寫出（固定寫 0）。**
   - 修法：寫出 capo，讀回驗證時一起算進 capo，對齊 alphaTab `Note.stringTuning`。
4. **換 capo 後 GP 匯出驗證失敗（貝斯 capo 1、2）。**
   - 原因：`tab.Assign` 只依起音分組，所以會把一個音放在同一條弦上還在響的另一個音上；同一拍也可能有兩個音只能放同一條弦。
   - 新增 `separateStrings`，套在 `refinger` 之後，依序處理：
     - 先換到最近、能彈到、而且空著的弦。
     - 沒有空弦時，把前一個音截短到新音開始。
     - 同一拍兩個音搶同一條弦時，把其中一個移八度並標低信心。
   - 結果：同弦重疊從 269 降到 0，修訂 42 的 GP 驗證通過。
   - 預覽會顯示「N 個音被同一條弦上的下一個音截短」，這次是 78 個。
5. **歌詞貼上的兩個問題。**
   - 日文不分詞時整句會落在同一個音上。改成中日韓文字一字一音：小寫假名與「々」併到前一字，標點依開閉方向併到前或後一字，英文仍以空格與連字號分。
   - 同一拍的兩個人聲音會各拿一個音節。改成一拍一個音節，放在最高音。

## 決策

- **預覽改用新的 song preview 端點。** 既有的 `changes` 只有軌道清單，看不出改了什麼；新端點在 dry run 之上加逐軌統計，只讀、不存檔。
- **復原用的是全域修訂復原。** 它撤銷的是最新一次修訂，不一定是這個面板做的那次，提示文字也這樣寫。
- **換調弦會重算全部和弦圖。** 手動改過的和弦圖也會被覆蓋，這是 Codex 原本的設計，我保留，因為移調夾變了、舊圖本來就不對。預覽會列出「更新和弦圖」。
- **GP5 歌詞維持 Windows-1252。** alphaTab 讀 GP5 預設也用 1252，日文寫不進去，所以改用 GP 或 MusicXML。
- **奏法偵測候選只當提示。** 候選要人點「採用」才會寫入，沿用 techdetect 0% precision/recall 的結論。
- **8 弦吉他在 GP5 被略過。** 這是 GP5 格式上限，原本就有警告。

## 沒驗證的

- 元件還沒掛進真正的 `ScoreView` 抽屜。實際操作是在 harness 裡跑的，掛載與桌面版（WebView2）內的操作由 lead 整合後再驗。
- 預設調弦名稱（例如「Standard (E A D G B E)」）來自後端 tunings 清單，是英文，沒有改。
- 移調後部分音的指法跳到高把位，例如 E3 4 弦 2 格移 +2 後變成 6 弦 14 格。這來自 `tab.Assign` 的成本函式，沒有量化，也沒有調整。
- MusicXML 的搥勾、滑音只在「下一個同弦音的音高方向對」時寫成連結。滑入、滑出用 scoop/plop/doit/falloff，alphaTab 不讀，這次只確認了檔案裡有寫出。
- 沒有用 Guitar Pro 本體開啟 GP/GP5 檔確認，只用 alphaTab 讀回。
- 沒有跑 Neo-Aspect 吉他 F1。這批沒有改轉譜。
- `go test` 只跑了 `internal/scoreops`。驗證指令跑的是 `go build ./...` 與 `npm run build`，兩者都通過。
