---
name: bandscribe-cli
description: 用 bandscribe-cli 把一首錄音轉成團譜並校對：轉譜、找低信心處、修速度與拍號、標奏法、移調、匯出 Guitar Pro／MusicXML／MIDI，並畫 PNG 自己看。使用者要 agent 修譜、查譜、匯出，或說「前奏速度亂跳」「標推弦」「降兩個半音」時使用。
---

# BandScribe CLI 操作守則

完整的旗標與 JSON 形狀在 [CLI.md](CLI.md)。這份是流程與判斷。

## 原則

1. **先讀再改。** 每次改之前先 `score summary`／`low-confidence`／`techniques`，從回傳的 `score_hash` 與 `revision` 帶入下一個寫入指令。
2. **先 dry-run。** 每個 `score edit` 先加 `--dry-run` 看 `diff.summary` 與受影響的小節、音符；數字跟預期不符（例如只想改 1 個音卻改了 300 個）就不要套用。
3. **看結束碼，不要猜。** `5 conflict` 用 `error.current` 重新查詢後重試；`4 invalid` 讀 `message` 修正選項；`7 no_changes` 當成已完成；`9 export_failed` 換格式並告訴使用者。
4. **索引從 0 開始。** 使用者說的「第 1 小節」是 `--first 0`。
5. **音符用 `note_index`。** 只從 `low-confidence`、`techniques`、dry-run diff 拿，不要從 `score query` 篩選後的陣列位置推。
6. **奏法只寫你有把握的。** 模型偵測奏法目前不可信，不要自動大量寫入；使用者指定或你從音高與前後文能確定時才寫。
7. **改完畫圖確認。** `score render` 把改動範圍畫成 PNG，打開來看，再匯出。
8. **不要寫入原始專案以外的地方。** 匯出路徑用使用者指定的位置，否則留在專案的 `corrections/`。

## 流程

```text
projects list / projects create <音檔> --transcribe
  → score summary                       # 速度、拍號、段落是否合理
  → score low-confidence --kind bars    # 拍點不確定的小節
  → score low-confidence --track X --first a --last b --sort confidence
  → score render --first a --last b     # 看圖
  → score edit --dry-run … → score edit …   # 修速度、拍號、小節
  → score edit set_techniques …         # 標奏法
  → score edit transpose-song / set-tuning   # 移調、換調弦
  → score render → score export --output …
  → score history                       # 回報做了什麼；必要時 score undo
```

### 判斷速度與拍號有沒有問題

- `summary.tempo_map` 有很多一小節長的段落、出現 300 BPM 以上或 60 以下，或 `meters` 在前奏出現 1/8、1/4、5/8 這類單小節拍號，通常是前奏沒有鼓、拍點追蹤失敗。
- 把 `tempo_map` 各段依小節數加總，找出佔最多小節的 BPM（例如 188／190／194 → 全曲取 190）。只有在持續好幾小節、聽得出的變速處才保留第二個速度。
- 拍號先統一成主拍號（多數流行搖滾是 4/4），只在使用者確認或證據持續時才保留其他拍號。

### 回報給使用者

列出每個修訂（`history`）、匯出檔路徑、還沒處理的低信心小節，以及任何 `export_failed`。

## 實際操作紀錄（2026-12-02，Trust in you 複本）

以下是對一份真實轉譜專案（6 軌、219 小節）的完整操作，輸出經裁剪。`$H` = `448ed25d2f9012b76192104e3bae06f11f0f4f8004fb8409aaab530ea9ebfe47`。

```text
$ bandscribe-cli projects list --dir projects
{"id": "a18b002092e397f0", "name": "01 - OP - Trust in you", "revision": 0, "bar_count": 219, "tracks": 6, "status": "done"}

$ bandscribe-cli score summary projects/a18b002092e397f0
bars 219 tempo spans 182 meter spans 69 low-confidence bars 17
tempo_map[:6] [{"first":0,"last":0,"bpm":750},{"first":1,"last":1,"bpm":101.69},{"first":2,"last":2,"bpm":223.89},
               {"first":3,"last":3,"bpm":140.63},{"first":4,"last":4,"bpm":76.27},{"first":5,"last":5,"bpm":374.88}]
meters[:4] [{"first":0,"last":0,"numerator":1,"denominator":4},{"first":1,"last":1,"numerator":2,"denominator":4},…]
first 4/4 run: [{'first': 25, 'last': 32, 'numerator': 4, 'denominator': 4}]
most common BPM (bars): [(188, 88), (194, 40), (190, 29)]
```

判斷：前奏 0–24 小節速度在 76–750 BPM 之間亂跳、拍號混雜；主體是 188–194 BPM 的 4/4。決定前奏統一 4/4、全曲 190 BPM。

```text
$ bandscribe-cli score low-confidence projects/a18b002092e397f0 --kind bars --first 0 --last 40
low-confidence bars: [(6, 127.12, '5/8'), (8, 101.69, '4/8'), (9, 375.26, '1/8'), (14, 132.35, '3/4'), (23, 96.77, '2/4')]

$ bandscribe-cli score low-confidence projects/a18b002092e397f0 --track guitar --first 25 --last 32 --sort confidence --limit 3
{"notes": 108, "bars": 0, "by_track": {"guitar": {"low": 108, "total": 134}}}
[{"track_id":"guitar","note_index":112,"bar":25,"pos_q":"0/1","dur_q":"1/2","onset":29.59,"pitch":31,"string":8,"fret":1,"conf":0.45,"sources":["muscriptor_medium"]}, …]
worst_bars [{"bar":27,"low":17,"total":18,"ratio":0.944},{"bar":30,"low":17,"total":17,"ratio":1},…]

$ bandscribe-cli score render projects/a18b002092e397f0 --first 0 --last 15 --track guitar,bass,drums --output out/r0-intro.png
…\out\r0-intro.png

$ bandscribe-cli score edit projects/a18b002092e397f0 --dry-run --score-hash $H --revision 0 --operation set-meter --options '{"first":0,"last":24,"numerator":4,"denominator":4}'
219 bars, 6 tracks, 1028 notes changed
{"bar":0,"status":"changed","fields":[{"field":"beat_times","before":[0.46,0.54],"after":[]},{"field":"numerator","before":1,"after":4},{"field":"written_tempo","before":null,"after":true}]}
[('vocals', 44), ('guitar', 110), ('piano', 267), ('other', 468), ('bass', 56), ('drums', 83)]

$ bandscribe-cli score edit projects/a18b002092e397f0 --score-hash $H --revision 0 --operation set-meter --options '{"first":0,"last":24,"numerator":4,"denominator":4}'
{"revision": 1, "operation": "set-meter", "can_undo": true} bars changed: 219

# 故意用舊版本再寫一次，示範衝突處理
$ bandscribe-cli score edit projects/a18b002092e397f0 --score-hash $H --revision 0 --operation set-tempo --options '{"first":0,"last":218,"bpm":190}'
exit=5
{"error": {"code": "conflict", "current": {"score_hash": "448ed25d…", "revision": 1}, "exit_code": 5, "message": "score or revision changed"}}

$ bandscribe-cli score edit projects/a18b002092e397f0 --score-hash $H --revision 1 --operation set-tempo --options '{"first":0,"last":218,"bpm":190}'
{"revision": 2, "operation": "set-tempo"} bars changed: 219

$ bandscribe-cli score summary projects/a18b002092e397f0
tempo_map [{"first":0,"last":218,"bpm":190,"written":true}] meter spans 46 meters[:2] [{"first":0,"last":32,"numerator":4,"denominator":4},{"first":33,"last":34,"numerator":2,"denominator":4}]

# 第 28 小節（索引 27）吉他最高音標成全音推弦（note_index 由 low-confidence --max-conf 1.01 --limit 0 取得）
$ bandscribe-cli score techniques projects/a18b002092e397f0 --track guitar --first 27 --last 27
{"notes": [], "total": 0, …}

$ bandscribe-cli score edit projects/a18b002092e397f0 --latest --dry-run --operation set_techniques --options '{"track":"guitar","note_index":163,"techniques":[{"kind":"bend","quarter_tones":4}]}'
[{"track_id":"guitar","status":"changed","notes_changed":1,"notes":[{"status":"changed","note_index":163,"bar":27,"pos_q":"3/1","pitch":72,
  "fields":[{"field":"techniques","before":null,"after":[{"kind":"bend","quarter_tones":4}]}]}]}]

$ bandscribe-cli score edit projects/a18b002092e397f0 --score-hash $H --revision 2 --operation set_techniques --options '{…note_index 163, bend 4…}'
{"revision": 3, "operation": "set_techniques"} ['guitar']

$ bandscribe-cli score export projects/a18b002092e397f0 --output out/agent-r3.gp
{"format": "gp", "revision": 3, "bytes": 400341}

# 錯誤示範：鼓軌不接受推弦
$ bandscribe-cli score edit projects/a18b002092e397f0 --latest --dry-run --operation set_techniques --options '{"track":"drums","note_index":0,"techniques":[{"kind":"bend","quarter_tones":4}]}'
{"error": {"code": "invalid", "exit_code": 4, "message": "invalid score operation: technique \"bend\" is not supported on drums tracks"}}
exit=4

$ bandscribe-cli score edit projects/a18b002092e397f0 --score-hash $H --revision 3 --operation transpose-song --options '{"semitones":-2}' --dry-run
0 bars, 5 tracks, 13653 notes changed, metadata changed
[{"field":"key","before":{…,"name":"A major","fifths":3},"after":{…,"name":"G major","fifths":1}}]
{"status":"changed","note_index":0,"bar":15,"pos_q":"31/8","pitch":43,"fields":[{"field":"fret","before":0,"after":3},{"field":"pitch","before":45,"after":43},{"field":"string","before":5,"after":6}]}

$ bandscribe-cli score edit projects/a18b002092e397f0 --score-hash $H --revision 3 --operation transpose-song --options '{"semitones":-2}'
{"revision": 4, "operation": "transpose-song"} ['bass', 'guitar', 'other', 'piano', 'vocals']

$ bandscribe-cli score render projects/a18b002092e397f0 --first 25 --last 30 --track vocals,guitar,bass --output out/r4-verse.png

$ bandscribe-cli score export projects/a18b002092e397f0 --output out/agent.gp
exit=9
{"error": {"code": "export_failed", "exit_code": 9, "message": "exported score failed GP read-back verification"}}

$ bandscribe-cli score export projects/a18b002092e397f0 --output out/agent.gp5
{"format": "gp5", "revision": 4, "bytes": 196113}
$ bandscribe-cli score export projects/a18b002092e397f0 --output out/agent.musicxml
{"format": "musicxml", "revision": 4, "bytes": 7573579}
$ bandscribe-cli score export projects/a18b002092e397f0 --output out/agent.mid
{"format": "midi", "revision": 4, "bytes": 116992}

$ bandscribe-cli score history projects/a18b002092e397f0
[(4, 'transpose-song'), (3, 'set_techniques'), (2, 'set-tempo'), (1, 'set-meter')]
```

GP 在移調後讀回驗證失敗：agent 照守則改交 GP5／MusicXML／MIDI，並回報使用者。要 GP 時可 `score undo` 回到移調前（修訂 5），再匯出：

```text
$ bandscribe-cli score undo projects/a18b002092e397f0 --score-hash $H --revision 4
{'revision': 5, 'operation': 'undo', 'can_undo': True} ['bass', 'guitar', 'other', 'piano', 'vocals']
$ bandscribe-cli score export projects/a18b002092e397f0 --format gp
…\corrections\448ed25d…\corrected.gp  revision 5  400341 bytes
```

之後在桌面版打開同一專案，審譜畫面顯示修訂 5：每軌 4/4、♩=190。
