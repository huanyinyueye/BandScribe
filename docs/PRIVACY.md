# BandScribe 隱私說明 / Privacy

BandScribe 在你的電腦上轉譜。錄音、分軌、樂譜和設定都留在這台電腦，不需要帳號。

會連上網路的時候：
- 下載模型與元件：第一次轉譜或在「音訊模型」下載時，從 Hugging Face、GitHub 等模型發布處下載模型；用 NVIDIA 顯示卡時從 NVIDIA 下載 cuBLAS 加速元件。只會送出一般的下載請求。
- 你按下的連結與搜尋：例如「找樂譜」搜尋 Mutopia、開啟說明網頁。
- 資料貢獻（選擇性）：第一次開啟時會詢問你，同意前不會送出任何資料。同意後，只送出你改過的小節：模型原本轉出的音、你改好的音、該小節分軌的粗略頻譜（無法還原成錄音）、樂器與調弦、App 與模型版本，在這台電腦加密後才送出，只有 BandScribe 維護者能解開。不會送出錄音檔、分軌、歌名、檔名、資料夾、歌詞、帳號或電腦名稱。隨時可以在「設定 → 資料貢獻」關閉、排除歌曲、查看或要求刪除。

安裝程式有「不參與資料貢獻」的選項，勾選後第一次開啟時不會詢問。

---

BandScribe transcribes on your computer. Recordings, stems, scores and settings stay on this computer, and no account is needed.

When it goes online:
- Downloading models and components: on the first transcription, or from the Audio models page, models download from where they are published (Hugging Face, GitHub and the like); with an NVIDIA graphics card, the cuBLAS component downloads from NVIDIA. These are plain download requests.
- Links and searches you start, such as searching Mutopia for scores or opening a help page.
- Data contribution (optional): BandScribe asks on first launch and sends nothing before you agree. If you agree, it sends only the bars you corrected: the notes the model wrote, your corrected notes, a coarse spectrogram of that bar's stem (it cannot be turned back into audio), the instrument and tuning, and the app and model versions. They are encrypted on this computer and only the BandScribe maintainers can open them. Recordings, stems, song titles, file names, folders, lyrics, accounts and computer names are never sent. You can turn it off, exclude songs, see what was shared or ask for deletion in Settings > Data contribution at any time.

The installer has a "Do not take part in data contribution" option; with it, BandScribe does not ask on first launch.
