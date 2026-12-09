# bandscribe-cli 參考

`bandscribe-cli` 和桌面版共用同一套樂譜操作（`internal/scoreops`）與同一個專案資料夾，所以用 CLI 改過的修訂，在桌面版打開同一專案就看得到，反之亦然。這份文件寫給人和 agent：每個子指令的旗標、輸入輸出 JSON、錯誤碼與範例。照著做一首歌的完整流程，見 [agent-skill.md](agent-skill.md)。

## 基本約定

- **輸出：** `score` 和 `projects` 子指令一律在 stdout 印一個 JSON 物件（縮排兩格，UTF-8，不轉義 `<>&`）。`--json` 可以寫但不影響結果。`transcribe` 預設印人讀的摘要，加 `--json` 改印 `manifest.json`，進度行改走 stderr。
- **錯誤：** 失敗時 stdout 不輸出任何東西，stderr 印 `{"error": {...}}`，程序以下表的結束碼結束。
- **小節索引：** 從 0 開始，範圍包含首尾（`--first 0 --last 3` 是前四小節）。GUI 譜面上的小節號是索引 + 1。
- **音符索引：** `note_index` 是該軌 `notes` 陣列裡的位置（整首，不是篩選後的位置）。`low-confidence`、`techniques`、dry-run diff 回傳的都是這個索引，可直接交給 `set_techniques`、`set-lyric`。
- **版本：** 每個專案的修訂由 `score_hash`（`run/score.json` 的 SHA-256）和 `revision`（0 = 轉譜原樣）識別。寫入指令要帶目前版本，版本不符回 `conflict`，錯誤內附目前版本，可直接重試。不在意併發時用 `--latest`。
- **旗標位置：** 專案資料夾可以放在旗標前或後。
- **輸入 JSON：** `--input <file>` 或 `--input -`（stdin）傳一個物件，欄位同 HTTP API（`score_hash`、`revision`、`operation`、`options`、`dry_run`、`track_id`、`first`、`last`、`low_confidence`、`format`、`output`、`bar`）。命令列旗標會覆蓋 JSON 裡的同名欄位。未知欄位會被拒絕。

## 結束碼與錯誤碼

| 結束碼 | `code` | 意義 | agent 該怎麼做 |
| ---: | --- | --- | --- |
| 0 | – | 成功 | |
| 1 | `internal` | 未預期錯誤（I/O、權限、執行環境） | 讀 `message`，通常需要人處理 |
| 2 | `usage` | 旗標或子指令寫錯 | 修正指令 |
| 3 | `no_score` | 專案還沒有 `run/score.json` | 先轉譜 |
| 4 | `invalid` | 操作或選項不合法（範圍超出、未知軌道、鼓軌不能推弦…） | 讀 `message` 修正 `options` |
| 5 | `conflict` | `score_hash`／`revision` 不是目前版本 | 用 `error.current` 重新查詢後重試 |
| 6 | `no_undo` | 沒有可撤銷的修訂 | |
| 7 | `no_changes` | 操作沒有改到任何東西 | 視為已完成 |
| 8 | `not_found` | 專案資料夾或音檔不存在 | 檢查路徑，或先 `projects list` |
| 9 | `export_failed` | 匯出寫檔或讀回驗證失敗 | 換格式，或回報（見「已知限制」） |

```json
{"error": {"code": "conflict", "exit_code": 5, "message": "score or revision changed",
           "current": {"score_hash": "448ed25d…", "revision": 1}}}
```

## projects

專案資料夾的位置與桌面版相同：`--dir`，否則 `BANDSCRIBE_PROJECTS`，否則 `%LOCALAPPDATA%\BandScribe\projects`。

`bandscribe-cli uninstall [--yes]` 列出並刪除 BandScribe 在這台電腦上的資料（`%LOCALAPPDATA%\BandScribe`、舊版留在 `%APPDATA%` 和 `.cache` 的資料、暫存檔），程式資料夾裡的 `Uninstall.cmd` 就是呼叫它。匯出的樂譜和在設定自選的模型資料夾不會刪。

### `projects list [--dir <資料夾>]`

```json
{"projects_dir": "C:\\…\\projects",
 "projects": [{"id": "a18b002092e397f0", "name": "01 - OP - Trust in you", "path": "C:\\…\\a18b002092e397f0",
               "created": "2026-11-21T19:28:43Z", "status": "done", "has_score": true,
               "score_hash": "448ed25d…", "revision": 0, "bar_count": 219, "tracks": 6}]}
```

### `projects create <音檔> [--dir] [--transcribe] [--profile quality|balanced|lightweight] [--instruments a,b] [--root <runtime>]`

建立和桌面版「匯入音檔」相同的專案：ID 是音檔 SHA-256 前 16 碼，音檔存成 `input.<副檔名>`，寫 `project.json`。同一音檔再建立會沿用既有專案（`"created": false`）。加 `--transcribe` 就跑完整轉譜到 `<專案>/run`，同時寫 `config.json`，進度行印在 stderr。轉譜期間不要讓桌面版對同一專案轉譜。

```json
{"id": "a18b002092e397f0", "path": "C:\\…\\a18b002092e397f0", "created": true,
 "transcribed": true, "seconds": 812, "score_hash": "…", "revision": 0, "bar_count": 219, "tracks": 6}
```

### `transcribe <音檔> [--out <資料夾>] [--json] [--profile] [--strict] [--guitar-tuning] [--bass-tuning] [--title] [--no-cache] [--transcriber muscriptor_medium|basic_pitch] [--instruments]`

舊有的轉譜指令，輸出到任意資料夾（不建立專案）。要讓桌面版看到，用 `projects create --transcribe`。這個指令沿用結束碼 1 表示任何失敗。

## score 查詢

所有查詢都讀**目前修訂**。共用旗標：`--track <id>`（`low-confidence`、`techniques`、`render` 可用逗號分隔多軌）、`--first`、`--last`。

### `score summary <專案>`

一次看懂整首：軌道、速度、拍號、段落、反覆、低信心數量。

```json
{"score_hash": "…", "revision": 0, "title": "", "key": {"name": "A major", "fifths": 3, …},
 "bar_count": 219, "duration": 270.32, "low_confidence_bars": 17,
 "tracks": [{"id": "guitar", "name": "Guitar (combined)", "family": "guitar", "kind": "tab",
             "notes": 2501, "low_confidence_notes": 1964, "notes_with_techniques": 0,
             "notes_with_technique_candidates": 0, "tuning": [64,59,55,50,45,40,35,28],
             "tuning_key": null, "capo": 0, "chords": 31}],
 "tempo_map": [{"first": 0, "last": 0, "bpm": 750}, {"first": 1, "last": 1, "bpm": 101.69}, …],
 "meters": [{"first": 0, "last": 0, "numerator": 1, "denominator": 4}, …],
 "sections": [{"bar": 0, "name": "Section 1", "start_time": 0.46}],
 "repeats": [{"bar": 8, "repeat_start": true, "repeat_count": 0, "alternate_endings": []}]}
```

`tempo_map` 把相同 BPM 的連續小節合成一段，`written` 表示該段第一小節有寫速度記號。`meters` 同理。

### `score low-confidence <專案> [--track a,b] [--first] [--last] [--kind all|notes|bars] [--max-conf 0.5] [--sort position|confidence] [--limit 200]`

要人（或 agent）先看的地方。預設列出轉譜雙模型一致性標成低信心（`low_conf`）的音符；`--max-conf x` 改成列出 `conf < x` 的音符。`bars` 是拍點不確定的小節。`--limit 0` 列全部。

```json
{"score_hash": "…", "revision": 0,
 "filter": {"track_id": "guitar", "first": 25, "last": 32, "max_conf": -1, "uses_flag": true},
 "totals": {"notes": 108, "bars": 0, "by_track": {"guitar": {"low": 108, "total": 134}}},
 "worst_bars": [{"bar": 27, "low": 17, "total": 18, "ratio": 0.944}],
 "notes": [{"track_id": "guitar", "note_index": 112, "bar": 25, "pos_q": "0/1", "dur_q": "1/2",
            "onset": 29.59, "pitch": 31, "string": 8, "fret": 1, "conf": 0.45,
            "sources": ["muscriptor_medium"]}],
 "notes_truncated": 105,
 "bars": [{"bar": 6, "start_time": 5.6, "bpm": 127.12, "numerator": 5, "denominator": 8, "confidence": null}]}
```

`pos_q`、`dur_q` 是以四分音符為單位的分數（`"7/2"` = 第 3.5 拍）。`worst_bars` 依低信心音符數排序，最多 10 個。`--kind notes` 省略 `bars`，`--kind bars` 省略 `notes`。

### `score query <專案> [--track <id>] [--first] [--last] [--low-confidence]`

回傳 `score.json` 形狀的完整樂譜（篩選後），欄位定義見 [INTERFACES.md](INTERFACES.md)。資料量大，優先用 `summary`、`low-confidence`。注意篩選後 `notes` 的位置不是 `note_index`。

```json
{"score_hash": "…", "revision": 2, "score": {"schema_version": 1, "bars": [...], "tracks": [...]}}
```

### `score sections <專案>`

```json
{"score_hash": "…", "revision": 0,
 "sections": [{"bar": 0, "name": "Section 1", "start_time": 0.46}],
 "suggestions": [{"bar": 16, "name": "Chorus", "confidence": 0.71}]}
```

`sections` 是目前修訂裡的段落記號；`suggestions` 是偵測結果中帶信心值的建議（舊專案的偵測沒有信心值，會是空陣列）。

### `score techniques <專案> [--track] [--first] [--last] [--limit 200]`

列出有奏法或奏法候選的音符。

```json
{"score_hash": "…", "revision": 3, "total": 1, "notes_truncated": 0,
 "notes": [{"track_id": "guitar", "note_index": 163, "bar": 27, "pos_q": "3/1", "pitch": 72,
            "string": 2, "fret": 6, "techniques": [{"kind": "bend", "quarter_tones": 4}]}]}
```

`candidates` 只在模型給了候選時出現。模型偵測奏法目前 precision／recall 為 0%，不會自動寫進譜。

### `score song <專案> --track <id> --bar <n>`

某軌某小節的調弦、Capo、和弦位置（`chord_slots`）、已有和弦、和弦建議與歌詞目標（人聲軌）。輸出同 `scoreops.SongDetails`：`{score_hash, revision, capo, strings, chord_slots, chords, suggestions, lyrics}`。

### `score chords <專案> --track <id> --first <n> --last <n>`

對範圍重新推和弦，只回傳候選、不改譜：`{score_hash, revision, track_id, candidates: [{bar, pos_q, name, frets?, confidence}]}`。要寫入用 `edit --operation apply-chords` 或 `set-chord`。

### `score history <專案>`

```json
{"score_hash": "…", "revision": 4,
 "history": [{"revision": 4, "operation": "transpose-song", "time": "2026-12-02T…Z",
              "changes": {"tracks": ["bass","guitar"], "bar_count": 219, "note_count_change": 0}}]}
```

## score 編輯

### `score ops`

不需要專案。列出所有操作名稱與選項範例：`{"operations": [{"name": "set-tempo", "options": "{\"first\":0,…}"}]}`。

### `score edit <專案> --operation <名稱> --options '<JSON>' (--score-hash <h> --revision <n> | --latest) [--dry-run]`

套用一個操作，產生新修訂。`--dry-run` 不寫入，回傳可讀的 diff：

```json
{"dry_run": true, "score_hash": "…", "revision": 2, "operation": "set_techniques", "can_undo": true,
 "changes": {"tracks": ["guitar"], "bar_count": 219, "note_count_change": 0},
 "diff": {"summary": "0 bars, 1 tracks, 1 notes changed",
          "metadata": [{"field": "key", "before": {...}, "after": {...}}],
          "bars": [{"bar": 0, "status": "changed",
                    "fields": [{"field": "numerator", "before": 1, "after": 4}]}],
          "tracks": [{"track_id": "guitar", "status": "changed", "notes_before": 2501, "notes_after": 2501,
                      "notes_added": 0, "notes_removed": 0, "notes_changed": 1, "notes_truncated": 0,
                      "fields": [{"field": "tuning", "before": [...], "after": [...]}],
                      "notes": [{"status": "changed", "note_index": 163, "bar": 27, "pos_q": "3/1", "pitch": 72,
                                 "fields": [{"field": "techniques", "before": null,
                                             "after": [{"kind": "bend", "quarter_tones": 4}]}]}]}]}}
```

- `diff.bars[].status`：`changed`／`added`／`removed`，`fields` 用 score.json 的欄位名。
- 音符以「起音時間（毫秒）＋聲部」配對，所以移調顯示成音高改變，不是刪掉再新增。每軌最多列 25 個音符，其餘計入 `notes_truncated`。
- 改拍號會讓後面所有小節的 `start_q` 跟著移動，所以 `bars` 可能比你選的範圍多，這是正確的。

實際寫入（不加 `--dry-run`）回傳 `EditResult`：`{score_hash, revision, operation, changes, can_undo}`，`changes.bar_changes` 含改動小節的前後完整內容。

| 操作 | options | 說明 |
| --- | --- | --- |
| `set-tempo` | `{"first","last","bpm"}` | 20–400 BPM，範圍內每小節寫速度記號 |
| `set-meter` | `{"first","last","numerator","denominator"}` | 分母須為 2 的次方，音符依新長度調整 |
| `split-bar` | `{"first","last"(同 first),"at_beat"}` | 在第 `at_beat` 拍拆開 |
| `merge-bars` | `{"first","last"}` | 合併範圍為一小節 |
| `insert-bars` | `{"first","count","numerator"?,"denominator"?}` | 插在 `first` 之前；`first` 可等於小節數（接在最後） |
| `delete-bars` | `{"first","last"}` | 至少留一小節 |
| `set-section` | `{"first","last","name"}` | 名稱寫在 `first`，範圍內其他段落清除；空字串＝清除 |
| `set-repeat` | `{"first","last","repeat_start","repeat_count","alternate_endings"}` | 次數 0 或 2–127；`alternate_endings` 為位元遮罩（1=第一房、2=第二房…） |
| `clear-bars` | `{"first","last"}` | 清空所有軌在範圍內的音符 |
| `paste-bars` | `{"first","source_first","source_last"}` | 把來源範圍複製到 `first` 起 |
| `set-tuplet` | `{"first","last","track_id","subdivisions"}` | 3、6 或 0（清除） |
| `set_techniques` | `{"track","note_index","techniques"}` 或 `{"track","first_bar","last_bar","techniques"}` | `techniques` 為 `[{"kind","quarter_tones"?}]`，`[]` 清除。種類：bend、bend_release、pre_bend、pre_bend_release、slide_up、slide_down、slide_in_below、slide_in_above、slide_out_up、slide_out_down、hammer_on、pull_off、natural_harmonic、artificial_harmonic、vibrato、palm_mute、ghost_note、let_ring、dead_note、tap。鼓軌不接受弦樂奏法 |
| `transpose-song` | `{"semitones"}` | 全曲移調，TAB 重排指法，彈不到的音移八度並標記 |
| `set-tuning` | `{"track_id","preset"|"strings","capo"?}` | 預設值如 `guitar_drop_d`、`guitar_eb`、`bass_standard`、`bass5_standard`；`strings` 由第 1 弦（最高）起 |
| `set-chord` | `{"track_id","bar","pos_q","name","frets"?,"delete"?}` | `pos_q` 須是 `score song` 回傳的 `chord_slots` 之一 |
| `apply-chords` | `{"track_id","first_bar","last_bar"}` | 寫入推得的和弦 |
| `set-lyric` | `{"track_id","note_index","lyric":{"text","syllabic"?}}` | 人聲軌；`lyric: null` 清除 |
| `paste-lyrics` | `{"track_id","first_bar"?,"last_bar"?,"voice","text"}` | 依音節自動分配 |

### `score undo <專案> (--score-hash --revision | --latest)`

撤銷上一個修訂，本身也是一個新修訂（`operation: "undo"`），可再撤銷。回傳 `EditResult`。

## score 輸出

### `score export <專案> [--output <檔案>] [--format gp|gp5|midi|musicxml] [--score-hash --revision]`

- 有 `--output`（別名 `--out`）：寫到那個路徑，格式預設依副檔名（`.gp`、`.gp5`、`.mid`/`.midi`、`.musicxml`/`.xml`），資料夾不存在會建立。
- 沒有 `--output`：和桌面版一樣寫到 `<專案>/corrections/<score_hash>/`（GP 修訂版叫 `corrected.gp`，桌面版審譜會讀它；其他叫 `revision-<n>.<副檔名>`）。
- 沒給版本就用目前修訂；給了版本但已過期回 `conflict`。
- GP 寫完會讀回驗證，不一致回 `export_failed`。

```json
{"score_hash": "…", "revision": 3, "format": "gp", "path": "C:\\…\\agent-r3.gp", "bytes": 400341}
```

### `score render <專案> [--first] [--last] [--track a,b] [--output x.png]`

把一段小節畫成 PNG 給 agent 看圖確認：TAB 軌畫弦線與格數，其他軌畫鋼琴捲簾；藍色是一般音符、橘色是低信心，紫色字母是奏法（b 推弦、/ \ 滑音、h p 搥勾、~ 揉弦、PM、x 悶音、<> 泛音、T 點弦、LR、g 鬼音）。上方列出小節索引、速度（`q=190`）、拍號、段落、反覆、`?`（拍點低信心）。預設畫 `--first` 起 8 小節，沒給輸出路徑時寫到 `corrections/<score_hash>/render-r<修訂>-bars-<首>-<尾>.png`。單張寬度上限 16000 px。

```json
{"score_hash": "…", "revision": 4, "path": "C:\\…\\r4-verse.png", "first": 25, "last": 30,
 "tracks": ["vocals","guitar","bass"]}
```

這是診斷用的圖，不是正式排版：沒有五線譜記號、符桿、連結線，文字只支援 ASCII（中文段落名會顯示成 `?`）。要看正式樂譜仍需在桌面版用 alphaTab。不用 alphaTab 是因為它在 Node 產 PNG 要額外的原生繪圖套件，而桌面版不附 Node；用 WebView2 離屏排版則需要整個 GUI 執行環境。這個 PNG 用 Go 標準函式庫與 `golang.org/x/image` 產生，CLI 單獨就能用。

## GUI 功能與 CLI 對照

| GUI（HTTP） | CLI |
| --- | --- |
| 專案列表 `GET /api/projects` | `projects list` |
| 匯入音檔 `POST /api/projects` ＋轉譜 `POST …/run` | `projects create <音檔> --transcribe`、`transcribe` |
| 讀譜 `GET …/review/score` | `score query`、`summary`、`low-confidence`、`techniques` |
| 段落 `GET …/review/score/sections` | `score sections` |
| 修訂、撤銷、歷史 `POST …/review/score/{edit,undo}`、`GET …/history` | `score edit`、`undo`、`history` |
| 匯出修訂 `POST …/review/score/export` | `score export`（可指定 `--output`） |
| 和弦、歌詞側欄 | `score song`、`score chords`、`edit set-chord / apply-chords / set-lyric / paste-lyrics` |
| （無）PNG 預覽 | `score render` |

還沒有 CLI 的 GUI 功能（2026-12-02）：選區重新辨識（`review/region/*`）、新增審譜軌、分軌覆寫後重跑、參考譜比對（`reference`、`analyze`、`alignment`）、舊版逐小節修正（`corrections/{track}/{bar}`）、PDF 與樂譜匯入、模型安裝與診斷、貢獻包。伴奏輸出與各樂器設定由其他批的 CLI 補上。

## 已知限制

- 推弦等奏法存進修訂、`render` 畫得出來，但 2026-12-02 的 GP、GP5、MusicXML 匯出還沒寫出奏法（匯出端掛鉤未接）。
- `transpose-song` 偶爾把兩個同時發聲的貝斯音排在同一條弦（實測 Trust in you bar 133），GP 讀回驗證因此失敗（`export_failed`）；GP5、MusicXML、MIDI 不受影響。
- `transpose-song` 改調號名稱時沒有同步更新 `key.tonic`。
