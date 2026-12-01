# 批 6：AI native CLI 驗收

2026-12-02，Windows 11，分支 `parity/cli`（從 `claude/guitarpro-ui` 537b122 開出）。測試專案是 `a18b002092e397f0`（01 - OP - Trust in you，6 軌、219 小節）的複本，放在 scratchpad 的 `parity-cli/projects/`，複製後刪掉複本裡的 `corrections/`，從修訂 0 開始。原始資料夾與主 checkout 都沒有寫入。

## 做了什麼

| 項目 | 檔案 |
| --- | --- |
| `score summary`：軌道、tempo map、拍號區段、段落、反覆、低信心數量 | `cmd/bandscribe/score_query.go` |
| `score low-confidence`：依軌道（可多軌）與小節範圍篩選，附信心值、`note_index`、最差小節、低信心小節；`--max-conf`、`--sort`、`--kind`、`--limit` | 同上 |
| `score techniques`、`score song`、`score chords`、`score ops` | `score_query.go`、`score.go` |
| `score sections` 改成同時回傳目前修訂的段落與偵測建議（舊版只回建議，這個專案的偵測沒有信心值，所以永遠是空的） | `score_query.go` |
| `score export --output`（別名 `--out`），格式依副檔名推斷；沒帶版本時用目前修訂（舊版沒帶 `score_hash` 一律失敗）；回傳絕對路徑與大小 | `score.go` |
| `score edit --dry-run` 回傳可讀 diff：小節欄位前後、各軌增刪改音符數、最多 25 個音符的欄位變化（以起音時間＋聲部配對，移調顯示為音高改變） | `internal/scoreops/diff.go`（`Preview`、`Describe`、`Operations`） |
| `--latest`、專案路徑可放在旗標前後 | `score.go` |
| 穩定錯誤碼與結束碼，錯誤一律是 stderr 的 `{"error":{code,exit_code,message}}`；衝突附 `current` 版本 | `score_errors.go` |
| `score render`：純 Go 產 PNG（TAB 格數＋鋼琴捲簾、低信心橘色、奏法記號、速度拍號段落），不需要瀏覽器 | `internal/render/png.go` |
| `projects list`、`projects create <音檔> [--transcribe]`，與桌面版同一個專案資料夾與 ID 規則 | `cmd/bandscribe/projects.go` |
| 文件 | `docs/CLI.md`、`docs/agent-skill.md` |

共用檔案只動了 `cmd/bandscribe/main_windows.go` 一個分派：`if args[0] == "projects" { return projectsCommand(ctx, args[1:]) }`。`internal/gui/server_windows.go` 沒動，沒有新增 HTTP 路由。

## 實際執行

環境：`BANDSCRIBE_AUDIOCPP`、`BANDSCRIBE_BSDSP`、`BANDSCRIBE_BSINFER` 指向主 checkout，`PATH` 前置 `D:\Music\BandScribe\bin`。

1. **agent 式完整操作**（腳本 `parity-cli/session.sh`，逐字輸出貼在 [agent-skill.md](../../agent-skill.md) 的「實際操作紀錄」）：
   `projects list` → `summary` → `low-confidence --kind bars` → `low-confidence --track guitar --sort confidence` → `render` → `set-meter` dry-run 再套用 → 用過期版本寫入得到 `conflict`（結束碼 5，附目前版本）→ `set-tempo` → `set_techniques` dry-run 再套用 → 對鼓軌推弦得到 `invalid`（結束碼 4）→ `transpose-song` dry-run 再套用 → `render` → 匯出四格式 → `history` → `undo` → 匯出 GP。
2. **錯誤路徑**：不存在的專案 `not_found`／8、未知子指令 `usage`／2、`--kind nope` `usage`／2、未知操作 `invalid`／4、`render --last 600` `invalid`／4、`--output x.txt` 無格式 `usage`／2、移調後 GP 讀回失敗 `export_failed`／9。
3. **alphaTab 讀回**（`gui/node_modules/@coderline/alphatab`，`ScoreLoader.loadScoreFromBytes`）與 MIDI 位元組檢查。
4. **GUI 端確認**：`.cache/guidev`（gitignore）在 `127.0.0.1:8836` 開 HTTP 後端，`BANDSCRIBE_PROJECTS` 指向複本。`GET …/review/score/history` 回傳修訂 4 與四筆歷史，`GET …/review/score?track_id=guitar&first=27&last=27` 看得到推弦（移調後音高 70）。在內建瀏覽器開審譜頁：修訂 4 時桌面端 `POST …/corrections/export` 回 500（就是下面的 GP 移調問題），頁面退回原始轉譜；CLI `score undo` 到修訂 5 後重開，審譜頁顯示 4/4、♩=190。截圖：[gui-revision-5.jpg](gui-revision-5.jpg)。
5. **轉譜**：`projects create input.flac --dir fresh --transcribe --profile balanced`，結果見下方「轉譜」。

## 數字

| 指標 | 修訂 0（原轉譜） | agent 修正後 |
| --- | ---: | ---: |
| `summary` 速度區段數 | 182 | 1（全曲 190 BPM） |
| `summary` 拍號區段數 | 69 | 46 |
| GP 讀回速度變化次數 | 788 | 1 |
| GP 讀回 4/4 小節數／拍號種類 | 147／12 | 170／10 |
| 前奏 0–24 小節速度範圍 | 76–750 BPM | 190 BPM |
| 拍點低信心小節（0–40） | 5（6、8、9、14、23） | – |
| 吉他 25–32 小節低信心音符 | 108／134 | – |

匯出讀回（修訂 3 的 GP；修訂 4 的其他格式）：

| 檔案 | 修訂 | 大小 | alphaTab 讀回 |
| --- | ---: | ---: | --- |
| `agent-r3.gp` | 3 | 400,341 B | 6 軌、219 小節、19,540 音、速度 1 次（190）、bar 0–1 為 4/4、Section 1 |
| `agent.gp5` | 4 | 196,113 B | 219 小節、15,737 音、速度 190、4/4 小節 170 |
| `agent.musicxml` | 4 | 7,573,579 B | 219 小節、19,540 音、速度 1 次 |
| `agent.mid` | 4 | 116,992 B | alphaTab 不讀 MIDI；檢查標頭 format 1、7 軌、960 tpq，速度事件 1 個（190.0）、拍號事件 46 個（與 `summary` 的 46 段相符） |
| `agent.gp` | 4 | – | `export_failed`，見下方 |

PNG：[render-r0-intro.png](render-r0-intro.png)（修正前前奏，速度與拍號逐小節亂跳）、[render-r4-verse.png](render-r4-verse.png)（修正後 25–30 小節，bar 27 有紫色 `b` 推弦）。

## 轉譜

`bandscribe-cli projects create projects/a18b002092e397f0/input.flac --dir fresh --transcribe --profile balanced --root D:\Music\BandScribe` 建立新專案並以目前分支的管線轉譜（含批 1 的速度與拍號後處理），結束碼 0，耗時 16 分 49 秒（GPU 同時被其他平行 agent 使用）。

| | 舊轉譜（修訂 0） | 本次 CLI 轉譜 |
| --- | ---: | ---: |
| 小節數 | 219 | 215 |
| 速度區段 | 182 | 1（189.99 BPM） |
| 拍號區段 | 69 | 2（1/4 弱起 + 4/4） |
| 拍點低信心小節 | 17 | 24 |
| 吉他音符／低信心 | 2,501／1,964 | 2,498／1,961 |

接著 `projects list --dir fresh` 列出 `status: done`、修訂 0；`score low-confidence --kind bars` 列出 24 個小節（10–20、48、52、104、127、159–183、209–214）；`score export --output out/fresh.gp` 得 411,402 B，alphaTab 讀回 215 小節、20,028 音、速度 1 次（190）、1/4 ×1 + 4/4 ×214。也就是新管線轉出來的譜，agent 不必再修前奏速度，CLI 流程的重點會轉到低信心小節。

## 決策

- **錯誤碼表**：1 internal、2 usage、3 no_score、4 invalid、5 conflict、6 no_undo、7 no_changes、8 not_found、9 export_failed。`score`／`projects` 的錯誤在子指令內輸出並 `os.Exit`，不改 `main()`；`transcribe` 維持舊行為（任何失敗都是 1）。
- **寫入仍要求版本**，`--latest` 是明確的退路；唯讀指令（`song`、`chords`、`export`）沒帶版本就用目前修訂。
- **dry-run diff 只在 CLI 輸出**（`scoreops.Preview`），HTTP 的 dry-run 形狀不變，避免動到 GUI 正在用的回應。GUI 要用時可直接呼叫同一個函式。
- **`score render` 不用 alphaTab**：alphaTab 在 Node 輸出 PNG 需要額外原生繪圖套件，桌面包也不附 Node；WebView2 離屏渲染需要整個 GUI 執行環境。改用 Go 畫診斷圖（TAB 格數＋鋼琴捲簾），能確認節奏、音高、指法、低信心與奏法，但不是正式排版，文字只支援 ASCII。正式譜面仍要開 GUI。
- **`projects create` 直接寫 `<專案>/run`**，不走桌面版的 staging／publish（那段在 `internal/gui`，沒有匯出）。文件註明轉譜期間不要讓桌面版對同一專案轉譜。
- 測試：沒有新增。這批是 CLI 黏合與輸出格式，依規則不寫測試；行為以真實專案驗證。

## 沒有驗證／發現的問題

- **移調後 GP 匯出失敗（非本批檔案）**：`transpose-song` 在 bar 133 把同時發聲的貝斯 pitch 29（4 弦 5 格）和 30（4 弦 6 格）排在同一條弦，GP 讀回時連結線歸屬錯位，`gp.Write` 驗證失敗。GP5、MusicXML、MIDI 不受影響。修正應在 `internal/scoreops/song.go` 的重排指法（同一時刻不能重複用弦），留給移調那批。
- **移調沒更新 `key.tonic`**：A major → G major 後 `tonic` 仍是 9（`song.go`）。
- **奏法沒有進匯出檔**：推弦在修訂、HTTP、`render` 都看得到，但 GP／GP5／MusicXML 都沒有寫出（GP 加推弦前後檔案大小完全相同，MusicXML 沒有 `<bend`），Codex 的 `internal/export/*/techniques.go` 仍未接進 writer。
- **GP5 讀回少音**：同一修訂 GP 19,540 音、GP5 15,737 音，未追查（GP5 匯出既有行為）。
- **MusicXML 段落**：alphaTab 讀回第 0 小節段落文字為空字串，GP 為 `Section 1`，未追查。
- 前奏只統一了拍號與速度，沒有用耳朵確認 0–24 小節的小節線與原音對齊；`set-meter` 讓這 25 小節涵蓋的譜面長度變了，原音拍點 `beat_times` 被清掉。
- 還沒有 CLI 的 GUI 功能：選區重新辨識、新增審譜軌、分軌覆寫重跑、參考譜比對、舊版逐小節修正、PDF／樂譜匯入、模型安裝、貢獻包（列在 `docs/CLI.md`）。伴奏輸出與樂器設定由其他批補 CLI。
- 沒有做 MCP stdio server（計畫列為選用）。
- 計畫文件的進度表沒有更新，避免和平行的其他批衝突，由整合者填。

## 建置

- `go build ./...`：通過。
- `npm run build`（`gui/`）：通過。
