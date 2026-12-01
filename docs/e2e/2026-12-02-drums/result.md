# 批 7 鼓：信心偏低的原因、鼓譜記譜、鼓擊修訂（2026-12-02）

分支 `parity/drums`（從 `claude/guitarpro-ui` 537b122 開出）。測試專案是 `a18b002092e397f0`（〈Trust in you〉，6 軌）的複本，放在 session scratchpad 的 `drums-work/projects/`，沒有碰原始資料夾和主 checkout。

## 1. 鼓的信心為什麼只有 31%

### 這個 31% 是什麼

GUI 軌道列上的百分比是「低信心音比例」（`ScoreView.tsx` 的 `rr-low`）。原專案鼓軌 1799 個音裡有 554 個低信心，約 30.8%。

### 原因

鼓由 MuScriptor 和 ADTOF 兩個模型投票（`transcription.VoteDrums` → `combine`）：

| 來源 | 原本的信心 | 結果 |
| --- | --- | --- |
| 兩個模型都抓到 | 0.6 + 0.4 × 平均 | 一定 ≥ 0.8 |
| 只有 MuScriptor | 1.0 × 0.45（MuScriptor 不輸出信心，固定 1.0） | 一定是 0.45，低於 0.5 |
| 只有 ADTOF | ADTOF 激活值 × 0.35 | 最多 0.35，一定低於 0.5 |

所以「低信心比例」其實就是「兩個模型不一致的比例」。不管 ADTOF 多有把握，只要另一個模型沒抓到就一律標成低信心。

### 兩個模型哪裡不一致（真實歌曲，沒有參考譜）

`tools/drumagree.py` 比較 raw MuScriptor 和 raw ADTOF：

- 時間沒有系統性偏差：ADTOF 比 MuScriptor 平均早 10 ms，誤差在 ±20 ms 內。容許值 30 ms 或 50 ms、有沒有校正位移，一致率都是 0.700。
- 兩模型類別 F1：0.823。各類：大鼓 0.963、小鼓 0.934、Hi-hat 0.654、通鼓 0.637、鈸 0.793。
- 不一致的主要是 Hi-hat：
  - MuScriptor 在大鼓或小鼓的位置多寫一個 Hi-hat：55 + 49 次。
  - ADTOF 單獨抓到的 Hi-hat：80 次。
  - 疊音鈸 30 下全是低信心。ADTOF 只有一個「鈸」類，MuScriptor 的疊音鈸幾乎都沒配對到。

### 參考譜

兩份參考 GP 都沒有鼓軌：Neo-Aspect 只有 3 軌吉他，Ringing Bloom 是 3 吉他加 1 貝斯，Sing Alive 和 Song I am 也只有吉他。所以**沒辦法對真實鼓譜量 onset／類別 F1**。

替代做法是做一份精確的合成參考：
1. 把這首歌 final 的 1816 個鼓擊用 alphaTab 的離線合成器加 Sonivox GM 鼓組渲染成音檔（`synth/render.mjs`）。
2. 用 `bandscribe-cli transcribe … --instruments drums --profile balanced` 轉譜。
3. 和渲染用的鼓擊比對，容許 50 ms，貪婪一對一配對。

合成音色很乾淨，也沒有分軌滲音，數字只能說明趨勢，不能代表真實錄音。

| 合成參考（1816 下） | onset F1 | 類別 F1 | 鼓件 F1 | 大鼓 | 小鼓 | Hi-hat | 通鼓 | 鈸 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| MuScriptor raw | 0.935 | 0.896 | 0.875 | 0.985 | 0.949 | 0.871 | 0.589 | 0.824 |
| ADTOF raw | 0.946 | 0.941 | 0.847 | 0.992 | 0.977 | 0.925 | 0.772 | 0.869 |
| 投票後（全部音） | 0.935 | 0.925 | 0.903 | 0.987 | 0.977 | 0.906 | 0.755 | 0.846 |

各來源的低信心音實際上有多準（類別正確率）：

| 來源 | 數量 | 正確率 |
| --- | --- | --- |
| 兩模型一致 | 1499 | 0.999 |
| 只有 MuScriptor | 247 | 約 0.37（大鼓 0.44、小鼓 0.60、Hi-hat 0.35） |
| 只有 ADTOF，激活值 ≥ 0.5 | 91 | 約 0.93 |
| 只有 ADTOF，激活值 < 0.5 | 73 | 約 0.67 |

### 修正

只有 ADTOF 抓到的鼓擊，直接用 ADTOF 的激活值當信心，不再乘 0.35（`internal/transcription/consensus.go` 的 `drumSecondaryOnly = 1.0`，只影響鼓）。MuScriptor 單獨抓到的鼓擊仍然是 0.45，因為它們真的有六成以上是錯的。

| | 改前 | 改後 |
| --- | --- | --- |
| 合成參考：低信心比例（score.json） | 20.8% | 16.0% |
| 合成參考：低信心音的正確率（越低代表標得越準） | 0.552 | 0.444 |
| 合成參考：高信心音的正確率 | 0.999 | 0.995 |
| 合成參考：嚴格模式（刪掉低信心）onset F1 | 0.904 | 0.934 |
| 合成參考：嚴格模式類別 F1 | 0.903 | 0.931 |
| 合成參考：嚴格模式各類 F1 | 大 0.978／小 0.939／HH 0.889／通 0.536／鈸 0.843 | 大 0.991／小 0.967／HH 0.911／通 0.715／鈸 0.877 |
| 真實歌曲（只轉鼓重跑）：低信心比例 | 30.8%（555/1801） | 22.4%（404/1801） |

音符本身沒有變，只有信心值變了：沒有開嚴格模式時，F1 前後相同。剩下約 22% 的低信心，主要是兩個模型對 Hi-hat 和疊音鈸真的有分歧，應該交給人審。要再往下降，需要比 ADTOF 五類更細的第二意見（區分疊音鈸、開合 Hi-hat）；這次沒有做。

執行的指令：

```
bandscribe-cli-base transcribe synth/synth-drums.wav --out synth/run-base --profile balanced --instruments drums
bandscribe-cli-fix  transcribe synth/synth-drums.wav --out synth/run-fix  --profile balanced --instruments drums
bandscribe-cli-base transcribe projects/a18b…/input.flac --out real-drums-base --profile balanced --instruments drums
bandscribe-cli-fix  transcribe projects/a18b…/input.flac --out real-drums-fix  --profile balanced --instruments drums
python tools/drumeval.py synth/truth.json synth/run-base     # 以及 run-fix、drumgroups.py、drumscale.py
```

合成音檔的轉譜時間：MuScriptor 15.6 s，ADTOF 3.1 s。

## 2. 鼓譜記譜

新增 `internal/drumkit` 套件，存放預設鼓組，三種匯出共用：

- **鼓組對照：** GM 鼓組 18 個鼓件，包括大鼓、第二大鼓、小鼓、邊擊、閉合／開放／腳踏 Hi-hat、五個通鼓、碎音鈸 ×2、疊音鈸、疊音鈸鈴、中國鈸和水鈸。
  - 每個鼓件記錄譜線位置（照 GP7 的鼓組）、符頭、手或腳，以及止音用的 GP 奏法編號。
  - 40、41、59 這三個鍵沒有獨立的鼓件，分別歸到 38、43、51。
- **使用者自訂對照：** 讀 `instrumentsettings.Instrument.DrumMap`，在轉譜時套用（原本就有，這次沒有改）。
- **手腳分聲部：** 手在第 1 聲部（符桿朝上），腳在第 2 聲部（大鼓、第二大鼓、腳踏 Hi-hat）。
  - 從參考譜匯入的鼓（`imported_drums`）保留原本的聲部。
  - 匯出時把每一下的長度截到同聲部下一擊為止，並對齊該拍的格線。原因：一個從三連音拍吸附到正拍的鼓擊，原本長度是 1/3 拍，第 191 小節的手聲部因此多出 3/8 拍，GP5 拒絕匯出。這是真實發生的 bug，`internal/drumkit/drumkit_test.go` 的回歸測試先確認會失敗，修正後才通過。
- **奏法：**
  - 鬼音：共用 `ghost_note` 奏法。
  - 重音、強重音：共用 articulation flags。
  - Flam：note flag `flam`。
  - 止音：note flag `choke`，只有碎音鈸、疊音鈸、中國鈸和水鈸可以用。

各格式的寫法：

| | GP7 | GP5 | MusicXML |
| --- | --- | --- | --- |
| 兩個聲部 | Voice 1／2 | 雙聲部 | `<voice>` 1／2 加 `<backup>` |
| 鬼音 | `AntiAccent` | ghost flag | 加括號的符頭 |
| 重音 | `Accent` | accent flag | `accent`／`strong-accent` |
| Flam | BeforeBeat 裝飾音拍 | grace note effect | 加斜線的 `<grace>` |
| 止音 | 鈸的 choke 奏法（94–98） | staccato | staccato |

修改共用匯出器時，每個檔案只加最小的呼叫點，邏輯都放在新檔 `drums.go`。GP 讀回驗證（`verify.go`）也改用奏法編號，並把 flam 的裝飾音算進去。

## 3. 修訂操作、HTTP、CLI

- 修訂操作 `set-drum-note`（`internal/scoreops/drums.go`）可以改一下鼓擊（`note_index`）、多下（`note_indexes`），或一段小節（`first_bar`／`last_bar`，可以加 `from_piece`）的鼓件和奏法。
  - 會檢查的錯誤：止音只限鈸、鬼音不能同時有重音、同一位置不能有重複的鼓件、不能用在非鼓軌。
  - 換鼓件時會清掉 `low_conf`。
- HTTP：
  - `GET /api/projects/{project}/review/score/drums[?track_id=]` 回傳鼓組和各鼓件的擊數、奏法數、低信心數。
  - 編輯走共用的 `POST …/review/score/edit`，`operation` 設為 `set-drum-note`。
- CLI：
  - `bandscribe-cli drums kit <project-dir> [--track drums]`
  - `bandscribe-cli drums set <project-dir> --track drums (--notes 3,5 | --first N --last M [--from-piece hihat_open]) [--piece ride] [--ghost true] [--accent none|accent|marcato] [--flam true] [--choke true] [--dry-run]`
  - 也可以用 `bandscribe-cli score edit --operation set-drum-note`。

### 在複本專案上實際執行的修訂（CLI）

| revision | 指令 | 結果 |
| --- | --- | --- |
| 1 | `--notes 14 --choke true` | 第 21 小節碎音鈸止音 |
| 2 | `--notes 16 --flam true` | 小鼓 flam |
| 3 | `--notes 21 --ghost true` | 小鼓鬼音 |
| 4 | `--notes 13 --accent marcato` | 大鼓強重音 |
| 5 | `--notes 1092 --piece ride_bell` | 疊音鈸改成鈸鈴 |
| 6 | `--notes 33 --piece hihat_pedal` | 開放 Hi-hat 改成腳踏 |

另外試了錯誤情況和預覽：
- 小鼓加止音：exit 1，訊息是「only crash, ride, china and splash cymbals can be choked」。
- 有重音的音加鬼音：exit 1。
- 第 24–28 小節開放 Hi-hat 換成閉合（`--dry-run`）：`note_count_change 0`，沒有存檔。

HTTP（dev backend `.cache/guidev`，port 8871）：
- `GET …/drums` 回傳 18 個鼓件、revision 6。
- `POST …/edit` 把第 14 下加上重音：回到 revision 7。
- 用舊的 revision 再送一次：409。
- 不存在的鼓件 `cowbell`：400。
- `POST …/undo`：revision 8，重音確實拿掉了，止音還在。

### 匯出後用 alphaTab 1.9.0 讀回（`readback.mjs`）

在 revision 6 用 `bandscribe-cli score export` 匯出四種格式，都成功。GP 讀回驗證通過，GP5 每個聲部都填滿小節。

| 讀回 | GP7 | GP5 | MusicXML | 改前的匯出器（同一份 revision 6） |
| --- | --- | --- | --- | --- |
| 第 1 聲部（手）／第 2 聲部（腳） | 1302／497 | 1302／497 | 1302／497 | 1799／0 |
| 有兩個聲部的小節 | 148／219 | 148 | 148 | 0 |
| 鬼音 | 1 | 1 | 1 | GP 0、GP5 1、XML 0 |
| 強重音 | 1 | 1 | 1 | 1 |
| Flam 裝飾音拍 | 1 | 1 | 1 | 0 |
| 止音 | 1（碎音鈸 choke 奏法） | 1（staccato） | 1（staccato） | 0 |

各鼓件擊數（GP7 讀回；三種格式總數都是 1799 下）：

| 鼓件 | 擊數 |
| --- | --- |
| 大鼓 | 494 |
| 小鼓 | 356 |
| 閉合 Hi-hat | 538 |
| 開放 Hi-hat | 114 |
| 腳踏 Hi-hat | 3 |
| 高音通鼓 | 9 |
| 中音通鼓 | 88 |
| 落地通鼓 | 24 |
| 碎音鈸 | 139（其中 1 下止音） |
| 疊音鈸 | 29 |
| 疊音鈸鈴 | 1 |
| 中國鈸 | 4 |

## 4. GUI 元件（尚未掛載）

`gui/src/DrumNoteEditor.tsx`（`DrumNoteEditor.css`、`drumIcons.tsx`）是獨立元件。

- **鼓件按鈕：** 用小鼓譜上的符頭位置當圖示，滑過會顯示鼓件名稱、手或腳，以及全曲擊數和低信心數。
- **奏法按鈕：** 鬼音、重音、強重音、Flam、止音，都是圖示按鈕。
- **小節範圍：** 有選取小節時，先點要替換的鼓件，再點新的鼓件。

用暫時的 vite 測試頁接 dev backend 實際點過：
- 加重音後存成 revision 9。
- 在第 1–2 小節做替換，顯示「這段小節沒有可替換的鼓擊」（這首歌從第 16 小節才有鼓）。

截圖：`drum-editor.jpg`。

## 決定

- 鼓件存在 `Pitch`（GM 鍵）。止音和 flam 用 note flag，不新增 `TechniqueKind`。這樣 MIDI 和舊的匯出器不用改。
- 匯出器裡的鬼音只在**鼓軌**由鼓的 hook 寫入。之後如果有人把通用奏法（`gpTechniques`、MusicXML `writeTechniqueNotehead`）接到所有軌，鼓軌要跳過鬼音，不然 GP 會寫出兩個 `AntiAccent`。
- MusicXML 和 GP5 沒有止音記號，改用 staccato 表示。GP7 自己的止音符號也是 staccato 的位置。

## 沒有驗證的

- 沒有真實鼓譜，所以沒有真實 onset／類別 F1。上面的 F1 都是合成音色的數字。
- 沒有在桌面版（MyGO 原生面板）或已掛載的 `ScoreView` 裡看過兩聲部鼓譜和元件。
- MIDI 匯出沒有加 flam 前打和止音的縮短。
- 把我們匯出、含 flam 的 GP 再匯入成可編輯譜時，`editableScoreImport.ts` 會因為有裝飾音而拒絕匯入。
- 填充段偵測（批 7 計畫的一項）沒有做。
- 專案複本的 score.json 沒有用新的信心規則重跑完整 6 軌，只重跑了鼓。
- 沒有跑 Neo-Aspect 吉他 F1 回歸。這次只改了鼓專用的分支：`drums=true` 時才使用 `drumSecondaryOnly`。
