# 第 3 項｜單模型吉他去八度與調弦下限

- `internal/symbolic/parts.go` 共用 `DropPowerChordOctaves` 的起音窗。全曲單模型吉他依聲部分開辨識強力和弦，只刪信心低於 `cfg.LowConfidence` 的根音八度。`internal/symbolic/symbolic.go` 在共識之後、分軌活動過濾之前套用，原始音符與共識快取照常寫出。
- 指定調弦（含自訂弦）時，用 TAB 同一份調弦加上 capo 推出最低實音，在辨識根音前排除不可能的低音。自動調弦沿用 TAB 的推定時點。`internal/pipeline/transcribe_windows.go` 在 MuScriptor pitch vote 之後呼叫共用規則，維持雙模型共識、救回、區域重轉錄與既有 raw／診斷檔的順序。
- `tools/benchmarks/eval_band_logic.py` 用固定分軌、基準拍點與 raw 偵測重播，不重新跑模型。正式 CLI 從產品 Go 樹建置，基準以 `084f7b3` binary 產生。lightweight 的 Sing Alive 與 Song I am. 已重新用 HTDemucs 產生六軌，加入 `.cache/eval-e/runs/base-ht`。矩陣其餘 WAV 沿用既有資料。

mir_eval 採起音容差 50 ms、相同 MIDI 音高、一對一配對。乾淨集為 Neo、Ringing、Sing Alive 的前 225 秒。Song I am. 的驗收指標為召回。信心分箱與刪音門檻依整張吉他譜，包含附加五線譜。

正式 CLI 驗證進行中，下表逐步補入已完成的結果。

## 消融（lightweight，固定 HTDemucs 分軌）

| 變體 | Neo | Ringing | Sing Alive | Song I am. | 四曲合計 | 乾淨集 | Neo 30–90 秒 | Ringing 貝斯 | Song I am. 召回 | 判定 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 第 2 項 | 0.5224 | 0.5703 | 0.5178 | 0.4408 | 0.5214 | 0.5877 | 0.4875 | 0.8363 | 0.7709 | 比較起點 |
| 直接去八度 | 0.5385 | 0.5833 | 0.5297 | 0.4428 | 0.5330 | 0.6018 | 0.5083 | 0.8363 | 0.7570 | 召回退步 |
| 僅調弦下限 | 0.5224 | 0.5703 | 0.5178 | 0.4408 | 0.5214 | 0.5877 | 0.4875 | 0.8363 | 0.7709 | 等同原 TAB |
| 直接刪低信心音 | 0.4743 | 0.3982 | 0.4092 | 0.4002 | 0.4195 | 0.4625 | 0.4367 | 0.8363 | 0.4079 | F1、召回退步 |
| 調弦下限＋直接去八度 | 0.5635 | 0.5823 | 0.5526 | 0.4628 | 0.5485 | 0.6175 | 0.5318 | 0.8363 | 0.7645 | 召回退步 |
| 三項硬過濾 | 0.4924 | 0.3969 | 0.4259 | 0.4087 | 0.4295 | 0.4738 | 0.4495 | 0.8363 | 0.4004 | F1、召回退步 |
| 僅去低信心八度 | 0.5333 | 0.5763 | 0.5263 | 0.4459 | 0.5292 | 0.5961 | 0.5048 | 0.8363 | 0.7687 | 達標 |
| 調弦下限＋去低信心八度 | 0.5495 | 0.5781 | 0.5372 | 0.4594 | 0.5391 | 0.6061 | 0.5217 | 0.8363 | 0.7709 | 採用 |

balanced 沿用現有 MuScriptor 去八度時點。重播中各吉他 F1 與貝斯 F1 均維持第 2 項。直接刪低信心音是在分軌活動過濾之後、量化之前。八度保留門檻沿用既有的低信心設定。

## 四曲同分軌比較

| 設定 | 樂曲／範圍 | 基準 F1 | 第 2 項 F1 | 第 3 項重播 F1 | 第 3 項 CLI F1 | 召回（基準 → 第 2 項 → 第 3 項 CLI） |
| --- | --- | --- | --- | --- | --- | --- |
| balanced | Neo-Aspect | 0.6851 | 0.6987 | 0.6987 | 0.6988 | 0.7622 → 0.8018 → 0.8018 |
| balanced | Ringing Bloom | 0.7831 | 0.7932 | 0.7932 | 0.7930 | 0.7283 → 0.7445 → 0.7443 |
| balanced | Sing Alive | 0.6340 | 0.6463 | 0.6463 | 0.6463 | 0.6085 → 0.6344 → 0.6344 |
| balanced | Song I am. | 0.5204 | 0.5247 | 0.5247 | — | 0.8298 → 0.8469 → — |
| balanced | 四曲合計 | 0.6729 | 0.6833 | 0.6833 | — | 0.7120 → 0.7366 → — |
| balanced | 乾淨集合計 | 0.7683 | 0.7817 | 0.7817 | — | 0.7627 → 0.7906 → — |
| balanced | Neo 30–90 秒 | 0.8034 | 0.8070 | 0.8070 | 0.8070 | 0.8691 → 0.8783 → 0.8783 |
| balanced | Sing Alive 0–225 秒 | 0.8489 | 0.8687 | 0.8687 | 0.8687 | 0.8207 → 0.8556 → 0.8556 |
| balanced | Ringing 貝斯 | 0.7713 | 0.8100 | 0.8100 | 0.8100 | 0.7395 → 0.8143 → 0.8143 |
| lightweight | Neo-Aspect | 0.5178 | 0.5224 | 0.5495 | 0.5495 | 0.5944 → 0.6143 → 0.6173 |
| lightweight | Ringing Bloom | 0.5652 | 0.5703 | 0.5781 | 0.5780 | 0.5580 → 0.5696 → 0.5626 |
| lightweight | Sing Alive | 0.5146 | 0.5178 | 0.5372 | 0.5372 | 0.5538 → 0.5629 → 0.5598 |
| lightweight | Song I am. | 0.4402 | 0.4408 | 0.4594 | 0.4594 | 0.7661 → 0.7709 → 0.7709 |
| lightweight | 四曲合計 | 0.5177 | 0.5214 | 0.5391 | 0.5391 | 0.5893 → 0.6013 → 0.5985 |
| lightweight | 乾淨集合計 | 0.5834 | 0.5877 | 0.6061 | 0.6061 | 0.6204 → 0.6345 → 0.6310 |
| lightweight | Neo 30–90 秒 | 0.4879 | 0.4875 | 0.5217 | 0.5217 | 0.5812 → 0.5851 → 0.5890 |
| lightweight | Sing Alive 0–225 秒 | 0.6853 | 0.6890 | 0.7139 | 0.7139 | 0.7527 → 0.7647 → 0.7603 |
| lightweight | Ringing 貝斯 | 0.6909 | 0.8363 | 0.8363 | 0.8363 | 0.5677 → 0.8068 → 0.8068 |

### Raw 音符與分軌

| 設定 | 歌曲 | Dettato 吉他／貝斯 | MuScriptor 吉他（原／+1／−1）／貝斯 | 同分軌及 raw |
| --- | --- | --- | --- | --- |
| balanced | neo | 7487／1688 | 4515／5498／5643／1676 | 相同 |
| balanced | ringing | 7842／1691 | 4654／5777／5663／2511 | 相同 |
| balanced | singalive | 7525／1589 | 4550／6495／5512／1435 | 相同 |
| balanced | songiam | 5360／1286 | 4487／5762／4486／1084 | 相同 |
| lightweight | neo | 9192／2497 | —／—／—／— | 相同 |
| lightweight | ringing | 11226／2247 | —／—／—／— | 相同 |
| lightweight | singalive | 10690／4757 | —／—／—／— | 相同 |
| lightweight | songiam | 8293／2168 | —／—／—／— | 相同 |

| Lightweight | 排除低於調弦下限 | 去低信心根音八度 | raw 檔逐位元一致 |
| --- | --- | --- | --- |
| neo | 654 | 884 | 是 |
| ringing | 729 | 952 | 是 |
| singalive | 861 | 1045 | 是 |
| songiam | 680 | 618 | 是 |

### 附加譜的 GP／MusicXML 讀回

| 設定 | 歌曲 | GP 音高／起音 | MusicXML 音高／起音 | `?` 起音（兩格式） |
| --- | --- | --- | --- | --- |
| balanced | neo | 189／189 | 189／189 | 139／139 |
| balanced | ringing | 45／45 | 45／45 | 31／31 |
| balanced | singalive | 68／68 | 68／68 | 58／58 |
| lightweight | neo | 192／192 | 192／192 | 104／104 |
| lightweight | ringing | 120／120 | 120／120 | 65／65 |
| lightweight | singalive | 79／79 | 79／79 | 43／43 |
| lightweight | songiam | 16／16 | 16／16 | 12／12 |

<details>
<summary>信心分箱</summary>

| 設定 | 樂曲／範圍 | ROC AUC | <0.30 | 0.30–0.50 | 0.50–0.75 | 0.75–0.90 | ≥0.90 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| balanced | Neo-Aspect | 0.6565 | 350／36.9% | 517／48.9% | 237／48.9% | 1598／58.7% | 2107／73.1% |
| balanced | Ringing Bloom | 0.7615 | 442／52.3% | 603／74.6% | 251／69.3% | 1301／85.8% | 2405／94.5% |
| balanced | Sing Alive | 0.6096 | 248／16.1% | 407／55.3% | 105／47.6% | 1231／67.6% | 2657／72.0% |
| balanced | Song I am. | 0.6319 | 570／11.4% | 433／27.9% | 174／20.1% | 1188／43.9% | 1797／46.7% |
| balanced | 四曲合計 | 0.6483 | 1610／28.9% | 1960／53.5% | 767／48.9% | 5318／64.1% | 8966／73.2% |
| balanced | 乾淨集合計 | 0.7066 | 940／42.3% | 1426／64.7% | 559／60.3% | 3742／75.5% | 6454／87.7% |
| balanced | Neo 30–90 秒 | 0.6754 | 81／44.4% | 99／66.7% | 46／78.3% | 323／70.3% | 350／87.4% |
| balanced | Sing Alive 0–225 秒 | 0.7698 | 148／25.7% | 306／71.9% | 71／66.2% | 843／91.6% | 1942／94.9% |
| balanced | Ringing 貝斯 | 0.8501 | 43／2.3% | 235／34.5% | 16／31.2% | 245／80.0% | 1067／94.8% |
| lightweight | Neo-Aspect | 0.6929 | 854／27.5% | 1583／41.6% | 2188／63.7% | 4／100.0% | 0／— |
| lightweight | Ringing Bloom | 0.6323 | 1065／39.6% | 1954／60.2% | 2379／67.6% | 2／100.0% | 0／— |
| lightweight | Sing Alive | 0.6103 | 850／34.1% | 1715／51.2% | 2666／57.5% | 0／— | 0／— |
| lightweight | Song I am. | 0.6133 | 882／18.4% | 1580／32.7% | 1939／39.3% | 0／— | 0／— |
| lightweight | 四曲合計 | 0.6326 | 3651／30.4% | 6832／47.3% | 9172／57.7% | 6／100.0% | 0／— |
| lightweight | 乾淨集合計 | 0.6560 | 2513／37.0% | 4781／56.0% | 6586／68.1% | 6／100.0% | 0／— |
| lightweight | Neo 30–90 秒 | 0.6783 | 194／26.8% | 377／38.7% | 390／64.6% | 0／— | 0／— |
| lightweight | Sing Alive 0–225 秒 | 0.6466 | 594／46.1% | 1244／67.5% | 2019／73.4% | 0／— | 0／— |
| lightweight | Ringing 貝斯 | 0.7948 | 144／43.1% | 326／82.8% | 1007／94.3% | 0／— | 0／— |

</details>

<details>
<summary>刪除門檻 F1</summary>

| 設定 | 樂曲／範圍 | 0 | 0.30 | 0.50 | 0.75 | 0.90 | 最佳門檻／F1 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| balanced | Neo-Aspect | 0.6987 | 0.6970 | 0.6780 | 0.6684 | 0.5296 | 0.2780／0.6999 |
| balanced | Ringing Bloom | 0.7932 | 0.7823 | 0.7380 | 0.7207 | 0.5610 | 0.2242／0.7947 |
| balanced | Sing Alive | 0.6463 | 0.6550 | 0.6342 | 0.6303 | 0.5116 | 0.3593／0.6557 |
| balanced | Song I am. | 0.5247 | 0.5557 | 0.5554 | 0.5613 | 0.4578 | 0.7429／0.5634 |
| balanced | 四曲合計 | 0.6833 | 0.6884 | 0.6644 | 0.6566 | 0.5239 | 0.2982／0.6885 |
| balanced | 乾淨集合計 | 0.7817 | 0.7792 | 0.7481 | 0.7370 | 0.5869 | 0.2522／0.7832 |
| balanced | Neo 30–90 秒 | 0.8070 | 0.8028 | 0.7674 | 0.7418 | 0.5494 | 0.2649／0.8089 |
| balanced | Sing Alive 0–225 秒 | 0.8687 | 0.8767 | 0.8493 | 0.8438 | 0.6883 | 0.3593／0.8770 |
| balanced | Ringing 貝斯 | 0.8100 | 0.8204 | 0.8310 | 0.8321 | 0.7613 | 0.4245／0.8330 |
| lightweight | Neo-Aspect | 0.5495 | 0.5494 | 0.4735 | 0.0022 | 0.0000 | 0.2681／0.5523 |
| lightweight | Ringing Bloom | 0.5781 | 0.5553 | 0.3984 | 0.0007 | 0.0000 | 0.2030／0.5799 |
| lightweight | Sing Alive | 0.5372 | 0.5238 | 0.4090 | 0.0000 | 0.0000 | 0.2223／0.5374 |
| lightweight | Song I am. | 0.4594 | 0.4745 | 0.4003 | 0.0000 | 0.0000 | 0.2953／0.4765 |
| lightweight | 四曲合計 | 0.5391 | 0.5314 | 0.4194 | 0.0007 | 0.0000 | 0.2399／0.5415 |
| lightweight | 乾淨集合計 | 0.6061 | 0.5921 | 0.4623 | 0.0009 | 0.0000 | 0.2034／0.6068 |
| lightweight | Neo 30–90 秒 | 0.5217 | 0.5199 | 0.4367 | 0.0000 | 0.0000 | 0.2248／0.5266 |
| lightweight | Sing Alive 0–225 秒 | 0.7139 | 0.6953 | 0.5453 | 0.0000 | 0.0000 | 0.0000／0.7139 |
| lightweight | Ringing 貝斯 | 0.8363 | 0.8350 | 0.7319 | 0.0000 | 0.0000 | 0.2064／0.8407 |

</details>

完整門檻曲線、配對數和 raw 比對見 `.cache/eval-e/metrics-item3.json` 與 `.cache/eval-e/metrics-real-item3.json`。

## 執行命令

```text
<py> -I tools/benchmarks/eval_band_logic.py fill-lightweight-stems
<py> -I .cache/eval-e/replay_matrix.py <變體> .cache/eval-e/runs/base-ht --reuse-beats --trial <變體>
<py> -I .cache/eval-e/replay_matrix.py item3 .cache/eval-e/runs/base-ht --raw-lightweight --reuse-beats
go build -o .cache/eval-e/bandscribe-cli-item3.exe ./cmd/bandscribe
<py> -I tools/benchmarks/eval_band_logic.py run item3 <profile> <song> --base-dir .cache/eval-e/runs/base-ht
<py> -I .cache/eval-e/verify_item2.py .cache/eval-e/runs/item3/<profile>/<song>
<py> -I tools/benchmarks/eval_band_logic.py score .cache/eval-e/runs/item3 .cache/eval-e/metrics-real-item3.json --compare .cache/eval-e/runs/base-ht --all-reference-notes
go build ./...
go test ./internal/layout
cd gui && npm run build
```

`<py>` 為 `.cache/eval-e/.venv/Scripts/python.exe`。`--trial no-item3` 可從現行 Go 樹重建第 2 項重播。逐曲 CLI 命令、stdout、stderr 放在 `.cache/eval-e/runs/item3/<profile>/`。
基準工作樹受 `.git/worktrees` 寫入權限限制，改由 `git archive 084f7b3` 解至 `.cache/eval-e/base-source`，在該處建置相同 commit 的基準 binary。

## 結論

保留調弦下限與低信心八度過濾，其他低信心音沿用 `?`。  
乾淨集 F1 提升、Song I am. 召回通過，表列效果距整輪 lightweight 目標仍有差距。  
雙模型路徑沿用原規則，正式匯出驗證見上表。

## 未驗證

尚無其他調弦、capo、自動調弦、左右拆軌、鼓或區域重轉錄的正式曲目驗證。未檢查 GP5、匯出逐音時值、桌面畫面或推論速度差異。兩個新分軌只驗證快取可用及下游評分，未單獨評量分軌品質。

