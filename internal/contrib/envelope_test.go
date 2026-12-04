package contrib

import (
	"bytes"
	"strings"
	"testing"
)

func testKeys(t *testing.T) (KeyPair, KeyPair) {
	t.Helper()
	a, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	b, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return a, b
}

func TestSealOpen(t *testing.T) {
	key, other := testKeys(t)
	public, err := ParsePublicKey(key.Public)
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte(`{"schema":1}`)
	sealed, err := Seal(public, payload)
	if err != nil {
		t.Fatal(err)
	}
	opened, err := Open(key.Private, sealed)
	if err != nil || !bytes.Equal(opened, payload) {
		t.Fatalf("round trip: %q %v", opened, err)
	}

	if _, err := Open(other.Private, sealed); err == nil {
		t.Fatal("opened with another key")
	}
	for _, index := range []int{len(sealed) - 1, len(sealed) / 2, 5} {
		tampered := bytes.Clone(sealed)
		tampered[index] ^= 1
		if _, err := Open(key.Private, tampered); err == nil {
			t.Fatalf("tampered byte %d accepted", index)
		}
	}
	for _, cut := range []int{0, 3, 4, 5, 12, 40} {
		if _, err := Open(key.Private, sealed[:cut]); err == nil {
			t.Fatalf("truncated to %d accepted", cut)
		}
	}
	if _, err := Open(key.Private, append([]byte("XXXX"), sealed[4:]...)); err == nil {
		t.Fatal("bad magic accepted")
	}
}

func TestParsePublicKeyRejectsMalformed(t *testing.T) {
	for _, value := range []string{"", "not base64!", "AAAA", strings.Repeat("A", 44)[:43]} {
		if _, err := ParsePublicKey(value); err == nil {
			t.Fatalf("accepted %q", value)
		}
	}
}

func TestDecodeBundleCapsDecompression(t *testing.T) {
	bomb, err := gzipBytes(bytes.Repeat([]byte{'a'}, MaxPlainBytes+1))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeBundle(bomb); err == nil {
		t.Fatal("oversized bundle accepted")
	}
	if _, err := DecodeBundle([]byte("plain")); err == nil {
		t.Fatal("non-gzip accepted")
	}
}
