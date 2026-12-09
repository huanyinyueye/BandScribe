// Command contrib is the developer side of user contributions:
//
//	contrib keygen <private-key-file>          new X25519 pair; prints the public key, writes the private one
//	contrib open <private-key-file> <bundle>   decrypt a .bsc envelope and print its JSON
//	contrib serve <private-key-file> <addr> <dir>  local stand-in for the R2 worker (tools/contrib/worker),
//	                                               shared corrections (/v1/shared) included
//	contrib open-dir <private-key-file> <dir> <out>  decrypt a folder pulled from R2 (<dir>/c/<owner>/<id>.bsc)
package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"bandscribe/internal/contrib"
)

func main() {
	if len(os.Args) < 3 {
		log.Fatal("usage: contrib keygen <key> | open <key> <bundle> | serve <key> <addr> <dir> | open-dir <key> <dir> <out>")
	}
	switch os.Args[1] {
	case "keygen":
		pair, err := contrib.GenerateKey()
		check(err)
		check(os.WriteFile(os.Args[2], []byte(pair.Private+"\n"), 0o600))
		public, _ := contrib.ParsePublicKey(pair.Public)
		fmt.Printf("public key: %s\nkey id:     %s\n", pair.Public, contrib.KeyID(public))
		fmt.Println("The private key decrypts every contribution: keep it only on the receiving server and lock its",
			"file down (on Windows: icacls <file> /inheritance:r /grant:r %USERNAME%:F).")
	case "open":
		bundle, err := openFile(readKey(os.Args[2]), os.Args[3])
		check(err)
		os.Stdout.Write(bundle)
	case "serve":
		serve(readKey(os.Args[2]), os.Args[3], os.Args[4])
	case "open-dir":
		openDir(readKey(os.Args[2]), os.Args[3], os.Args[4])
	default:
		log.Fatalf("unknown command %q", os.Args[1])
	}
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func readKey(path string) string {
	data, err := os.ReadFile(path)
	check(err)
	return strings.TrimSpace(string(data))
}

func openFile(key, path string) ([]byte, error) {
	envelope, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	plain, err := open(key, envelope)
	if err != nil {
		return nil, err
	}
	var pretty json.RawMessage = plain
	return json.MarshalIndent(pretty, "", "  ")
}

func open(key string, envelope []byte) ([]byte, error) {
	compressed, err := contrib.Open(key, envelope)
	if err != nil {
		return nil, err
	}
	return contrib.DecodeBundle(compressed)
}

// ownerOf is sha256(install secret), the secret being the request's bearer.
func ownerOf(r *http.Request) (string, bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	secret, err := base64.RawURLEncoding.DecodeString(token)
	if !ok || err != nil || len(secret) != 32 {
		return "", false
	}
	sum := sha256.Sum256(secret)
	return hex.EncodeToString(sum[:]), true
}

var contributionID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// serve is a local stand-in for tools/contrib/worker with the same API and
// layout (<dir>/c/<owner>/<id>.bsc); it also opens each upload to log it.
func serve(key, addr, dir string) {
	var mu sync.Mutex
	http.HandleFunc("POST /v1/contributions", func(w http.ResponseWriter, r *http.Request) {
		owner, ok := ownerOf(r)
		id := r.Header.Get("X-Contribution-Id")
		if !ok || !contributionID.MatchString(id) {
			http.Error(w, "missing bearer or contribution id", http.StatusUnauthorized)
			return
		}
		envelope, err := io.ReadAll(io.LimitReader(r.Body, contrib.MaxSealedBytes+1))
		if err != nil || len(envelope) > contrib.MaxSealedBytes {
			http.Error(w, "too large", http.StatusRequestEntityTooLarge)
			return
		}
		bundle, err := checkBundle(key, envelope, owner, id)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		check(os.MkdirAll(filepath.Join(dir, "c", owner), 0o755))
		check(os.WriteFile(filepath.Join(dir, "c", owner, id+".bsc"), envelope, 0o644))
		log.Printf("stored %s: rev %d, %d bars, %d B sealed", id, bundle.Revision, len(bundle.Bars), len(envelope))
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, `{"receipt":"%x"}`, sha256.Sum256(envelope))
	})
	remove := func(w http.ResponseWriter, r *http.Request) {
		owner, ok := ownerOf(r)
		if !ok {
			http.Error(w, "missing bearer", http.StatusUnauthorized)
			return
		}
		pattern := "*"
		if id := r.PathValue("id"); id != "" {
			if !contributionID.MatchString(id) {
				http.Error(w, "bad contribution id", http.StatusBadRequest)
				return
			}
			pattern = id
		}
		mu.Lock()
		defer mu.Unlock()
		files, _ := filepath.Glob(filepath.Join(dir, "c", owner, pattern+".bsc"))
		for _, file := range files {
			check(os.Remove(file))
		}
		log.Printf("deleted %d contribution(s) for owner %s…", len(files), owner[:8])
		w.WriteHeader(http.StatusNoContent)
	}
	http.HandleFunc("DELETE /v1/contributions/{id}", remove)
	http.HandleFunc("DELETE /v1/contributions", remove)
	registerShared(dir)
	log.Printf("contribution stub on http://%s/v1/contributions and /v1/shared, storing in %s", addr, dir)
	check(http.ListenAndServe(addr, nil))
}

// checkBundle opens an envelope and checks it belongs where it was filed.
func checkBundle(key string, envelope []byte, owner, id string) (contrib.Bundle, error) {
	var bundle contrib.Bundle
	plain, err := open(key, envelope)
	if err == nil {
		err = json.Unmarshal(plain, &bundle)
	}
	if err == nil && (bundle.Schema != contrib.Schema || bundle.ContributionID != id || bundle.OwnerHash != owner) {
		err = fmt.Errorf("bundle does not match its owner or id")
	}
	return bundle, err
}

// openDir decrypts every <dir>/c/<owner>/<id>.bsc (as pulled from R2) into
// <out>/<owner>-<id>.json, skipping envelopes filed under the wrong owner or id.
func openDir(key, dir, out string) {
	check(os.MkdirAll(out, 0o755))
	files, err := filepath.Glob(filepath.Join(dir, "c", "*", "*.bsc"))
	check(err)
	opened, skipped := 0, 0
	for _, file := range files {
		owner, id := filepath.Base(filepath.Dir(file)), strings.TrimSuffix(filepath.Base(file), ".bsc")
		envelope, err := os.ReadFile(file)
		check(err)
		bundle, err := checkBundle(key, envelope, owner, id)
		if err != nil {
			log.Printf("skip %s: %v", file, err)
			skipped++
			continue
		}
		data, err := json.Marshal(bundle)
		check(err)
		check(os.WriteFile(filepath.Join(out, owner[:16]+"-"+id+".json"), data, 0o644))
		opened++
	}
	log.Printf("opened %d, skipped %d, into %s", opened, skipped, out)
}
