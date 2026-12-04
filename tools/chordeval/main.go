// Command chordeval prints the chord symbols BandScribe infers for a whole score.json as
// timed rows for tools/benchmarks/chord_eval.py.
//
//	go run ./tools/chordeval -track guitar out/neo-split/score.json > est.json
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"bandscribe/internal/rat"
	"bandscribe/internal/score"
	"bandscribe/internal/scoreops"
)

type row struct {
	Time  float64 `json:"time"`
	Bar   int     `json:"bar"`
	PosQ  string  `json:"pos_q"`
	Label string  `json:"label"`
}

func seconds(bar score.Bar, position rat.Q) float64 {
	beat := position.Float() / bar.BeatQ().Float()
	times := bar.BeatTimes
	if len(times) == 0 {
		return bar.StartTime + beat*60/bar.BPM
	}
	index := min(int(beat), len(times)-1)
	next := bar.EndTime
	if index+1 < len(times) {
		next = times[index+1]
	}
	return times[index] + (beat-float64(index))*(next-times[index])
}

func main() {
	track := flag.String("track", "guitar", "track that receives the chord symbols")
	sources := flag.String("sources", "", "comma-separated track IDs to read (default: every pitched track)")
	flag.Parse()
	sheet, err := score.Load(flag.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var ids []string
	if *sources != "" {
		ids = strings.Split(*sources, ",")
	}
	chords, err := scoreops.SongChords(sheet, *track, ids)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	rows := []row{}
	for _, chord := range chords {
		rows = append(rows, row{seconds(sheet.Bars[chord.Bar], chord.Position()), chord.Bar, chord.PosQ, chord.Name})
	}
	json.NewEncoder(os.Stdout).Encode(map[string]any{"end": sheet.Bars[len(sheet.Bars)-1].EndTime, "chords": rows})
}
