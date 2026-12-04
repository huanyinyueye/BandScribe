# 左右兩把吉他：依聲道分軌、偵測雙錄（2026-12-04）

吉他分軌（guitar stem）是立體聲時，先看左右聲道裝的是不是兩把不同的吉他：

- **不同段落（split）**：左右彈的東西不一樣（例如左邊刷和弦、右邊彈主旋律）→ 拆成左右兩個聲部，各自轉譜，成為兩軌，依「和弦多、音域低」命名為 rhythm／lead。
- **雙錄（doubled）**：同一段吉他左右各錄一次（搖滾、動畫歌常見）→ 維持一軌，譜面軌道列上加一個雙波形小圖示，滑過顯示「左右雙錄：同一段吉他左右各彈一次，合成一軌」。
- **置中（centered）**：單聲道或只有一把置中的吉他 → 照舊整條轉成一軌。

簡易模式不多問任何問題（自動判斷）；進階模式的專案設定多一列「左右兩把吉他」：自動／一律合成一軌／一律依左右聲道分成兩軌。CLI 對應 `--guitar-parts auto|combined|pan`。

## 做法與決定

沒有開源權重的「多把吉他分離」模型可用（2026-12 查到的 MSS 模型都只分到 guitar 一個 stem），所以不走 audio.cpp 新模型，改用純 Go 的訊號處理（`internal/stereo`，自帶 radix-2 FFT）：

1. STFT（4096 點、hop 1024、Hann），只看 70–5000 Hz。
2. 每個 bin 的 pan 指數 p = (|R|−|L|)/(|R|+|L|)。
3. **側邊存在度**：在有聲的 frame 裡，|p| > 0.4 的那一側占該 frame 能量 ≥ 10% 的比例（Left / Right）。兩側都 < 0.15 → 置中。
4. **雙錄偵測**：左右兩側遮罩後的 onset 包絡（log 頻譜通量）做相關；≥ 0.3 → 雙錄（同樣的節奏同時下刀）。否則兩側都 ≥ 0.15 → split。
5. **分出聲部**：soft logistic 遮罩 1/(1+e^(−8p)) 套在各自那一側的聲道上，ISTFT（overlap-add，用窗平方和正規化）。
6. 每個聲部分別跑 MuScriptor + Basic Pitch，consensus 依聲部各自投票（一個聲部的音不會替另一個聲部背書；跨模型 consensus 規則本身不變），TAB 指法也依聲部各自排。
7. 命名：rhythmness = 24·和弦比例 − 平均音高，差 ≥ 6 才叫 rhythm／lead，否則叫 left／right。兩軌都帶 `split_from_name`，譜面上原有的「合併軌道」按鈕可以一鍵合回一軌。

自行決定的事（照 grilling 的建議答案）：

| 問題 | 決定 |
| --- | --- |
| 判斷是整首一次還是分段？ | 整首一次。分段會讓同一把吉他在譜上跳軌，先求穩。 |
| 雙錄要不要也拆兩軌標「doubled」？ | 不拆。兩軌幾乎一樣只會增加校對量；保留一軌加圖示。 |
| 置中的音（貝斯漏音、單音置中段落）怎麼辦？ | soft 遮罩，各分一半給兩個聲部；consensus 與 TAB 照常。 |
| 簡易模式要不要問？ | 不問，自動。控制項只在進階模式。 |
| 舊的「依音域拆 rhythm/lead」（`--split-guitars`）？ | 保留不動，仍是使用者手動選項；pan 拆分成立時就不再走它。 |

## 測試歌曲

沒有現成、有參考譜、左右分彈兩把吉他的商業歌。實測手上的參考歌全部都是左右雙錄（下表），所以 split 情境用 **GuitarSet**（Zenodo 3371780，CC-BY，逐音標註）自己混：同一位樂手的 comp（伴奏）放左 −0.75、solo（主奏）放右 +0.75，等功率 pan，30 段接成 258.4 秒，參考譜分 rhythm 3699 音、lead 848 音（`.cache/guitarset/songs/split.{wav,json}`，腳本在 scratchpad `dg/make_gs.py`）。整首照一般流程跑：bs_roformer_sw + subroformer 分軌 → 吉他 stem → 本功能。

## 結果一：split 歌的每聲部 note F1（mir_eval，onset 50 ms）

`tools/benchmarks/guitar_split.py .cache/guitarset/songs/split.json <run>`

| 版本 | 全部吉他合計 F1 | 軌 1 vs rhythm | 軌 2 vs lead | rhythm 音落在軌 1 | lead 音落在軌 2 |
| --- | --- | --- | --- | --- | --- |
| 之前：合成一軌（`--guitar-parts combined`） | 0.574 | 0.555（單軌） | 0.152（單軌） | — | — |
| 之前：依音域拆（`--split-guitars`，SplitPitch 55） | 0.574 | 0.355 | 0.106 | 1019 / 2271（45%） | 165 / 369（45%） |
| **之後：自動（偵測 split，依聲道拆）** | **0.660** | **0.627** | **0.791** | 2336 / 2381（98%） | 540 / 634（85%） |

- 拆開後不只歸軌正確，轉譜本身也變好：合計 F1 0.574 → 0.660，lead 正確音數 369 → 634（主奏不再被伴奏和弦蓋掉）。
- 依音域拆在這首歌上幾乎是亂數（兩把吉他音域重疊），這也是當初它只做成手動選項的原因。
- 拆分本身（分析 + ISTFT）在 258 秒的歌上 1.08 秒（manifest `guitar_layout.seconds`）。
- 「依音域拆」那列是用合成一軌那次 run 的音，以 `score.SplitRegister` 同一規則離線拆出（scratchpad `dg/register.py`），不另跑一次轉譜；合計 F1 因此與合成一軌相同。

聲部分離品質（SI-SDR，對 GuitarSet 原始乾聲，`dg/sisdr.py`）：左聲部對 rhythm 22.2 dB、右聲部對 lead 6.2 dB（右聲道本身只有 3.8 dB——lead 在右邊被 rhythm 的 −0.75 pan 漏音蓋過，遮罩把它拉高 2.4 dB）；兩聲部互相串音約 −33 dB。

## 結果二：雙錄偵測

`go run ./tools/stereoprobe <stem>`，都在 1 秒內。參考譜各吉他的 pan 先用 `dg/refpan.py` 量過：每一把吉他的中位 pan 都在 0 附近、左右波形相關只有 0.05–0.16，也就是每把吉他都左右各錄一次——正確答案是 doubled。

| 歌 | 正確答案 | 判斷 | Left | Right | onset 相關 |
| --- | --- | --- | --- | --- | --- |
| GuitarSet split（自混） | split | split ✓ | 0.94 | 0.29 | −0.01 |
| GuitarSet single（comp 置中） | centered | centered ✓ | 0 | 0 | — |
| Neo-Aspect（3 把吉他，全部雙錄） | doubled | doubled ✓ | | | 0.76 |
| Ringing Bloom（3 把，全部雙錄） | doubled | doubled ✓ | | | 0.83 |
| Sing Alive（2 把，全部雙錄） | doubled | doubled ✓ | | | 0.74 |
| Song I am | doubled | doubled ✓ | | | 0.65 |
| Trust in you | doubled | doubled ✓ | | | 0.58 |
| 軌跡（GP 參考 1 把吉他） | doubled | doubled ✓ | | | 0.79 |

8 / 8 正確。雙錄歌走原本的單軌路徑，轉譜結果與之前相同（不拆，只多寫 `stereo_layout`）。

**Song I am 整首實跑（雙錄路徑）**：同一份快取 stem、`--profile balanced --instruments guitar`，自動 vs `--guitar-parts combined` 各跑一次。自動判 doubled（Left 0.59、Right 0.61、onset 相關 0.65，分析 0.88 秒），吉他仍是一軌 `Guitar (combined)`，`stereo_layout=doubled`；兩次的 3735 個吉他音（onset、offset、音高、弦、格）**完全相同**，所以 F1 不變。

## 介面

![split：兩軌 rhythm／lead](01-split-two-tracks.jpg)

GuitarSet split 歌在 guidev（本樹建置）裡打開：軌道列是 Guitar 1 (rhythm) 與 Guitar 2 (lead)，滑過顯示「Standard (E A D G B E) · 3886 音 · 左聲道」／「… 704 音 · 右聲道」。

![doubled：一軌加雙錄圖示](02-doubled-one-track.jpg)

Song I am 自動跑完：吉他維持一軌，軌道列多一個 ≈ 圖示，滑過顯示「左右雙錄：同一段吉他左右各彈一次，合成一軌」。

## 限制

- **同節奏、不同吉他會被當成雙錄**：左右兩把吉他剛好同拍刷不同和弦時 onset 相關高，會判 doubled 合成一軌（跟之前一樣，不會更糟）。進階模式可選「一律依左右聲道分成兩軌」。
- **判斷是整首一次**：前奏雙錄、間奏分彈的歌會整首判成 doubled。
- **置中的內容各分一半**：置中的第三把吉他或漏進吉他 stem 的其他樂器，會在兩軌都出現。
- **局部重轉（區段重新轉譜）仍用合成的吉他 stem**，不分聲部。
- split 的實測只有 GuitarSet 自混一首（木吉他、只有吉他、pan ±0.75），沒有搖滾電吉他左右分彈並有參考譜的真實商業歌；真實混音 pan 更窄時 Right/Left 存在度會下降，可能退回 centered（=之前的行為）。

## 驗證

- `go build ./...` 通過；`npm run build`（gui/）通過；`node tools/i18n/check.mjs` 通過。
- 新字串都走 i18n：`desktop.guitarParts*`、`review.guitarDoubled`、`review.guitarSideLeft/Right`（zh-TW、en 兩份）。
