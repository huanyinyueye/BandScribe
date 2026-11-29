# Phase 6 Go + C++ 執行環境驗收

Python 基準保留於提交 `ec62244`，以獨立工作樹重跑。

## 模型與決策

- HTDemucs 6s 與 Mega 53 配接 audio.cpp。Mega 53 沿用 441,000 個取樣點的切塊以及兩重疊。維持預設停用，並保留原流程只採用標準樂器名稱的行為。
- HTDemucs 保留舊版每次分軌一次的隨機位移。audio.cpp 在正規化後補最多半秒靜音，合併切塊後裁回輸入長度。`manifest.json` 記錄前置取樣點數，供 Torch 對照。分軌快取以版本區分換過後端的模型，單獨使用 BS-RoFormer SW 的舊快取仍可讀取。
- SubRoformer 以 ONNX Runtime 跑遮罩網路，C++ 負責複數濾波和 STFT。SCNet XL 以 ONNX Runtime 跑分軌網路，C++ 負責 STFT 和反轉換。兩者沿用四重疊、10% 淡入淡出和原設定的切塊長度，DirectML 推論失敗時改用 CPU。
- 權重由模型登錄表的原始連結下載。Go 驗證 SHA-256 後，依包內的轉換描述產生本機執行檔所需的權重格式。安裝包只收轉換描述、模型結構與執行環境。
- 採用 LGPL 共享版本的 FFmpeg 解碼 MP3，沿用 Go 流程的解碼結果並附授權和來源。alphaTab 隨現有 WebView2 檢視器發行，四種譜面匯出由 Go 執行。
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

以舊 Python 版的預設 audio.cpp 後端為驗收基準，雙方使用正式包的原生工具、同一份原始 MP3、balanced、Drop D 與六軌，從頭重新分軌。Go 的全曲及 30–90 秒 F1 皆高於基準，拍點、強拍、拍號與小節逐一相同。六軌 SI-SDR 依 bass、drums、guitar、other、piano、vocals 順序為 147.725、150.647、147.868、144.318、150.326、150.196 dB。數字存於 `phase6-vs-python-default-parity.log` 與 `phase6-python-default-stems-parity.log`。

同軌數的舊 Torch 分軌快取對照中，Go 全曲 F1 各低約 0.004，30–90 秒 F1 較高。六軌 Go 在 330.95 到 331.20 秒的貝斯音也多出一小節。以六軌 Go 的 PCM-24 分軌與原始推論回放舊 Python 漏音及指法程式，吉他和貝斯的音高、起音及結束時間逐一相同，回放 F1 仍為 0.788304339。這組差異已在原始推論出現，維持既有共識、移調投票及 PCM-24 快取行為。正式包五軌 CLI 和 Phase 5 桌面的 F1、拍點、強拍、拍號及小節逐一相同。

另以 balanced、Drop D、單吉他設定在 Go 重新分軌並以 PCM-24 轉譜。Ringing Bloom 全曲 F1 為 0.810544671，Phase 2 Python 固定分軌的重跑為 0.811326500。30–90 秒分別為 0.824046921、0.809734513，拍點、強拍與拍號一致，小節位置有差異。

SubRoformer 的整曲 Torch 基準已產出四軌。歌曲片段的 C++ 特徵對 Torch 為 125.50 dB SNR，使用相同 Torch 遮罩合成人聲為 123.92 dB。遮罩網路的隨機特徵對照為 123.17 dB。

SCNet XL 的整曲 Torch 基準已產出四軌。用同一個 485,100 取樣點的片段對照，C++ STFT 為 137.72 dB SNR，ONNX Runtime CPU 加 C++ 反轉換的 drums、bass、other、vocals 分別為 54.89、60.07、48.05、51.88 dB。

SCNet XL 的 Ringing Bloom 整曲實測在 DirectML 推論錯誤後自動改用 CPU，分軌完成並以 CLI 匯出譜面。與 Torch 整曲基準的 SI-SDR 分別為 drums 29.880、bass 35.149、other 31.662、vocals 34.760 dB。兩端輸出的取樣數、聲道數及取樣率相同。

## 打包與桌面驗收

正式包選用 CUDA `75;86;89;120` 四架構，壓縮為 590,086,713 位元組，解包為 931,029,223 位元組。7z 的 SHA-256 為 `881f097f555a8393535cdf0e41dada6f8f9b3c7af9a6046345c0ccc64239e533`。乾淨解包清冊通過 Python、虛擬環境與模型權重掃描。

正式包桌面從空模型快取、新 WebView2 設定檔及純 Windows PATH 啟動，在 GUI 匯入 Ringing Bloom，以 balanced、Drop D 跑完六軌轉譜，API 記錄 835.1 秒。在同一視窗開啟審譜，alphaTab 顯示 237 小節，`.gp` 壓縮容器通過 7-Zip 完整性檢查。

| 匯出 | 位元組 |
|---|---:|
| `input.gp` | 511,589 |
| `input.gp5` | 301,618 |
| `input.mid` | 155,432 |
| `input.musicxml` | 10,308,812 |

首次在多個模型同時執行時，audio.cpp 裝置探測回傳錯誤。同一份套件在純系統 PATH 下重新探測成功，改用依序執行的方式完成正式包桌面驗收。單架構 `quality` 候選包完成空快取下載 Beat This! 並進入 BS-RoFormer 分軌。另一次 `quality` CLI 執行完成混合分軌並進入轉譜後取消。

`go build ./...`、`go test ./...`、`npm run build`、`ruff check scripts benchmarks`、`uv lock --check`、`git diff --cached --check` 通過。桌面原始紀錄、匯出檔和 `review.png` 在 `.cache/runtime-e2e/phase6-clean-final-retry/`。Neo-Aspect 的 Mega 53、SubRoformer 和 SCNet XL 對照仍在驗收。
