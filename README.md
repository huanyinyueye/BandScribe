# BandScribe

把樂團錄音變成可以改的樂譜。匯入一首歌的 MP3、WAV 或 FLAC，BandScribe 會分出人聲、鼓、貝斯、吉他、鍵盤等分軌，抓出節拍和小節，寫出每個樂器的音符與吉他／貝斯 TAB。之後邊聽邊改，改好再匯出 Guitar Pro、MIDI、MusicXML 或 PDF。

所有處理都在你的電腦上完成，錄音和樂譜不會上傳到任何地方。

## 下載哪一版

到 [GitHub Releases](https://github.com/huanyinyueye/BandScribe/releases) 下載 Windows x64 壓縮包，兩種擇一：

| | 檔名 | 下載大小 | 適合 |
| --- | --- | --- | --- |
| **GPU 版** | `BandScribe-windows-x64-gpu.7z` | 約 182 MB | 有 NVIDIA 顯示卡，想轉得快 |
| **CPU 版** | `BandScribe-windows-x64-cpu.7z` | 約 28 MB | 沒有 NVIDIA 顯示卡，或只想先試試看 |

- 有 NVIDIA 顯示卡就選 GPU 版，轉一首歌快很多，預設用標準設定。第一次用顯示卡轉譜時，會再從 NVIDIA 下載約 385 MB 的 cuBLAS 加速元件；下載失敗就改用 CPU。
- CPU 版不含 CUDA，預設用輕量設定，轉譜較慢。部分模型在支援 DirectX 12 的顯示卡上仍會自動加速。
- 兩版功能相同，都需要 Windows 11 x64。轉譜模型不在安裝包裡，第一次轉譜時下載。

## 快速開始

1. 把壓縮包整包解壓縮到同一個資料夾，雙擊 `BandScribe.exe`。
2. 匯入音檔，按「開始轉譜」。第一次要連網，程式會自動下載模型，存在 `%USERPROFILE%\.cache\bandscribe\models`。
3. 轉好後按「開始審譜」，邊聽原曲或分軌邊修正音符。
4. 從「匯出」下載整份樂譜，或挑出單一聲部給樂手。

更多操作步驟見[快速開始](docs/QUICKSTART.md)。審譜和樂譜預覽會用到 Microsoft Edge WebView2，缺少時程式會提供下載連結。

## 主要功能

- **轉譜**：分軌、節拍與拍號、各樂器音符，吉他和貝斯另外排好指法。
- **審譜**：聽原曲、單一分軌或合成音，循環、調速，在 TAB、鼓譜、五線譜上逐音修改。
- **選區修正**：選幾個小節一次移調、量化、換聲部，或讓模型重新辨識那一段。
- **匯出**：Guitar Pro `.gp`／`.gp5`、MIDI、MusicXML、PDF，可整份或只出單一聲部。
- **開舊譜**：打開 Guitar Pro、MusicXML、alphaTex 預覽、轉檔或當參考譜；PDF 樂譜可用 Audiveris 辨識成可編輯的譜。
- **批次**：一次加入多首歌，在背景依序處理。

轉出來的譜一定會有錯，匯出前請自己核對。請確認你有權處理和分享原始錄音與衍生的樂譜。

## 授權

程式碼採 Apache-2.0。預設轉譜流程用到的模型權重有非商業授權（MuScriptor 為 CC BY-NC 4.0，ADTOF 為 CC BY-NC-SA 4.0），預設流程只限個人、非商業用途。各模型授權列在程式的「關於」頁與 `bandscribe/models/registry.yaml`。

## 命令列

解壓後的資料夾裡有 `bandscribe-cli.exe`：

```powershell
.\bandscribe-cli.exe transcribe song.flac --out out/song
.\bandscribe-cli.exe transcribe --help
```

結果放在 `out/song/exports/`。完整指令見 [docs/CLI.md](docs/CLI.md)，給 AI 代理操作的流程見 [docs/agent-skill.md](docs/agent-skill.md)。

## 開發

需要 Go、Node.js、Visual Studio 2022 C++ 建置工具、CMake；GPU 版另需 CUDA Toolkit。安裝與原生元件的建置步驟見 [docs/BUILDING.md](docs/BUILDING.md)，程式介面與輸出資料夾結構見 [docs/INTERFACES.md](docs/INTERFACES.md)，專案規則見 [AGENTS.md](AGENTS.md)。

改完程式後確認能建置：

```powershell
go build ./...
go vet ./...
npm --prefix gui run build
```

打包：`scripts/package_app.ps1 -Flavor gpu` 或 `-Flavor cpu`。模型權重不放進安裝包，第一次啟動時從 Hugging Face 下載。
