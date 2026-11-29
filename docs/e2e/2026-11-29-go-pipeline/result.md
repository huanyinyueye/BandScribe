# Phase 4 Go 流程整曲驗收

在 RTX 4070 上，用 Go CLI 從原始音檔轉譜，設定為 balanced、吉他單軌、Drop D。重新分軌後，流程統一讀取 PCM-24 WAV，讓首次轉譜與使用快取時讀到相同的樣本。保留 MuScriptor 與 Basic Pitch 的共識和移調投票。

## Neo-Aspect

以 `09 Neo-Aspect.wav` 從無分軌快取跑到 `.gp`、`.gp5`、`.mid` 和 `.musicxml` 四種匯出。對 `out/reference/neo.json` 比對，錄音偏移為 0.172125 秒。

| 吉他 note F1 | Python 基準 | Go 固定相同分軌 | Go 重新分軌 |
|---|---:|---:|---:|
| 全曲 | 0.675367882 | 0.675367882 | 0.680672269 |
| 30–90 秒 | 0.783647799 | 0.783647799 | 0.764705882 |

兩次 Go 執行的拍點、強拍、拍號及小節位置皆與 Python 基準一致。Go 分軌對 torch 的 SI-SDR 量測如下，另與 Python 呼叫同一 audio.cpp 後端的 WAV 快取交叉比對。

| 軌 | 對 torch（dB） | 對 Python audio.cpp PCM-24（dB） |
|---|---:|---:|
| bass | 58.882 | 154.010 |
| drums | 59.689 | 153.246 |
| guitar | 56.416 | 157.218 |
| other | 52.822 | 143.861 |
| piano | 53.844 | 148.455 |
| vocals | 61.386 | 156.595 |

## 執行環境

BS-RoFormer SW 和 MuScriptor 使用 audio.cpp，Beat This!、Basic Pitch、ADTOF 使用 ONNX Runtime。Beat This! 和 BS-RoFormer SW 已實測由原始檢查點轉換。Basic Pitch 的權重下載經 SHA-256 驗證，刻意損壞的快取檔遭拒絕。Ringing Bloom 的 ONNX 對照確認節拍 873 個、強拍 221 個、Basic Pitch 音符 3,206 個、ADTOF 鼓擊 420 個，起音與拍點計數皆一致。

本階段循計畫，先透過暫時的 Python 子程序保留另外四個分軌模型。預設 `quality` 仍會用 SubRoformer。拆除子程序、預設設定和乾淨安裝的驗收留待 Phase 6。Ringing Bloom 重新分軌的首輪 Go 結果使用 float32 轉譜，F1 為 0.808375244，低於 Python 的 0.813655761。PCM-24 路徑的整曲重測另行記錄。

Ringing Bloom 使用同一份 torch 分軌快取時，Go 和 Python 的全曲 F1 皆為 0.813655761，30–90 秒 F1 皆為 0.809734513，拍點、強拍、拍號及小節位置均一致。這組對照固定了分軌輸入，用來驗證 Go 轉譜流程。

`go build ./...`、`go test ./...`、`npm run build`、pytest（220 通過、1 跳過）與 Ruff 均通過。原始記錄在 `.cache/runtime-e2e/` 的 `neo-fresh.stdout.log`、`neo-fresh-accuracy.log`、`stem-parity.log` 及 `.cache/bsdsp-probe/` 的 ONNX 對照日誌。
