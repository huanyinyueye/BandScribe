# Batch 2：奏法模型評估（2026-12-02）

## 結論與交接

Basic Pitch 的音高輪廓與起音模型已跑過兩首真實分軌，吉他與貝斯候選在本次逐音比對的 precision、recall 均為 0。候選分數尚未校準，沒有可採用的自動寫譜門檻。audio.cpp MuScriptor 實跑輸出為離散音符。已有電吉他奏法分類權重的 EG-IPT 採 CC-BY-NC-4.0，本機下載連線被拒。

`internal/techdetect` 提供 `Predict(ctx, session, mono)` 及 `evidence.Candidates(track, audioStart)`。輸入為 22,050 Hz 單聲道。`audioStart` 是片段在整首曲目的起始秒數，樂譜音符仍使用整曲時間。輸出以原軌道的零起算 note index 對應 `[]score.TechniqueCandidate`，可供 GUI／CLI 範圍查詢評估。整首使用 `audioStart: 0`。目前的候選應保留在評估流程，轉譜時不自動寫入。

## 真實執行

在此 worktree，用 `D:/Music/BandScribe/.cache/audiocpp-runtime/audiocpp_cli.exe`、`D:/Music/BandScribe/.cache/audiocpp-models/muscriptor-medium-f32.gguf`，CUDA、8 threads、guitar instruments、JSON，分別執行以下真實分離吉他片段。命令的固定參數如下，request 和 output 檔名分別見表；stdout/stderr 均導向對應 log：

```powershell
$env:PATH = 'D:\Music\BandScribe\.cache\audiocpp-runtime;' + $env:PATH
& D:/Music/BandScribe/.cache/audiocpp-runtime/audiocpp_cli.exe --task midi --family muscriptor --model D:/Music/BandScribe/.cache/audiocpp-models/muscriptor-medium-f32.gguf --model-spec-override D:/Music/BandScribe/.cache/audiocpp-runtime/model_specs --backend cuda --threads 8 --metrics --request-sequence <request.json> --text-out <output.json> *> <log>
```

| 輸入 | 實測音檔長度 | request | 輸出 | 模型事件 | request wall |
|---|---:|---|---|---:|---:|
| `D:/Music/BandScribe/out/reference/neo-guitar-60s.wav` | 15.0 s，44.1 kHz，mono | `requests-neo.json` | `neo_neo.json`, `runtime-neo.log` | 371 start + 371 end | 22.715 s |
| `D:/Music/BandScribe/out/reference/ringing-guitar-5s.wav` | 5.0 s，16 kHz，mono | `requests.json` | `notes_ringing.json`, `runtime.log` | 31 start + 31 end | 1.819 s |

檔名 `neo-guitar-60s.wav` 的實際長度是 15 秒，不能當成 60 秒或全曲驗收。兩次皆 exit 0。事件欄位聯集僅 `type`, `pitch`, `start_time`, `end_time`, `index`, `instrument`, `start_event_index`；既無連續音高、奏法分類，也無奏法機率。這些時間只代表本次 request，不代表模型部署效能基準。現有 Go `internal/audiocpp/muscriptor_windows.go` 把音符 confidence 固定設為 1，不是奏法信心。`internal/infer/basic_pitch.go` 取出 frame/onset 推音符，不向呼叫端提供連續音高／奏法預測；不能僅憑離散音符推論 bend/vibrato 的真值。

參考檔 `D:/Music/BandScribe/out/reference/neo.json` 有 3 軌 3,713 音符，`ringing.json` 有 4 軌 7,291 音符。兩份逐音欄位都只有 `channel`、`key`、`length`、`tick`、`velocity`，奏法比對改用原始 GP。

### 真實分軌逐音評估

使用批次 1 在 `out/batch1/projects/{neo,ringing}/run` 的吉他轉譜與分離 WAV。用同一份 Ringing Bloom `bass.wav` 另跑 Basic Pitch 及 `bass5_standard` 指法分配，因為批次 1 產物只有吉他轉譜。用產品既有 Basic Pitch 0.4.0 的 ONNX 模型，逐窗驗證 `172×264` 的 contour 及 `172×88` 的 onset 輸出。由這兩張矩陣擷取與各音符相關的音高變化和起音證據，試判推弦、放弦、連接滑音、揉弦、搥勾及悶音。候選對照資料包含整首 0–400 秒內的音符。

alphaTab 讀取 `D:/Downloads/Telegram Desktop/Roselia - Neo-Aspect.gp` 與 `Roselia - Ringing Bloom.gp` 的原始奏法。已合併重疊吉他軌的同音高、10 ms 取整同起點標記，以對應同一混合吉他分離軌。每六個轉譜音符取樣一個，在 ±6 秒內以 10 ms 間隔擬合固定時間平移，再以相同 MIDI 音高與 70 ms 起點容差一對一比對。評估沒有調整個別聲部或小節的時間漂移。未配對候選列為 FP，未命中的標記列為 FN。推弦子類在評估時合併為 `bend`。候選門檻設為 0，納入全部候選。

| 曲目與樂器 | 配對音符／轉譜音符 | 參考譜平移 | TP／FP／FN | Precision | Recall |
| --- | ---: | ---: | ---: | ---: | ---: |
| Neo-Aspect 吉他 | 2,754／4,306 | −0.69 s | 0／42／693 | 0% | 0% |
| Ringing Bloom 吉他 | 3,984／4,584 | −0.62 s | 0／28／553 | 0% | 0% |
| Ringing Bloom 貝斯 | 787／1,937 | −0.59 s | 0／70／136 | 0% | 0% |

| 奏法 | Neo-Aspect 吉他 TP／FP／FN | Ringing Bloom 吉他 TP／FP／FN | Ringing Bloom 貝斯 TP／FP／FN |
| --- | ---: | ---: | ---: |
| 推弦（合併子類） | 0／36／0 | 0／24／0 | 0／44／0 |
| 連接上滑 | 0／0／2 | 0／0／2 | 0／0／39 |
| 連接下滑 | 0／1／4 | 0／0／0 | 0／0／0 |
| 向上滑出 | 0／0／12 | 0／0／7 | 0／0／19 |
| 向下滑出 | 0／0／4 | 0／0／5 | 0／0／12 |
| 從下方滑入 | 0／0／4 | 0／0／0 | 0／0／18 |
| 搥弦 | 0／2／0 | 0／1／0 | 0／0／43 |
| 勾弦 | 0／0／0 | 0／0／3 | 0／0／0 |
| 悶音（Palm mute） | 0／3／666 | 0／3／518 | 0／26／0 |
| Dead note | 0／0／1 | 0／0／18 | 0／0／5 |

其餘被比對的從上方滑入、揉弦、鬼音、Let ring、點弦、自然與人工泛音在這三組皆無標註也無候選。表中 FP 為 0 的各類 precision 未定義，FN 為 0 的各類 recall 未定義。原始執行記錄在 `out/techdetect/results.batch1.{neo,ringing,ringing-bass}.log`。

兩首參考譜的主要標記是吉他悶音，Basic Pitch 的輪廓與起音沒有提供可驗證的短音奏法判斷。參考譜中的連接滑音、搥勾還會受轉譜音符分段、弦位指派與譜面時間對齊影響。應以有逐音奏法標註的資料另做校準與驗證，方能判斷有上線價值的類別。

## 模型來源與可部署性

- **Basic Pitch 0.4.0**：產品既有模型，`bandscribe/models/registry.yaml` 固定版本與 SHA-256，程式與權重列 Apache-2.0，授權欄保留原先待核實註記。這次候選評估直接使用既有 ONNX 輸出，未引入另一套熱路徑 runtime 或改變轉譜共識。
- **EG-IPT `eguitar_ircam.ts`**：[作者模型倉庫](https://huggingface.co/nbrochec/ipt_models) 與 [檔案列表](https://huggingface.co/nbrochec/ipt_models/tree/main) 公開 14.1 MB TorchScript 權重，14 類、8 kHz、896 ms 輸入窗，輸出單個類別 logits；模型與 [訓練程式](https://github.com/DYCI2/ipt_recognition) 標示 CC-BY-NC-4.0。這是電吉他片段分類，不是每根弦／每個音符的多標籤事件辨識，貝斯亦未驗證。作者 [論文](https://nime.org/proceedings/2025/nime2025_14.pdf) 報告異質設定 macro F1 78.47%，但其資料與本專案失真、多軌分離音不同，不能作本專案數字。預訓練工具支援訓練後 ONNX 輸出；**不代表現成 TorchScript 已驗證可轉 ONNX 或可在 audio.cpp 執行**。模型站點版本樹顯示 revision `2fdaf42`。實際以 Python urllib 讀取 `https://huggingface.co/nbrochec/ipt_models/resolve/2fdaf42/eguitar_ircam.ts` 失敗：`URLError [WinError 10061] 無法連線，因為目標電腦拒絕連線`；本機 cache 搜尋未發現該權重。不能測推論、轉換或對齊，亦不能假設非商業權重適合產品發行。
- **MERTech**：[論文](https://arxiv.org/html/2310.09853v1) 的 EG-Solo 涵蓋 normal、slide、bend、vibrato、mute、pull、harmonic、hammer、tap；其 event micro-F1 54.3%、macro-F1 24.6%（論文資料與評估，非本機測量）。[官方程式庫](https://github.com/LiDCC/MERTech) 公開訓練及測試入口，但其 README 未提供吉他微調 checkpoint 或明確程式碼授權；目前未找到可直接取得的 EG-Solo 權重，並非證明不存在。[MERT-v1-95M 模型卡](https://huggingface.co/m-a-p/MERT-v1-95M/blob/main/README.md) 標 CC-BY-NC-4.0，且它是表徵模型，單獨沒有已訓練的奏法 head。無權重、授權與 runtime 檢查前不可部署。
- **NATSolo**：[官方倉庫](https://github.com/soravolk/NATSolo) 說明聯合音符／奏法推論命令需要 checkpoint，但 README 未提供可取得 checkpoint 或明確授權；[EG-Solo 作者頁](https://bryanyu1997.github.io/EG-Solo_demo/)列出九類。未核實權重、授權或 audio.cpp／ONNX 相容，不當成可交付模型。
- **Klangio strumming**：[官方倉庫](https://github.com/Klangio/guitar-strumming-transcription) 提供 checkpoint，程式標 Apache-2.0，偵測刷弦方向與和弦；刷弦上下方向不是 Batch 2 的滑音上下，不能用此模型冒充 bend、slide、hammer 等。權重單獨授權、轉換與現場表現仍需確認。

## 精確阻礙與後續驗收

1. 取得具適用產品授權、可下載的吉他／貝斯奏法 checkpoint，或取得權利人許可；若只能非商業實驗，先確認適用範圍。測試時仍須實測權重而非引用論文。
2. 改善目前的固定平移配對。記錄聲部混合、局部速度漂移及轉錄音符分段對逐音標註的影響，另選有推弦、揉弦、泛音或點弦的參考曲。
3. 在分離軌上先驗證新模型的原版輸出。分歌或分片段校準和驗證，逐類記錄 TP／FP／FN、precision／recall 和樣本數。
4. 依 audio.cpp-first 完成模型 port，與原版逐窗輸出及整首表現比較。Pinned audio.cpp 無法重現時評估 ONNX Runtime。模型檔首次下載後在本機轉換。

## 驗證與限制

`go build ./...` 與 GUI build 在本次並行 worktree 的較早版本通過。專用奏法分類模型尚未實跑。本記錄的模型結果不包含音符轉譜 F1 回歸或桌面版驗收。
