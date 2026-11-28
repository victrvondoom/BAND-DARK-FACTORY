// Package attest signs and verifies clearance attestations: the ledger's
// promise that one exact commit passed every gate for its darkness level.
// The guard verifies them in CI with a shared key and no ledger access.
package attest

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
)

// Prefix marks an attestation line in a PR body or comment.
const Prefix = "band-attestation: "

// Payload is what an attestation vouches for.
type Payload struct {
	V         int      `json:"v"`
	Factory   string   `json:"factory"`
	WO        int      `json:"wo"`
	SHA       string   `json:"sha"`
	Darkness  int      `json:"darkness"`
	Gates     []string `json:"gates"`
	ClearedBy string   `json:"cleared_by"`
	ClearedAt string   `json:"cleared_at"`
}

var enc = base64.RawURLEncoding

// Sign returns "<payload>.<mac>" in base64url.
func Sign(key []byte, p Payload) (string, error) {
	if len(key) < 16 {
		return "", errors.New("attestation key must be at least 16 bytes")
	}
	p.V = 1
	b, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	m := hmac.New(sha256.New, key)
	m.Write(b)
	return enc.EncodeToString(b) + "." + enc.EncodeToString(m.Sum(nil)), nil
}

// Verify checks the MAC in constant time and returns the payload.
func Verify(key []byte, token string) (Payload, error) {
	var p Payload
	body, mac, ok := strings.Cut(strings.TrimSpace(token), ".")
	if !ok {
		return p, errors.New("attestation is malformed")
	}
	b, err := enc.DecodeString(body)
	if err != nil {
		return p, errors.New("attestation payload is not base64url")
	}
	got, err := enc.DecodeString(mac)
	if err != nil {
		return p, errors.New("attestation signature is not base64url")
	}
	m := hmac.New(sha256.New, key)
	m.Write(b)
	if !hmac.Equal(got, m.Sum(nil)) {
		return p, errors.New("attestation signature does not match: it was not issued by this factory's key, or it was edited")
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return p, errors.New("attestation payload is not JSON")
	}
	if p.V != 1 {
		return p, errors.New("unsupported attestation version")
	}
	return p, nil
}

// Find returns every attestation token in a block of text.
func Find(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.Trim(strings.TrimSpace(line), "`"))
		if i := strings.Index(line, Prefix); i >= 0 {
			if tok := strings.Fields(line[i+len(Prefix):]); len(tok) > 0 {
				out = append(out, tok[0])
			}
		}
	}
	return out
}
