// Command arrangecheck converts every pitched track of real song scores to every 換成…
// instrument and runs the playability check on the result (developer tool, not packaged).
//
//	go run ./tools/arrangecheck <score.json>...
package main

import (
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"

	"bandscribe/internal/arrange"
	"bandscribe/internal/export/gp"
	"bandscribe/internal/export/musicxml"
	"bandscribe/internal/score"
	"bandscribe/internal/scoreops"
)

func main() {
	exportDir := flag.String("export", "", "also write each converted score as GP (verified read-back) and MusicXML here")
	stems := flag.Bool("stems", false, "only print what arrange.FitStems picks for the other and vocal parts")
	flag.Parse()
	if flag.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "usage: arrangecheck [-export dir] <score.json>...")
		os.Exit(2)
	}
	parts, passed, notesIn, notesKept, exported := 0, 0, 0, 0, 0
	for _, path := range flag.Args() {
		sheet, err := score.Load(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if *stems {
			fitted := *sheet
			fitted.Tracks = append([]score.Track(nil), sheet.Tracks...)
			for index := range fitted.Tracks {
				fitted.Tracks[index].Info = maps.Clone(fitted.Tracks[index].Info)
			}
			arrange.FitStems(&fitted)
			for index, track := range fitted.Tracks {
				if track.Family == "other" || track.Family == "vocals" {
					fmt.Printf("%-16s %-22s → %-18s clef %-5v grand %-5v %v\n", sheet.Title, sheet.Tracks[index].Name, track.Name,
						track.Info["staff_clef"], track.Info["grand_staff"], track.Info["register"])
				}
			}
			continue
		}
		fmt.Printf("## %s (%s, %d bars)\n", sheet.Title, filepath.Base(filepath.Dir(filepath.Dir(path)))+"/"+filepath.Base(filepath.Dir(path)), len(sheet.Bars))
		for _, track := range sheet.Tracks {
			if track.Kind == "drums" || len(track.Notes) == 0 {
				continue
			}
			line := fmt.Sprintf("%-22s %5d notes:", track.Name, len(track.Notes))
			for _, target := range arrange.Instruments() {
				copied := *sheet
				copied.Tracks = append([]score.Track(nil), sheet.Tracks...)
				report, err := scoreops.SwitchInstrument(&copied, scoreops.InstrumentSwitch{TrackID: track.ID, Instrument: target.ID})
				parts++
				if err != nil {
					fmt.Printf("  FAIL %s → %s: %v\n", track.Name, target.ID, err)
					continue
				}
				converted := copied.Tracks[indexOf(copied.Tracks, track.ID)]
				if problems := arrange.Check(converted, copied.Bars, target); len(problems) > 0 {
					fmt.Printf("  FAIL %s → %s: %d problems, first bar %d %s\n", track.Name, target.ID, len(problems), problems[0].Bar, problems[0].Reason)
					continue
				}
				if *exportDir != "" {
					out := filepath.Join(*exportDir, fmt.Sprintf("%s-%s-%s", filepath.Base(filepath.Dir(path)), track.ID, target.ID))
					written, err := gp.Write(&copied, out+".gp")
					if err == nil && !written.Verified {
						err = fmt.Errorf("GP read-back differs: %v", written.Mismatches)
					}
					if err == nil {
						err = musicxml.Write(&copied, out+".musicxml")
					}
					if err != nil {
						fmt.Printf("  FAIL export %s → %s: %v\n", track.Name, target.ID, err)
						continue
					}
					exported++
				}
				passed++
				notesIn += len(track.Notes)
				notesKept += report.Kept
				line += fmt.Sprintf(" %s %d%%", target.ID, 100*report.Kept/max(1, len(track.Notes)))
			}
			fmt.Println(line)
		}
	}
	fmt.Printf("\nplayability: %d/%d converted parts pass (%.1f%%); notes kept %d/%d (%.1f%%)\n",
		passed, parts, 100*float64(passed)/float64(max(1, parts)), notesKept, notesIn, 100*float64(notesKept)/float64(max(1, notesIn)))
	if *exportDir != "" {
		fmt.Printf("exports: %d GP (verified) + MusicXML written\n", exported)
	}
	if passed != parts {
		os.Exit(1)
	}
}

func indexOf(tracks []score.Track, id string) int {
	for index, track := range tracks {
		if track.ID == id {
			return index
		}
	}
	return -1
}
