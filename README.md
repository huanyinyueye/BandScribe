# BandScribe

把樂團錄音變成可以改的樂譜。匯入一首歌的 MP3、WAV 或 FLAC，BandScribe 會分出人聲、鼓、貝斯、吉他、鍵盤等分軌，抓出節拍和小節，寫出每個樂器的音符與吉他／貝斯 TAB。之後邊聽邊改，改好再匯出 Guitar Pro、MIDI、MusicXML 或 PDF。

所有處理都在你的電腦上完成，錄音和樂譜不會上傳到任何地方。

## 下載與安裝

到 [GitHub Releases](https://github.com/huanyinyueye/BandScribe/releases) 下載 Windows x64 版。建議用安裝程式；想免安裝就用可攜版壓縮包。

| | 安裝程式（建議） | 可攜版 | 適合 |
| --- | --- | --- | --- |
| **GPU 版** | `BandScribe-<版本>-windows-x64-gpu-setup.exe` | `BandScribe-<版本>-windows-x64-gpu.7z`（約 182 MB） | 有 NVIDIA 顯示卡，想轉得快 |
| **CPU 版** | `BandScribe-<版本>-windows-x64-cpu-setup.exe` | `BandScribe-<版本>-windows-x64-cpu.7z`（約 28 MB） | 沒有 NVIDIA 顯示卡，或只想先試試看 |

- 有 NVIDIA 顯示卡就選 GPU 版，轉一首歌快很多，預設用標準設定。第一次用顯示卡轉譜時，會再從 NVIDIA 下載約 385 MB 的 cuBLAS 加速元件；下載失敗就改用 CPU。
- CPU 版不含 CUDA，預設用輕量設定，轉譜較慢。部分模型在支援 DirectX 12 的顯示卡上仍會自動加速。
- 兩版功能相同，都需要 Windows 11 x64。轉譜模型不在安裝包裡，第一次轉譜時下載。

**安裝程式**裝在你自己的使用者資料夾（`%LOCALAPPDATA%\Programs\BandScribe`），不需要管理員權限，會建立開始功能表捷徑，並出現在 Windows「設定 → 應用程式 → 已安裝的應用程式」。從那裡移除時，會問你要不要一起刪掉模型、專案和設定。

**可攜版**解壓縮後是一個 `BandScribe` 資料夾，放到哪裡都可以，雙擊裡面的 `BandScribe.exe`。要移除時執行資料夾裡的 `Uninstall.cmd`。

兩種都把模型、專案和設定放在 `%LOCALAPPDATA%\BandScribe`，「設定」頁可以看佔用空間、清除暫存、管理模型。匯出的樂譜在「文件」的 `BandScribe` 資料夾，移除時不會刪。安裝程式只在「已安裝的應用程式」寫一筆移除資訊，不裝背景服務。

### 確認下載的檔案

每個版本都附 `SHA256SUMS.txt`。在 PowerShell 比對下載的檔案：

```powershell
Get-FileHash .\BandScribe-0.5.1-windows-x64-gpu-setup.exe -Algorithm SHA256
```

算出的值要和 `SHA256SUMS.txt` 裡同名檔案的那一行相同。由 GitHub Actions 建置的檔案（目前是 GPU 版）另附建置來源證明，可以用 GitHub CLI 確認檔案是從這個 repo 的原始碼建出來的：

```powershell
gh attestation verify .\BandScribe-0.5.1-windows-x64-gpu-setup.exe --repo huanyinyueye/BandScribe
```

安裝程式還沒有程式碼簽章時，Windows SmartScreen 第一次執行會顯示「Windows 已保護您的電腦」：確認檔案的雜湊值相符後，按「其他資訊 → 仍要執行」。

## 快速開始

1. 用安裝程式安裝，或解壓縮可攜版，開啟 BandScribe。
2. 匯入音檔，按「開始轉譜」。第一次要連網，程式會自動下載模型。
3. 轉好後按「開始審譜」，邊聽原曲或分軌邊修正音符。
4. 從「匯出」下載整份樂譜，或挑出單一聲部給樂手。

更多操作步驟見[快速開始](docs/QUICKSTART.md)。審譜和樂譜預覽會用到 Microsoft Edge WebView2，缺少時程式會提供下載連結。隱私說明見 [docs/PRIVACY.md](docs/PRIVACY.md)。

## Code signing policy

Windows 安裝程式的程式碼簽章正在向 [SignPath Foundation](https://signpath.org) 申請免費的開源簽章。核准前發行的安裝程式沒有簽章；核准後這一段會改成「Free code signing provided by [SignPath.io](https://signpath.io), certificate by [SignPath Foundation](https://signpath.org)」。

- 簽章只用在由 GitHub Actions 從這個 repo 原始碼建出的安裝程式（`.github/workflows/release.yml`），每次簽章都要由核准者手動核准。
- Committers and reviewers：[huanyinyueye](https://github.com/huanyinyueye)、[kidneyweakx](https://github.com/kidneyweakx)；其他人的 pull request 都要經過其中一位審查。
- Approvers：[huanyinyueye](https://github.com/huanyinyueye)、[kidneyweakx](https://github.com/kidneyweakx)。
- 隱私：見 [docs/PRIVACY.md](docs/PRIVACY.md)。BandScribe 只在下載模型、你點的連結與搜尋，以及你同意的資料貢獻時連上網路。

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
