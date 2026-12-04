// Command stereoprobe prints the stereo guitar layout (internal/stereo) of guitar stems, and with
// -parts writes the left and right parts of each next to it as <stem>-left.wav / <stem>-right.wav.
//
//	go run ./tools/stereoprobe [-parts] stems/guitar.wav ...
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"bandscribe/internal/audio"
	"bandscribe/internal/stereo"
)

func main() {
	parts := flag.Bool("parts", false, "write the left and right parts")
	flag.Parse()
	for _, path := range flag.Args() {
		samples, err := audio.ReadWAV(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, path, err)
			os.Exit(1)
		}
		started := time.Now()
		layout := stereo.Analyze(samples)
		line, _ := json.Marshal(layout)
		fmt.Printf("%s %s %.1fs\n", path, line, time.Since(started).Seconds())
		if *parts {
			started = time.Now()
			split := stereo.Parts(samples)
			base := strings.TrimSuffix(path, ".wav")
			for side, name := range []string{"left", "right"} {
				if err := split[side].WriteWAV(base+"-"+name+".wav", true); err != nil {
					fmt.Fprintln(os.Stderr, err)
					os.Exit(1)
				}
			}
			fmt.Printf("  parts %.1fs\n", time.Since(started).Seconds())
		}
	}
}
