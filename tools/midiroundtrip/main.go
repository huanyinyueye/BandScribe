// Command midiroundtrip imports MIDI files into scores and checks that no note is lost on
// the way back out: score → MIDI → score, and score → Guitar Pro (verified read-back) and
// MusicXML files for the WebView re-import (developer tool, not packaged).
//
//	go run ./tools/midiroundtrip [-out dir] <file.mid>...
package main

import (
	"cmp"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"bandscribe/internal/export/gp"
	"bandscribe/internal/export/midi"
	"bandscribe/internal/export/musicxml"
	"bandscribe/internal/midiimport"
	"bandscribe/internal/score"
)

type key struct {
	start, length string
	pitch         int
}

func notes(sheet *score.Score, track score.Track) []key {
	out := make([]key, 0, len(track.Notes))
	for _, note := range track.Notes {
		out = append(out, key{sheet.Bars[note.Bar].StartQ.Add(note.PosQ).String(), note.DurQ.String(), note.Pitch})
	}
	slices.SortFunc(out, func(a, b key) int {
		return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(a.pitch, b.pitch), cmp.Compare(a.length, b.length))
	})
	return out
}

func main() {
	outDir := flag.String("out", "", "write <name>.score.json, .gp and .musicxml here")
	flag.Parse()
	failed := false
	for _, path := range flag.Args() {
		data, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		sheet, err := midiimport.Read(data, name)
		if err != nil {
			fmt.Printf("## %s: import failed: %v\n", name, err)
			failed = true
			continue
		}
		total, tempos, meters, keys := 0, 0, 0, 0
		for index, bar := range sheet.Bars {
			if bar.WrittenTempo {
				tempos++
			}
			if index > 0 && (bar.Numerator != sheet.Bars[index-1].Numerator || bar.Denominator != sheet.Bars[index-1].Denominator) {
				meters++
			}
			if bar.Key != nil {
				keys++
			}
		}
		fifths, hasKey := sheet.KeyFifths()
		fmt.Printf("## %s: %d bars, first meter %d/%d, %d tempo changes, %d meter changes, key %v (%d, %s) + %d changes\n",
			name, len(sheet.Bars), sheet.Bars[0].Numerator, sheet.Bars[0].Denominator, tempos, meters, hasKey, fifths, sheet.KeyMode(), keys)
		for _, track := range sheet.Tracks {
			total += len(track.Notes)
			instrument, _ := track.Info["instrument"].(string)
			fmt.Printf("  %-24s %-6s %-14s GM %3d  %5d notes\n", track.Name, track.Kind, instrument, track.MidiProgram, len(track.Notes))
		}
		back, err := midiimport.Read(midi.Bytes(sheet), name)
		lost := 0
		if err != nil {
			fmt.Printf("  MIDI re-import failed: %v\n", err)
			failed = true
		} else if len(back.Tracks) != len(sheet.Tracks) {
			fmt.Printf("  MIDI re-import: %d tracks, expected %d\n", len(back.Tracks), len(sheet.Tracks))
			failed = true
		} else {
			for index, track := range sheet.Tracks {
				before, after := notes(sheet, track), notes(back, back.Tracks[index])
				for _, note := range before {
					if position, found := slices.BinarySearchFunc(after, note, func(a, b key) int {
						return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(a.pitch, b.pitch), cmp.Compare(a.length, b.length))
					}); found {
						after = slices.Delete(after, position, position+1)
					} else {
						lost++
					}
				}
			}
		}
		target := filepath.Join(os.TempDir(), "midiroundtrip-"+name)
		if *outDir != "" {
			target = filepath.Join(*outDir, name)
			if err := sheet.Save(target + ".score.json"); err != nil {
				fmt.Fprintln(os.Stderr, err)
			}
		}
		report, err := gp.Write(sheet, target+".gp")
		gpState := "verified"
		if err != nil {
			gpState = "failed: " + err.Error()
			failed = true
		} else if !report.Verified {
			gpState = fmt.Sprintf("read-back differs: %v", report.Mismatches)
			failed = true
		}
		xmlState := "written"
		if err := musicxml.Write(sheet, target+".musicxml"); err != nil {
			xmlState = "failed: " + err.Error()
			failed = true
		}
		if lost > 0 {
			failed = true
		}
		fmt.Printf("  %d notes; MIDI→score→MIDI→score lost %d; GP %s; MusicXML %s\n", total, lost, gpState, xmlState)
	}
	if failed {
		os.Exit(1)
	}
}
