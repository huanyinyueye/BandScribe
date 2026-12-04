# Review page: Word-simple correct → save → export (2026-12-04)

Project: copy of `55fa409a291e5c89` ("12 Song I am.", 124 bars, 6 tracks) in a scratchpad projects folder,
served by a guidev build of this tree on 127.0.0.1:8771, browsed in the in-app browser at 1440×900.

## What changed

- **Edits apply in place.** The note editor no longer has 儲存小節 or 匯出修正版 .gp. A bar's draft is written as a
  revision 0.9 s after the last change (long enough for a two-digit fret) or as soon as another bar is picked, and the
  score above re-renders with it. Invalid drafts stay in the editor with the reason and a 還原這一小節 button.
- **One 儲存 (Ctrl+S).** A save button next to undo/redo, a dot on it while unsaved, and 已儲存／未儲存 in the status bar.
  Ctrl+S works from anywhere on the page (also inside inputs) and does not open the browser's save dialog. It applies a
  waiting note draft, saves the audio alignment if it changed (the align panel lost its own 儲存), then
  `POST /api/projects/{id}/review/save` marks the current revision saved and writes `corrected.gp`.
- **Undo/redo** unchanged (server revision history); the note draft is still walked first.
- **One 匯出／另存為 menu** replaces the export side panel, the 修訂譜 format picker and the 匯出修正版 step:
  PDF…, Guitar Pro, Guitar Pro 5, MIDI, MusicXML, 單一軌道…, 練習伴奏…, 貢獻包…. Items with options open a side
  panel holding only that export. Everything exports what the page shows: the current revision through the server when
  the page shows it (修正版, or the transcription before any edit), else the shown file (the first transcription, or the
  reference score's original file; GP5 is disabled there).
- Fixed in passing: the review toolbar's `overflow: hidden` clipped every toolbar menu (顯示 too). An open menu now
  lifts the clip (`.transport:has(.pop)`).

Server (internal/gui, narrow, backward compatible): new `review_save_windows.go` (route + marker file
`review-saved.json` in the project folder, not under `corrections/` where a folder means "edited"); `GET …/review`
gains `saved_revision`. Older projects open as saved at their current revision (they were saved bar by bar before).

## End-to-end run (real clicks)

1. Opened the song, 改音, clicked a TAB note in bar 5 (F4, string 1 fret 1), typed `3`
   ([01](01-select-note.jpg)). After ~1 s the page switched to 修正版, the editor showed G4, the save button got its dot
   and the status bar said 未儲存 ([02](02-note-applied-unsaved.jpg)). Server: revision 1, saved_revision 0.
2. 樂曲 → 和弦: `Dm` on bar 5 beat 1 → 預覽 → 套用. "Dm" appeared over bar 5.
3. 選區 → 小節與速度: bar 1 fixed tempo 120 → 預覽 → 套用. ♩=120 shown on bar 1 ([03](03-note-chord-tempo-unsaved.jpg)).
4. Ctrl+S: toast 已儲存, dot gone, status bar ✓ 已儲存 ([04](04-ctrl-s-saved.jpg)).
   `review-saved.json` = revision 3.
5. Reloaded the page and reopened the song: opens on 修正版, ♩=120, Dm, fret 3 in bar 5, 已儲存 ([05](05-reopened.jpg)).
6. 匯出／另存為 menu ([06](06-export-menu.jpg)):
   - Guitar Pro → `12 Song I am.（修正版）.gp` from `corrections/<hash>/corrected.gp`. Unzipped `score.gpif`:
     bar 5 guitar notes `(string 5, fret 3)` ×2 (note + its tie) where `run/exports/input.gp` has fret 1;
     chord item `Dm`; tempo automation `120` at bar 1.
   - PDF… → 另存為 PDF panel ([07](07-save-as-pdf.jpg)), range = Guitar, 下載 PDF → 22 pages, 590 KB. Inflated the
     page-1 content stream in the page: text runs include `Dm`, ` = 120`, and fret `3` in bar 5's TAB.
   - MIDI, MusicXML, Guitar Pro 5 → `revision-3.mid/.musicxml/.gp5` (all from the current revision). MusicXML has
     a D-root chord and `tempo="120.0"` first.

## Decisions (grilling, recommended answer taken)

- *What does 儲存 mean when every edit is already stored as a revision?* → A checkpoint: saved = revision marked by
  儲存; edits after it show 未儲存 and survive a reload (like Word's recovery), nothing is thrown away.
- *Keep the note editor's draft?* → Keep it only as a short buffer; it applies itself, so every edit kind behaves the
  same and the score is always what you edited.
- *Where do options for PDF/parts/backing/contribution go?* → The existing side panel, one export at a time, opened
  from the menu; no new modal.
- *What does "export what is shown" mean on the first transcription after edits exist?* → The shown file itself
  (GP), alphaTab's MIDI of the shown score, the server's revision-0 MusicXML; GP5 disabled.
- *Old projects without a marker?* → Treated as saved at their current revision.

## Not verified

- 單一軌道, 練習伴奏 and 貢獻包 panels were not exercised (code moved, logic unchanged).
- Export from the 轉譜結果 view after edits exist, and from a reference score.
- Save conflict when another window edits the same project at the same time (server answers 409, page shows a toast).
- Desktop (MyGo) shell: only the WebView page was driven here.

## Checks

- `npm run build` in `gui/` (tsc + vite): pass.
- `go build ./...`: pass.
