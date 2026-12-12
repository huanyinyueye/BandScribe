# 第 2 項｜合軌吉他保留可彈音域內的溢出音

## 審查回覆

- `internal/tab/assign.go` 的 `reduceChord` 分開標記同音高重複、超調弦音域、和弦／跨度溢出。`internal/symbolic/symbolic.go` 的 `assignTab` 只收合軌、未拆聲部、原始信心達 `cfg.LowConfidence` 的第三類。`buildScore` 把它們量化至獨立的實音高 G2 五線譜，拍格對齊、拍格先驗與調性估計沿用主譜輸入。
- `internal/score/score.go` 與 `internal/layout/layout.go` 以 `tab-unplaced` 標記顯示 `?`。正式 CLI 實跑揭露 QA 會把獨立譜誤判為無來源音符。`internal/pipeline/export_windows.go` 將溢出音只併入 QA 來源比對，並加總同樂器所有譜軌的 manifest 音符數。
- 整包保留曾讓 lightweight 乾淨集 F1 從 `0.6069` 降到 `0.4901`。審查拆解顯示大量錯音來自同音高重複與超音域音。整包實驗數據保存在 `.cache/eval-e/metrics-item2-candidate.json`。

## 協定

基準為 `084f7b3`。重播讀取基準共識並重新執行歸屬、指法、量化、QA 與匯出。mir_eval 採 50 ms 起音容差、相同 MIDI 音高、一對一配對。乾淨集納入 Sing Alive 的前 225 秒，Song I am. 採召回驗收。此項沿用第 1 項同分軌矩陣。第 3 項起，lightweight 四首皆採 HTDemucs。

## 消融與正式 CLI

| 設定 | 樂曲／範圍 | 基準 F1 | 第 1 項 F1 | 窄化第 2 項 F1 | CLI F1 | 第 2 項 Δ | 召回（基準 → 第 1 項 → 第 2 項） |
| --- | --- | --- | --- | --- | --- | --- | --- |
| balanced | Neo-Aspect | 0.6851 | 0.6871 | 0.6987 | 0.6988 | +0.0116 | 0.7622 → 0.7711 → 0.8018 |
| balanced | Ringing Bloom | 0.7831 | 0.7887 | 0.7932 | — | +0.0045 | 0.7283 → 0.7371 → 0.7445 |
| balanced | Sing Alive | 0.6340 | 0.6467 | 0.6463 | — | -0.0004 | 0.6085 → 0.6303 → 0.6344 |
| balanced | Song I am. | 0.5204 | 0.5249 | 0.5247 | — | -0.0002 | 0.8298 → 0.8394 → 0.8469 |
| balanced | 四曲合計 | 0.6729 | 0.6794 | 0.6833 | — | +0.0039 | 0.7120 → 0.7248 → 0.7366 |
| balanced | 乾淨集合計 | 0.7683 | 0.7760 | 0.7817 | — | +0.0057 | 0.7627 → 0.7770 → 0.7906 |
| balanced | Neo 30–90 秒 | 0.8034 | 0.8070 | 0.8070 | 0.8070 | +0.0000 | 0.8691 → 0.8783 → 0.8783 |
| balanced | Sing Alive 0–225 秒 | 0.8489 | 0.8664 | 0.8687 | — | +0.0023 | 0.8207 → 0.8500 → 0.8556 |
| balanced | Ringing 貝斯 | 0.7713 | 0.8100 | 0.8100 | — | +0.0000 | 0.7395 → 0.8143 → 0.8143 |
| lightweight | Neo-Aspect | 0.5178 | 0.5182 | 0.5224 | 0.5224 | +0.0042 | 0.5944 → 0.5960 → 0.6143 |
| lightweight | Ringing Bloom | 0.5652 | 0.5662 | 0.5702 | 0.5702 | +0.0040 | 0.5580 → 0.5595 → 0.5694 |
| lightweight | Sing Alive | 0.5708 | 0.5812 | 0.5827 | — | +0.0015 | 0.5867 → 0.6035 → 0.6073 |
| lightweight | Song I am. | 0.5176 | 0.5194 | 0.5209 | — | +0.0015 | 0.7960 → 0.8009 → 0.8089 |
| lightweight | 四曲合計 | 0.5476 | 0.5513 | 0.5541 | — | +0.0028 | 0.6026 → 0.6091 → 0.6189 |
| lightweight | 乾淨集合計 | 0.6025 | 0.6069 | 0.6098 | — | +0.0029 | 0.6307 → 0.6376 → 0.6487 |
| lightweight | Neo 30–90 秒 | 0.4879 | 0.4865 | 0.4875 | 0.4875 | +0.0010 | 0.5812 → 0.5785 → 0.5851 |
| lightweight | Sing Alive 0–225 秒 | 0.7640 | 0.7770 | 0.7790 | — | +0.0020 | 0.7914 → 0.8134 → 0.8183 |
| lightweight | Ringing 貝斯 | 0.6909 | 0.8363 | 0.8363 | 0.8363 | +0.0000 | 0.5677 → 0.8068 → 0.8068 |

### 輸入一致性

| 設定 | 歌曲 | Dettato 吉他／貝斯 | MuScriptor 吉他（原／+1／−1）／貝斯 | 同分軌及 raw |
| --- | --- | --- | --- | --- |
| balanced | neo | 7487／1688 | 4515／5498／5643／1676 | 相同 |
| balanced | ringing | 7842／1691 | 4654／5777／5663／2511 | 相同 |
| balanced | singalive | 7525／1589 | 4550／6495／5512／1435 | 相同 |
| balanced | songiam | 5360／1286 | 4487／5762／4486／1084 | 相同 |
| lightweight | neo | 9192／2497 | —／—／—／— | 相同 |
| lightweight | ringing | 11226／2247 | —／—／—／— | 相同 |
| lightweight | singalive | 7525／1589 | —／—／—／— | 相同 |
| lightweight | songiam | 5360／1286 | —／—／—／— | 相同 |

| 設定 | 歌曲 | 附加譜音／配對 | 實跑 raw 檔一致 | 拍格偏移與調性一致 |
| --- | --- | --- | --- | --- |
| balanced | neo | 189／114 | 是 | 是 |
| balanced | ringing | 46／42 | — | 是 |
| balanced | singalive | 68／20 | — | 是 |
| balanced | songiam | 55／14 | — | 是 |
| lightweight | neo | 192／68 | 是 | 是 |
| lightweight | ringing | 120／57 | 是 | 是 |
| lightweight | singalive | 36／18 | — | 是 |
| lightweight | songiam | 40／15 | — | 是 |

### 匯出讀回

| 設定與歌曲 | 格式 | MIDI 音高＋起音 tick | `?` 起音 |
| --- | --- | --- | --- |
| balanced neo | gp | 189／189 | 139／139 |
| balanced neo | musicxml | 189／189 | 139／139 |
| lightweight neo | gp | 192／192 | 104／104 |
| lightweight neo | musicxml | 192／192 | 104／104 |
| lightweight ringing | gp | 120／120 | 65／65 |
| lightweight ringing | musicxml | 120／120 | 65／65 |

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
| lightweight | Neo-Aspect | 0.7086 | 919／24.8% | 1909／34.3% | 2188／63.7% | 4／100.0% | 0／— |
| lightweight | Ringing Bloom | 0.6384 | 1092／38.4% | 2214／55.0% | 2379／67.6% | 2／100.0% | 0／— |
| lightweight | Sing Alive | 0.5779 | 331／36.2% | 954／47.2% | 3945／59.8% | 2／100.0% | 0／— |
| lightweight | Song I am. | 0.5780 | 505／23.6% | 1028／37.0% | 2395／42.2% | 5／40.0% | 0／— |
| lightweight | 四曲合計 | 0.6236 | 2847／31.1% | 6105／44.3% | 10907／58.4% | 13／76.9% | 0／— |
| lightweight | 乾淨集合計 | 0.6900 | 2236／34.3% | 4837／47.7% | 7384／70.9% | 8／100.0% | 0／— |
| lightweight | Neo 30–90 秒 | 0.6935 | 213／24.4% | 467／30.6% | 390／64.6% | 0／— | 0／— |
| lightweight | Sing Alive 0–225 秒 | 0.6468 | 225／53.3% | 714／61.1% | 2817／79.3% | 2／100.0% | 0／— |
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
| lightweight | Neo-Aspect | 0.5224 | 0.5255 | 0.4735 | 0.0022 | 0.0000 | 0.2681／0.5262 |
| lightweight | Ringing Bloom | 0.5702 | 0.5493 | 0.3984 | 0.0007 | 0.0000 | 0.2035／0.5722 |
| lightweight | Sing Alive | 0.5827 | 0.5778 | 0.5381 | 0.0008 | 0.0000 | 0.1940／0.5833 |
| lightweight | Song I am. | 0.5209 | 0.5257 | 0.4742 | 0.0021 | 0.0000 | 0.2367／0.5274 |
| lightweight | 四曲合計 | 0.5541 | 0.5483 | 0.4721 | 0.0012 | 0.0000 | 0.2130／0.5555 |
| lightweight | 乾淨集合計 | 0.6098 | 0.6029 | 0.5188 | 0.0012 | 0.0000 | 0.2035／0.6109 |
| lightweight | Neo 30–90 秒 | 0.4875 | 0.4874 | 0.4367 | 0.0000 | 0.0000 | 0.2248／0.4919 |
| lightweight | Sing Alive 0–225 秒 | 0.7790 | 0.7697 | 0.7179 | 0.0012 | 0.0000 | 0.1940／0.7798 |
| lightweight | Ringing 貝斯 | 0.8363 | 0.8350 | 0.7319 | 0.0000 | 0.0000 | 0.2064／0.8407 |

</details>

完整的逐信心值門檻曲線見 `.cache/eval-e/metrics-item2-narrow-qa.json`。正式 CLI 的指標見 `.cache/eval-e/metrics-real-item2-narrow-qa.json`。

## 執行命令

```text
go build -o .cache/eval-e/bandscribe-cli-item2-narrow-qa.exe ./cmd/bandscribe
<py> -I tools/benchmarks/eval_band_logic.py build-replay item2-narrow-qa
<py> -I tools/benchmarks/eval_band_logic.py run item2-narrow-qa <profile> <song> --replay
<py> -I tools/benchmarks/eval_band_logic.py run item2-narrow-qa <profile> <song>
<py> -I tools/benchmarks/eval_band_logic.py score <矩陣> <指標 JSON> --compare .cache/eval-e/runs/base --all-reference-notes
<py> -I .cache/eval-e/verify_item2.py <正式輸出資料夾>
<py> -I tools/benchmarks/eval_band_logic.py fill-lightweight-stems
```

`<py>` 是 `.cache/eval-e/.venv/Scripts/python.exe`。完整 CLI 參數在各輸出旁的 `.command.json`。讀回腳本透過 `gp_reference.mjs` 和 `check_unplaced.mjs` 使用 alphaTab。

## 結論

保留窄化版第 2 項，合軌時將可彈音域內且有足夠信心的溢出音獨立呈現。  
兩個設定的乾淨集分數均提升，Song I am. 召回與 Ringing 貝斯均達標。  
GP／MusicXML 的正式讀回結果列於上表。

## 未驗證

第 2 項其餘組合使用重播。Lightweight 的 Sing Alive、Song I am. 此項沿用 RoFormer 分軌，實際 HTDemucs 結果併入第 3 項矩陣。未實跑拆軌、GP5、桌面畫面或逐音符時值比對。

