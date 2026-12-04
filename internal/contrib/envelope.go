// Package contrib builds, seals and sends the score corrections users agree to
// share, so the transcription models can learn from them.
package contrib

import (
	"bytes"
	"compress/gzip"
	"crypto/ecdh"
	"crypto/hpke"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
)

// Envelope: "BSC1" | u8 len(key id) | key id | HPKE enc (32 bytes) | ciphertext.
// HPKE base mode, DHKEM(X25519, HKDF-SHA256), HKDF-SHA256, AES-256-GCM (RFC 9180).
const (
	magic         = "BSC1"
	infoPrefix    = "bandscribe-contribution/1 "
	MaxPlainBytes = 4 << 20 // decompressed bundle limit on the reading side
)

var errEnvelope = errors.New("not a BandScribe contribution envelope")

// KeyPair holds base64 raw X25519 keys.
type KeyPair struct{ Public, Private string }

func GenerateKey() (KeyPair, error) {
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return KeyPair{}, err
	}
	return KeyPair{
		Public:  base64.StdEncoding.EncodeToString(key.PublicKey().Bytes()),
		Private: base64.StdEncoding.EncodeToString(key.Bytes()),
	}, nil
}

func ParsePublicKey(value string) (*ecdh.PublicKey, error) {
	raw, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return nil, fmt.Errorf("contribution public key: %w", err)
	}
	return ecdh.X25519().NewPublicKey(raw)
}

// KeyID names a public key in the envelope so keys can rotate.
func KeyID(public *ecdh.PublicKey) string {
	sum := sha256.Sum256(public.Bytes())
	return hex.EncodeToString(sum[:8])
}

func suite() (hpke.KDF, hpke.AEAD) { return hpke.HKDFSHA256(), hpke.AES256GCM() }

func Seal(public *ecdh.PublicKey, plaintext []byte) ([]byte, error) {
	recipient, err := hpke.NewDHKEMPublicKey(public)
	if err != nil {
		return nil, err
	}
	id := KeyID(public)
	kdf, aead := suite()
	sealed, err := hpke.Seal(recipient, kdf, aead, []byte(infoPrefix+id), plaintext)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(magic)+1+len(id)+len(sealed))
	out = append(out, magic...)
	out = append(out, byte(len(id)))
	out = append(out, id...)
	return append(out, sealed...), nil
}

// Open is what the receiving server (and the dev tool) runs.
func Open(private string, envelope []byte) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(private)
	if err != nil {
		return nil, fmt.Errorf("contribution private key: %w", err)
	}
	key, err := ecdh.X25519().NewPrivateKey(raw)
	if err != nil {
		return nil, err
	}
	if len(envelope) < len(magic)+1 || string(envelope[:len(magic)]) != magic {
		return nil, errEnvelope
	}
	idLen := int(envelope[len(magic)])
	body := envelope[len(magic)+1:]
	if len(body) < idLen+32 {
		return nil, errEnvelope
	}
	id := string(body[:idLen])
	if id != KeyID(key.PublicKey()) {
		return nil, fmt.Errorf("envelope is for key %q, not this one", id)
	}
	recipient, err := hpke.NewDHKEMPrivateKey(key)
	if err != nil {
		return nil, err
	}
	kdf, aead := suite()
	return hpke.Open(recipient, kdf, aead, []byte(infoPrefix+id), body[idLen:])
}

func gzipBytes(data []byte) ([]byte, error) {
	var out bytes.Buffer
	writer, err := gzip.NewWriterLevel(&out, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := writer.Write(data); err != nil {
		return nil, err
	}
	err = writer.Close()
	return out.Bytes(), err
}

// DecodeBundle inflates an opened envelope, refusing more than MaxPlainBytes.
func DecodeBundle(compressed []byte) ([]byte, error) {
	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(reader, MaxPlainBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxPlainBytes {
		return nil, fmt.Errorf("bundle larger than %d bytes", MaxPlainBytes)
	}
	return data, nil
}
