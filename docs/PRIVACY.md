# BandScribe 隱私說明 / Privacy

BandScribe 在你的電腦上轉譜。錄音、分軌、樂譜和設定都留在這台電腦，不需要帳號。

會連上網路的時候：
- 下載模型與元件：第一次轉譜或在「音訊模型」下載時，從 Hugging Face、GitHub 等模型發布處下載模型；用 NVIDIA 顯示卡時從 NVIDIA 下載 cuBLAS 加速元件。只會送出一般的下載請求。
- 你按下的連結與搜尋：例如「找樂譜」搜尋 Mutopia、開啟說明網頁。
- 檢查更新：啟動時向 GitHub 查詢 BandScribe 最新發布的版本，一天最多一次，只送出一般請求和 App 版本號。可以在「設定 → 自動檢查更新」關閉；有新版時按「下載」會開啟 GitHub 發布頁，由你自己下載安裝。
- 資料貢獻（選擇性）：第一次開啟時會詢問你，同意前不會送出任何資料。同意後，只送出你改過的小節：模型原本轉出的音、你改好的音、該小節分軌的粗略頻譜（無法還原成錄音）、樂器與調弦、App 與模型版本，在這台電腦加密後才送出，只有 BandScribe 維護者能解開。不會送出錄音檔、分軌、歌名、檔名、資料夾、歌詞、帳號或電腦名稱。隨時可以在「設定 → 資料貢獻」關閉、排除歌曲、查看或要求刪除。
- 共享修正（選擇性）：和資料貢獻是不同的開關，第一次開啟時一起詢問，同意前不會連線。同意後，App 會從混音算出音訊指紋（Chromaprint）送到 BandScribe 伺服器，用來找出別人轉過的同一首歌，伺服器可以用這個指紋查出歌名；你改過的小節（只有音符、技巧、拍點、樂器與調弦、App 與模型版本）會以明文分享給轉同一份錄音的人，你也會收到他們的改法。不會送出錄音檔、分軌、歌名、檔名、資料夾或歌詞。隨時可以在「設定 → 共享修正」關閉、排除歌曲或請伺服器刪除你分享過的內容。

安裝程式有「不分享任何資料」的選項，勾選後資料貢獻和共享修正都會關閉，第一次開啟時也不會詢問。

---

BandScribe transcribes on your computer. Recordings, stems, scores and settings stay on this computer, and no account is needed.

When it goes online:
- Downloading models and components: on the first transcription, or from the Audio models page, models download from where they are published (Hugging Face, GitHub and the like); with an NVIDIA graphics card, the cuBLAS component downloads from NVIDIA. These are plain download requests.
- Links and searches you start, such as searching Mutopia for scores or opening a help page.
- Checking for updates: at launch, BandScribe asks GitHub for its latest release at most once a day, sending a plain request with the app version. Turn it off in Settings > Check for updates automatically; when a new version is out, Download opens the GitHub release page and you download and install it yourself.
- Data contribution (optional): BandScribe asks on first launch and sends nothing before you agree. If you agree, it sends only the bars you corrected: the notes the model wrote, your corrected notes, a coarse spectrogram of that bar's stem (it cannot be turned back into audio), the instrument and tuning, and the app and model versions. They are encrypted on this computer and only the BandScribe maintainers can open them. Recordings, stems, song titles, file names, folders, lyrics, accounts and computer names are never sent. You can turn it off, exclude songs, see what was shared or ask for deletion in Settings > Data contribution at any time.
- Shared corrections (optional): a separate switch from data contribution, asked about together with it on first launch; nothing goes online before you agree. If you agree, the app computes an audio fingerprint (Chromaprint) of the mix and sends it to the BandScribe server to find other people's transcriptions of the same song, and the server could look up the title from it. The bars you corrected (notes, techniques, beat positions, instrument and tuning, app and model versions) are shared in plain form with people who transcribe the same recording, and you receive theirs. Recordings, stems, song titles, file names, folders and lyrics are never sent. You can turn it off, exclude songs or ask the server to delete what you shared in Settings > Shared corrections at any time.

The installer has a "Do not share any data" option; with it, data contribution and shared corrections are both off and BandScribe does not ask on first launch.
