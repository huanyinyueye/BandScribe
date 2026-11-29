# Phase 6 Go + C++ 執行環境驗收

Python 基準保留於提交 `ec62244`，以獨立工作樹重跑。

## 模型與決策

- HTDemucs 6s 與 Mega 53 配接 audio.cpp。Mega 53 沿用 441,000 個取樣點的切塊以及兩重疊。維持預設停用，並保留原流程只採用標準樂器名稱的行為。
- HTDemucs 保留舊版每次分軌一次的隨機位移。audio.cpp 在正規化後補最多半秒靜音，合併切塊後裁回輸入長度。`manifest.json` 記錄前置取樣點數，供 Torch 對照。分軌快取以版本區分換過後端的模型，單獨使用 BS-RoFormer SW 的舊快取仍可讀取。
- SubRoformer 以 ONNX Runtime 跑遮罩網路，C++ 負責複數濾波和 STFT。DirectML 推論失敗時改用 CPU。SCNet XL 以 ONNX Runtime CPU 跑分軌網路，C++ 負責 STFT 和反轉換。兩者沿用四重疊、10% 淡入淡出和原設定的切塊長度。
- SCNet XL 的 DirectML 推論曾在沒有回傳錯誤的情況下產生失真。改用 CPU 並更新含 SCNet XL 的分軌快取版本。回歸驗收使用實際權重與整曲 WAV，在套件外執行。
- 權重由模型登錄表的原始連結下載。Go 驗證 SHA-256 後，依包內的轉換描述產生本機執行檔所需的權重格式。安裝包只收轉換描述、模型結構與執行環境。
- 採用 LGPL 共享版本的 FFmpeg 解碼 MP3，沿用 Go 流程的解碼結果並附授權和來源。alphaTab 隨現有 WebView2 檢視器發行，四種譜面匯出由 Go 執行。套件附 alphaTab 1.9.0 的授權、原始碼連結及 Go Guitar Pro 匯出器的原始碼。
- SubRoformer 上游程式碼採 MIT。SubRoformer、SCNet XL 和 Mega 53 的權重授權仍待確認，登錄表維持 `null`。權重在使用模型時各自下載。

## 已量測

在 RTX 4070 上，HTDemucs 已從純 Windows PATH 用 Go 流程跑完整首 334.888 秒的 Ringing Bloom。測試以相同解碼音訊輸入，Go 流程另套用峰值正規化。SI-SDR 會消除這項整體增益。下表是加回隨機位移前的量測，用來確認兩端以相同切塊起點的推論精度。

| 軌 | Ringing Bloom，對 Torch `shifts=0`（dB） | Ringing Bloom，對舊預設一次隨機位移（dB） | Neo-Aspect，對 Torch `shifts=0`（dB） |
|---|---:|---:|---:|
| bass | 55.802 | 20.794 | 56.894 |
| drums | 54.633 | 20.381 | 54.977 |
| guitar | 53.678 | 17.628 | 54.651 |
| other | 49.792 | 11.470 | 50.637 |
| piano | 50.416 | 14.836 | 47.828 |
| vocals | 59.772 | 24.292 | 58.998 |

Torch 自身以零位移和舊預設隨機位移比較時，逐軌數值與上表的差距相符。Neo-Aspect 重新分軌後，吉他 30–90 秒 note F1 為 0.764705882，高於 0.655。

加回位移後，以同一份 Neo-Aspect WAV 和固定的 11,025 個前置取樣點比較 audio.cpp 與 Torch。六軌取樣數、聲道數及取樣率一致。

| 軌 | Neo-Aspect，兩端固定相同位移的 SI-SDR（dB） |
|---|---:|
| bass | 56.819 |
| drums | 54.982 |
| guitar | 54.740 |
| other | 48.247 |
| piano | 47.868 |
| vocals | 58.447 |

Ringing Bloom 的 Phase 5 Go 桌面是五軌，Python 基準另選了殘差軌 `other`，並重用先前的 Torch 分軌。此次正式包桌面以六軌執行，拍點、強拍與拍號仍與 Python 基準相同。小節位置與 Phase 5 Go 桌面逐一相同，比 Python 基準多出 330.86 秒起始的小節。正式包與 Phase 5 Go 的吉他原始推論、移調推論和共識 JSON 的 SHA-256 相同。加入殘差軌後，既有漏音規則使刪除的吉他音符由 171 增為 218。

| Ringing Bloom，balanced、Drop D | 吉他全曲 F1 | 吉他 30–90 秒 F1 |
|---|---:|---:|
| Python，六軌，Torch 分軌快取 | 0.792401910 | 0.797601199 |
| Python，五軌，回放同一組原始推論 | 0.796858855 | 0.797601199 |
| Python，六軌，預設 audio.cpp 重新分軌 | 0.786448500 | 0.781966001 |
| Phase 5 Go，五軌，重新分軌 | 0.792574825 | 0.812220566 |
| 正式包 Go CLI，五軌，重新分軌 | 0.792574825 | 0.812220566 |
| 正式包 Go 桌面，六軌，重新分軌 | 0.788304339 | 0.812220566 |

以舊 Python 版的預設 audio.cpp 後端為驗收基準，雙方使用正式包的原生工具、同一份原始 MP3、balanced、Drop D 與六軌，從頭重新分軌。Go 的全曲及 30–90 秒 F1 皆高於基準，拍點、強拍、拍號與小節逐一相同。六軌 SI-SDR 依 bass、drums、guitar、other、piano、vocals 順序為 147.725、150.647、147.868、144.318、150.326、150.196 dB。修正版重測時，六軌 WAV 的 SHA-256 與修正前一致，F1 和拍點、小節對照亦相同。記錄見 `phase6-clean-scnet-cpu/parity.log`、`phase6-clean-scnet-cpu/stem-comparison.log` 與 `phase6-python-default-stems-parity.log`。

同軌數的舊 Torch 分軌快取對照中，Go 全曲 F1 各低約 0.004，30–90 秒 F1 較高。六軌 Go 在 330.95 到 331.20 秒的貝斯音也多出一小節。以六軌 Go 的 PCM-24 分軌與原始推論回放舊 Python 漏音及指法程式，吉他和貝斯的音高、起音及結束時間逐一相同，回放 F1 仍為 0.788304339。這組差異已在原始推論出現，維持既有共識、移調投票及 PCM-24 快取行為。正式包五軌 CLI 和 Phase 5 桌面的 F1、拍點、強拍、拍號及小節逐一相同。

另以 balanced、Drop D、單吉他設定在 Go 重新分軌並以 PCM-24 轉譜。Ringing Bloom 全曲 F1 為 0.810544671，Phase 2 Python 固定分軌的重跑為 0.811326500。30–90 秒分別為 0.824046921、0.809734513，拍點、強拍與拍號一致，小節位置有差異。

依 Kidney 指示停止追加測試。尚未依 `docs/e2e/2026-11-12-roselia/result.md` 的設定，用正式包與 `ec62244` 從同一原始音檔重跑單吉他流程，因此該組設定的 F1 是否退步仍未驗證。

Mega 53 在 CUDA 上完成整首 Neo-Aspect，audio.cpp 分軌耗時 497.26 秒。用同一份 WAV 和 Torch 逐軌對照，產品採用的 drums、bass、guitar、piano 為 54.181、54.447、51.701、48.606 dB SI-SDR，取樣數、聲道數與取樣率一致。

SubRoformer 以 DirectML 完成 Neo-Aspect 整曲分軌，耗時 549.50 秒。Torch CUDA 基準耗時 108.31 秒。drums、bass、other、vocals 分別為 61.529、64.774、64.763、63.149 dB SI-SDR，取樣數、聲道數與取樣率一致。歌曲片段的 C++ 特徵對 Torch 為 125.50 dB SNR，使用相同 Torch 遮罩合成人聲為 123.92 dB。遮罩網路的隨機特徵對照為 123.17 dB。

SCNet XL 的整曲 Torch 基準已產出四軌。用同一個 485,100 取樣點的片段對照，C++ STFT 為 137.72 dB SNR，ONNX Runtime CPU 加 C++ 反轉換的 drums、bass、other、vocals 分別為 54.89、60.07、48.05、51.88 dB。另取 Neo-Aspect 的同長片段，用正式包的原生函式庫對 Torch CUDA。CPU 的四軌 SNR 為 47.475、47.837、49.495、51.657 dB，DirectML 則為 −36.439、−30.447、−34.288、−30.628 dB。整首 Neo-Aspect 使用 DirectML 的 SI-SDR 為 −60.271、−55.999、−39.682、−46.191 dB，四軌輸出長度皆正確。片段與整曲的原始記錄分別在 `scnet/provider-probe.log` 和 `neo-scnet_xl_ihf-parity.log`。

SCNet XL 的 Ringing Bloom 整曲實測在 DirectML 推論錯誤後自動改用 CPU，分軌完成並以 CLI 匯出譜面。與 Torch 整曲基準的 SI-SDR 分別為 drums 29.880、bass 35.149、other 31.662、vocals 34.760 dB。兩端輸出的取樣數、聲道數及取樣率相同。

固定使用 CPU 的正式版原生函式庫也跑完 Neo-Aspect 整曲，程序回傳 0。與 Torch 整曲基準對照，drums、bass、other、vocals 的 SI-SDR 分別為 54.438、56.117、53.825、53.903 dB。記錄見 `neo-scnet_xl_ihf-cpu-parity.log`。

## 打包與桌面驗收

正式包選用 CUDA `75;86;89;120` 四架構。最終 7z 為 590,110,308 位元組，解包為 931,147,160 位元組。7z 的 SHA-256 為 `3db938e859397c7cd3ec9d43a6444132bc92d4d927b914d19981eeb5efd7b601`。乾淨解包清冊通過 Python、虛擬環境與模型權重掃描。與完成空快取整曲驗收的修正版逐檔比對，75 個檔案的 SHA-256 一致，兩個 Go 執行檔只有建置識別和提交資訊不同。新增檔案皆為授權或原始碼。最終 7z 解包後，也以純 Windows PATH 啟動桌面，重新讀取並繪出 237 小節的 Ringing Bloom 譜面。

修正版正式包桌面從空模型快取、新 WebView2 設定檔及純 Windows PATH 啟動。在 GUI 匯入 Ringing Bloom，以 balanced、Drop D 跑完六軌轉譜，manifest 記錄各階段合計 655.13 秒。在同一視窗開啟審譜，alphaTab 繪出 237 小節的譜面，`.gp` 壓縮容器通過 7-Zip 完整性檢查。

| 匯出 | 位元組 |
|---|---:|
| `input.gp` | 511,589 |
| `input.gp5` | 301,618 |
| `input.mid` | 155,432 |
| `input.musicxml` | 10,308,812 |

`.gp` 的內建回讀驗證記錄 26,120 個音符，零項不符。另用開發工具回讀 `.gp5`、`.mid` 和 `.musicxml`，三種皆有六個樂器軌，`.gp5` 與 `.musicxml` 皆有 237 小節。既有 `.gp5` 匯出器以固定弦數和音域配置音符，這次寫入 25,676 個，另有 444 個未能配置。

首次在多個模型同時執行時，audio.cpp 裝置探測回傳錯誤。同一份套件在純系統 PATH 下重新探測成功，改用依序執行的方式完成正式包桌面驗收。單架構 `quality` 候選包完成空快取下載 Beat This! 並進入 BS-RoFormer 分軌。另一次 `quality` CLI 執行完成混合分軌並進入轉譜後取消。

正式版 `quality` CLI 用純系統 PATH 跑完 Ringing Bloom 六個樂器軌及四格式匯出，歷時 2,547 秒並回傳 0。原始記錄在 `phase6-scnet-release-quality.log`。此設定的 F1 與桌面流程未驗證。

`go build ./...`、`go test ./...`、`npm run build`、`ruff check scripts benchmarks`、`uv lock --check`、`git diff --cached --check` 通過。修正版桌面原始紀錄、匯出檔和 `review.png` 在 `.cache/runtime-e2e/phase6-clean-scnet-cpu/`。最終包的 `archive-normalized-verification.json`、`review.png` 在 `.cache/runtime-e2e/phase6-licensed-package/`。
