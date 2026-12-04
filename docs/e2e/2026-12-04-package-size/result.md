# 2026-12-04 安裝包瘦身：GPU / CPU 兩版

## 結果

| | v0.4.0（之前） | GPU（之後） | CPU（新） |
|---|---|---|---|
| 7z（-mx=9） | 625,780,106 B | **181,711,230 B** | **28,117,011 B** |
| 展開後 | 947,986,749 B | 281,890,892 B | 106,348,263 B |
| 目標 | — | < 300 MB | < 100 MB |

`scripts/package_app.ps1 -Flavor gpu|cpu` 產出 `.cache/pkg/<flavor>/BandScribe-windows-x64-<flavor>.7z`，超過上限就失敗。

## 原本包裡有什麼（7z -mx=9 分項）

cuBLASLt 319 MB、CUDA 版 audiocpp_cli 155 MB（四個架構的 SASS，壓不動）、cuBLAS 47 MB、FFmpeg 40 MB（BtbN lgpl-shared，avcodec 一個就 94 MB 未壓）、DirectML 8.6、Go 兩個執行檔 7.8、gui/dist 4.9、ONNX Runtime 3.7，其他約 5 MB。

## 做了什麼

1. **cuBLAS 不再打包。** GPU 版的 audiocpp_cli 以 `/DELAYLOAD:cublas64_13.dll` 連結（`native/audiocpp/build.ps1`），沒有 cuBLAS 也能啟動、列裝置、跑 CPU。第一次要用 CUDA 時，`internal/audiocpp/cublas_windows.go` 從 NVIDIA 官方 redist 下載 `libcublas-windows-x86_64-13.2.1.1-archive.zip`（384,768,814 B，SHA-256 取自 `redistrib_13.1.1.json`，和編譯用的 CUDA 13.1 toolkit 同版），只解出兩個 DLL 放進模型快取 `cuda_cublas/`，zip 刪掉。模型設定清單會多一項「NVIDIA cuBLAS（GPU 加速）」，和權重一起下載；沒先下載的話，CUDA 執行前會自動補下載，下載失敗就退回 CPU（原本的 fallback）。
2. **cudart64_13.dll 拿掉。** CLI 是靜態連 cudart，`dumpbin /dependents` 確認從沒載入它。
3. **CPU 版 audio.cpp**：`build.ps1 -Flavor cpu`，`ENGINE_ENABLE_CUDA=OFF`，CPU 設定和 GPU 版相同（AVX2、非 native），3.7 MB。
4. **FFmpeg 自己編。** `native/ffmpeg/build.sh`（WSL + mingw，`build.ps1` 包一層）用和舊包同一個 FFmpeg commit `8524289d26`，`--disable-everything` 後只開 MP3/WAV/FLAC 讀、WAV/MP3 寫、`aformat amix asetrate aresample atempo alimiter` 等濾鏡和 LAME 3.100，靜態單一 `ffmpeg.exe` 2.5 MB（原本 165 MB）。
5. 7z 改 `-mx=9`；`msvcp140_1.dll` 補進根目錄（onnxruntime.dll 需要，原本靠系統）。
6. 打包腳本用 `dumpbin` 檢查：CLI 啟動時不得直接載入 cuBLAS/cudart。

DirectML + ONNX Runtime 兩版都留：它在任何 DX12 顯卡上加速、失敗時退 CPU，和原本行為相同。所以「CPU 版」指不含 CUDA，不是完全不用顯卡。

## 和 Codex 討論（`codex exec -s read-only`）

Codex 的建議與我的決定：
- delay-load 風險最大，要在沒有 cuBLAS 的環境實跑 → 做了：PATH 只留 System32 時 `--list-devices` 正常，套件實跑見下。
- 下載後要重新判斷，不要被裝置快取卡住 → `CUBLASDir()` 每次直接看檔案，不經快取。
- 用暫存檔再改名，避免半截 DLL → 做了。
- FFmpeg 要留 `aformat` 和自動插入的 `aresample`，FLAC/WAV 也留 → 都留了。
- 砍 CUDA 架構可能改變相容性、依賴 PTX JIT → 不砍，四個架構照舊。
- 「CPU-only」要說清楚 DirectML 仍會用 GPU → 寫在上面。

## FFmpeg 輸出比對（舊 BtbN 版 vs 新版，同一段 MP3）

- MP3 解碼成 f32 WAV：位元完全相同。
- 伴奏混音（3 軌、移調 +3、0.62 倍速、alimiter）輸出 WAV：位元完全相同。
- 輸出 MP3：LAME 3.100 同版但編譯器不同，解回 PCM 差異 RMS 8.3e-5（訊號 RMS 0.35，約 −72 dB），聽不出來。

## 端到端（新解壓、空模型快取、空專案資料夾、PATH 只有 System32）

驅動腳本對打包好的 `BandScribe.exe` 本身的 HTTP API 操作（WebView 用的同一組），審譜畫面在瀏覽器窗格開同一個 port 看過。測試音檔：30 秒 MP3（`Ringing Bloom.mp3` 30–60 s）。

**CPU 包**（這台有 RTX 4070，但包裡沒有 CUDA）
- 啟動到 `/api/info` 回應：2.88 s；預設 profile `lightweight`。
- 模型下載：beat_this、htdemucs_6s、basic_pitch、adtof。
- 轉譜 74.6 s；manifest：`cpu (audio.cpp)`、`cpu (onnxruntime)`；HTDemucs 56.1 s（RTF 1.87）。
- 審譜載入 6 軌、樂譜畫面正常；MusicXML 匯出 595,012 B、1758 個音符；伴奏 MP3（去吉他、80%、降 2 半音，37.49 s）和 WAV（60%、升 3 半音，49.98 s）都成功。

**GPU 包**
- 啟動到 `/api/info`：9.58 s（第一次啟動，要初始化 CUDA 列裝置並寫裝置快取）；預設 profile `balanced`。
- 設定清單出現 `cuda_cublas`（384,768,814 B），下載＋驗證＋解壓 26.2 s，解出 cublas64_13.dll 與 cublasLt64_13.dll。
- 第一次轉譜 555.6 s：其中含 MuScriptor 1.2 GB 在轉譜時才下載（gated 模型，腳本沒在設定時下載），而且 GPU 同時被 ComfyUI 佔用（約 8 GB）。manifest：BS-RoFormer `cuda (audio.cpp)` 62.4 s、MuScriptor `cuda (audio.cpp)`。
- 暖機重跑（分軌沿用快取）：131 s，MuScriptor CUDA 52.9 s、Basic Pitch 22.9 s。
- 審譜載入 6 軌；MusicXML 620,990 B；伴奏 MP3 成功。

## 沒驗到

- 沒在真的沒有 NVIDIA 驅動的機器上跑（CPU 包在有 4070 的機器上跑，audio.cpp 端確實是 CPU）。
- GPU 轉譜時間沒和 v0.4.0 同條件對比；GPU 同時被其他程式使用，數字只能當參考。CPU 端 audio.cpp 設定沒變，CUDA 端只改連結方式，模型輸出沒做 SI-SDR / F1 對照。
- 打包時的 Go 與 gui/dist 來自共用工作目錄，含其他 session 當時未提交的修改。
- 原生 MyGo 視窗裡的按鈕沒有逐一點；審譜與匯出是在瀏覽器窗格開同一個後端看的。

## 自問自答的決定（grilling，採建議答案）

- cuBLAS 怎麼處理？→ 第一次用 GPU 時從 NVIDIA 下載。它壓縮後 366 MB，單獨就超過 GPU 上限；Windows 沒有靜態 cuBLAS 可以裁；自己寫 GEMM 會改變數值和速度。
- 一支 CLI 還是 GPU 包附 CPU CLI？→ 一支，cuBLAS delay-load。少一份 155 MB 以外的重複檔，也不用改 Go 的 runtime 選擇邏輯。
- 沒下載 cuBLAS 前要不要把裝置當成 CPU？→ 不要。預設 profile 和模型清單維持 `balanced`，cuBLAS 列進同一份下載清單，CUDA 執行前再補下載，失敗退回 CPU。這樣下載完成後的行為和 v0.4.0 一樣。
- 砍 CUDA 架構（例如拿掉 89）？→ 不砍。GPU 包已在上限內，砍了會改變 Ada 卡跑的程式碼。
- CPU 包要不要拿掉 DirectML？→ 保留。v0.4.0 的 ONNX 部分本來就先試 DirectML 再退 CPU，拿掉會改變行為，而它只佔 8.6 MB。
- FFmpeg：改用 Go 解碼/編碼，還是精簡 FFmpeg？→ 精簡 FFmpeg，同一個 commit。Go 沒有等價的 LAME、atempo，換掉會改變輸出；精簡版在解碼和 WAV 輸出上位元相同。
- React 18 → 19、TypeScript 5 → 7 這種大版本？→ 升級。任務要求用現行穩定版，而且兩週規則允許；`npm run build` 只壞在 3 個 `useRef`，各改一行。vite、@vitejs/plugin-react、mygo 的新版還不滿兩週，留在原版本。
- E2E 用 API 還是點原生視窗？→ 用打包後 `BandScribe.exe` 自己的 HTTP API（WebView 用的同一組）來跑，審譜和匯出再到瀏覽器窗格開同一個後端看。數字可以重現，而且測的是同一套後端。
