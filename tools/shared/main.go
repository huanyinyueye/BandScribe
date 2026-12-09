// Command shared is the developer side of shared corrections:
//
//	shared fingerprint <ffmpeg> <reference audio> <other audio>...      recognise and align recordings
//	shared server-check <base …/v1/shared> <ffmpeg> <audio A> <audio B>  run the server API end to end with four fake installs
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"bandscribe/internal/rat"
	"bandscribe/internal/shared"
)

func main() {
	if len(os.Args) >= 5 && os.Args[1] == "fingerprint" {
		fingerprint(os.Args[2], os.Args[3], os.Args[4:])
		return
	}
	if len(os.Args) == 6 && os.Args[1] == "server-check" {
		serverCheck(os.Args[2], os.Args[3], os.Args[4], os.Args[5])
		return
	}
	log.Fatal("usage: shared fingerprint <ffmpeg> <reference> <other>... | server-check <base> <ffmpeg> <audio A> <audio B>")
}

func fingerprint(ffmpeg, referencePath string, others []string) {
	start := time.Now()
	reference, err := shared.Fingerprint(context.Background(), ffmpeg, referencePath)
	check(err)
	referenceKeys := shared.Keys(reference)
	fmt.Printf("reference %s: %d values (%.1f s), %d B packed, fingerprint in %s\n", filepath.Base(referencePath),
		len(reference), float64(len(reference))*shared.FrameSeconds, len(shared.Pack(reference)), time.Since(start).Round(time.Millisecond))
	fmt.Printf("%-24s %6s %6s %9s %8s %5s\n", "file", "keys", "BER", "offset s", "overlap", "same")
	for _, path := range others {
		values, err := shared.Fingerprint(context.Background(), ffmpeg, path)
		check(err)
		started := time.Now()
		alignment := shared.Match(reference, values)
		fmt.Printf("%-24s %4d/8 %6.3f %9.4f %7.1fs %5v  (match %s)\n", filepath.Base(path), shared.Similar(referenceKeys, shared.Keys(values)),
			alignment.BER, -alignment.Offset, alignment.Overlap, alignment.Same(), time.Since(started).Round(time.Millisecond))
	}
}

func install(base, name string) (*shared.Client, string) {
	secret := make([]byte, 32)
	_, _ = rand.Read(secret)
	sum := sha256.Sum256(secret)
	owner := hex.EncodeToString(sum[:])
	fmt.Printf("install %s: owner %s…\n", name, owner[:8])
	return &shared.Client{Base: base, Secret: base64.RawURLEncoding.EncodeToString(secret), UserAgent: "BandScribe/check",
		HTTP: &http.Client{Transport: paced{}}}, owner
}

// paced spaces requests out by SHARED_CHECK_PAUSE (a Go duration), to stay
// under the Worker's 20 requests a minute per IP.
type paced struct{}

func (paced) RoundTrip(request *http.Request) (*http.Response, error) {
	if pause, err := time.ParseDuration(os.Getenv("SHARED_CHECK_PAUSE")); err == nil {
		time.Sleep(pause)
	}
	return http.DefaultTransport.RoundTrip(request)
}

func segment(song string, start float64, pitch int) shared.Segment {
	track := shared.TrackInfo{Family: "guitar", Kind: "tab", Tuning: []int{64, 59, 55, 50, 45, 38}}
	corrected := []shared.Note{{Pos: rat.Int(0), Dur: rat.Int(1), Pitch: pitch, String: new(5), Fret: new(pitch - 45), Voice: 1}}
	return shared.Segment{Schema: shared.Schema, SongID: song, Created: time.Now().UTC().Format("2006-01-02"), AppVersion: "check",
		OffsetRef: [2]float64{start, start + 2}, Numerator: 4, Denominator: 4, BPM: 120, Seconds: 2, Track: track,
		Variant: shared.Variant(track, corrected), Model: []shared.Note{}, Corrected: corrected}
}

func serverCheck(base, ffmpeg, audioA, audioB string) {
	ctx := context.Background()
	a, _ := install(base, "A")
	b, _ := install(base, "B")
	c, _ := install(base, "C")
	d, _ := install(base, "D")

	fpA, err := shared.Fingerprint(ctx, ffmpeg, audioA)
	check(err)
	keysA := shared.Keys(fpA)
	candidates, err := a.Lookup(ctx, keysA)
	check(err)
	fmt.Printf("A lookup before any upload: %d candidates\n", len(candidates))
	song := ""
	for _, candidate := range candidates {
		reference, err := shared.Unpack(candidate.Fingerprint)
		check(err)
		if shared.Match(reference, fpA).Same() {
			song = candidate.SongID
		}
	}
	if song == "" {
		song, err = a.CreateSong(ctx, keysA, shared.Pack(fpA))
		check(err)
		fmt.Printf("A created song %s\n", song)
	} else {
		fmt.Printf("A found existing song %s (earlier run)\n", song)
	}
	check(a.PutSegments(ctx, song, keysA, []shared.Segment{segment(song, 10, 50), segment(song, 12, 52), segment(song, 14, 54)}))
	fmt.Println("A uploaded 3 segments")

	fpB, err := shared.Fingerprint(ctx, ffmpeg, audioB)
	check(err)
	candidates, err = b.Lookup(ctx, shared.Keys(fpB))
	check(err)
	for _, candidate := range candidates {
		reference, err := shared.Unpack(candidate.Fingerprint)
		check(err)
		alignment := shared.Match(reference, fpB)
		fmt.Printf("B lookup: candidate %s… shares %d keys, BER %.3f, offset %.4f s, same %v\n",
			candidate.SongID[:8], candidate.Shared, alignment.BER, alignment.Offset, alignment.Same())
	}
	groups, err := b.Segments(ctx, song)
	check(err)
	fmt.Printf("B sees %d groups: %s\n", len(groups), describe(groups))

	check(b.PutSegments(ctx, song, nil, []shared.Segment{segment(song, 10, 50)})) // B agrees on the first bar
	groups, err = c.Segments(ctx, song)
	check(err)
	fmt.Printf("after B saved the same bar, C sees: %s\n", describe(groups))
	groups, err = b.Segments(ctx, song)
	check(err)
	fmt.Printf("B (own segments left out) sees: %s\n", describe(groups))

	var target string
	for _, group := range groups {
		if group.Segment.OffsetRef[0] == 14 {
			target = group.IDs[0]
		}
	}
	for index, reporter := range []*shared.Client{b, c, d} {
		check(reporter.Report(ctx, song, []string{target}))
		groups, err = d.Segments(ctx, song)
		check(err)
		fmt.Printf("after report %d on A's bar at 14 s, D sees: %s\n", index+1, describe(groups))
	}
	check(d.Unaligned(ctx, song, 2))

	check(a.DeleteSong(ctx, song))
	groups, err = c.Segments(ctx, song)
	check(err)
	fmt.Printf("after A deleted its segments, C sees: %s\n", describe(groups))
	check(b.DeleteAll(ctx))
	groups, err = c.Segments(ctx, song)
	check(err)
	fmt.Printf("after B deleted everything, C sees: %s\n", describe(groups))
	if err := a.Report(ctx, song, []string{"zz"}); err != nil {
		fmt.Printf("malformed report: %v\n", err)
	}
	bad := &shared.Client{Base: base, Secret: "nope"}
	if _, err := bad.Lookup(ctx, keysA); err != nil {
		fmt.Printf("bad bearer: %v\n", err)
	}
}

func describe(groups []shared.Group) string {
	if len(groups) == 0 {
		return "nothing"
	}
	text := ""
	for _, group := range groups {
		text += fmt.Sprintf("[%.0f s ×%d] ", group.Segment.OffsetRef[0], group.Count)
	}
	return text
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
