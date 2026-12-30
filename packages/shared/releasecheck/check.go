// Package releasecheck parses release checksum files and verifies SHA-256
// digests and detached Ed25519 signatures fail-closed.
package releasecheck

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// ErrNoTrustedKeys is returned when signature verification is required but no
// trusted Ed25519 public keys are configured.
var ErrNoTrustedKeys = errors.New("release signing key is not configured")

// TrustedKey identifies a pinned Ed25519 release-signing public key.
type TrustedKey struct {
	ID        string
	PublicKey ed25519.PublicKey
}

// ParseTrustedKeysJSON decodes a JSON array of {"id":"...","key":"<base64>"}
// entries into a validated Ed25519 keyring.
func ParseTrustedKeysJSON(raw string) ([]TrustedKey, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	var entries []struct {
		ID  string `json:"id"`
		Key string `json:"key"`
	}
	if err := json.Unmarshal([]byte(trimmed), &entries); err != nil {
		return nil, fmt.Errorf("parse trusted release keys: %w", err)
	}
	keys := make([]TrustedKey, 0, len(entries))
	seen := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		id := strings.TrimSpace(entry.ID)
		if id == "" {
			return nil, errors.New("trusted release key entry missing id")
		}
		if _, dup := seen[id]; dup {
			return nil, fmt.Errorf("duplicate trusted release key id %q", id)
		}
		pub, err := DecodePublicKey(entry.Key)
		if err != nil {
			return nil, fmt.Errorf("trusted release key %q: %w", id, err)
		}
		seen[id] = struct{}{}
		keys = append(keys, TrustedKey{ID: id, PublicKey: pub})
	}
	return keys, nil
}

// DecodePublicKey parses a base64-encoded (or hex-encoded) raw 32-byte Ed25519 public key.
func DecodePublicKey(encoded string) (ed25519.PublicKey, error) {
	trimmed := strings.TrimSpace(encoded)
	if trimmed == "" {
		return nil, errors.New("empty public key")
	}
	if raw, err := base64.StdEncoding.DecodeString(trimmed); err == nil && len(raw) == ed25519.PublicKeySize {
		return ed25519.PublicKey(raw), nil
	}
	if raw, err := hex.DecodeString(trimmed); err == nil && len(raw) == ed25519.PublicKeySize {
		return ed25519.PublicKey(raw), nil
	}
	return nil, fmt.Errorf("invalid ed25519 public key (expected %d bytes base64 or hex)", ed25519.PublicKeySize)
}

// DecodePrivateKey parses a base64-encoded raw 64-byte Ed25519 private key or 32-byte seed.
func DecodePrivateKey(encoded string) (ed25519.PrivateKey, error) {
	trimmed := strings.TrimSpace(encoded)
	if trimmed == "" {
		return nil, errors.New("empty private key")
	}
	raw, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		raw, err = hex.DecodeString(trimmed)
		if err != nil {
			return nil, errors.New("invalid ed25519 private key encoding")
		}
	}
	switch len(raw) {
	case ed25519.PrivateKeySize:
		return ed25519.PrivateKey(raw), nil
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(raw), nil
	default:
		return nil, fmt.Errorf("invalid ed25519 private key length %d", len(raw))
	}
}

// DecodeSignature parses a detached Ed25519 signature stored as raw 64 bytes,
// base64 text, or hex text (optionally prefixed with "ed25519:" or "<key-id>:").
func DecodeSignature(data []byte) (keyID string, sig []byte, err error) {
	if len(data) == ed25519.SignatureSize {
		// Distinguish raw binary signatures from 64-byte hex-encoded signatures only
		// when data is not valid printable ASCII hex.
		if _, hexErr := hex.DecodeString(string(data)); hexErr != nil {
			out := make([]byte, ed25519.SignatureSize)
			copy(out, data)
			return "", out, nil
		}
	}
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return "", nil, errors.New("empty signature")
	}
	if prefix, rest, ok := strings.Cut(trimmed, ":"); ok {
		keyID = strings.TrimSpace(prefix)
		trimmed = strings.TrimSpace(rest)
	}
	if raw, decErr := base64.StdEncoding.DecodeString(trimmed); decErr == nil && len(raw) == ed25519.SignatureSize {
		return keyID, raw, nil
	}
	if raw, decErr := hex.DecodeString(trimmed); decErr == nil && len(raw) == ed25519.SignatureSize {
		return keyID, raw, nil
	}
	return "", nil, errors.New("invalid ed25519 signature format")
}

// FormatSignature encodes a detached Ed25519 signature as "<keyID>:<base64>\n"
// (or "<base64>\n" when keyID is empty).
func FormatSignature(keyID string, sig []byte) string {
	encoded := base64.StdEncoding.EncodeToString(sig)
	id := strings.TrimSpace(keyID)
	if id == "" {
		return encoded + "\n"
	}
	return id + ":" + encoded + "\n"
}

// VerifySignature verifies payload against sigData using at least one key in
// keyring. It always fails closed when keyring is empty, sigData is empty or
// malformed, or no matching key verifies the signature.
func VerifySignature(payload, sigData []byte, keyring []TrustedKey) (string, error) {
	if len(keyring) == 0 {
		return "", ErrNoTrustedKeys
	}
	keyID, sig, err := DecodeSignature(sigData)
	if err != nil {
		return "", fmt.Errorf("verify release signature: %w", err)
	}
	for _, key := range keyring {
		if len(key.PublicKey) != ed25519.PublicKeySize {
			continue
		}
		if keyID != "" && key.ID != keyID {
			continue
		}
		if ed25519.Verify(key.PublicKey, payload, sig) {
			return key.ID, nil
		}
	}
	if keyID != "" {
		return "", fmt.Errorf("release signature verification failed for key %q", keyID)
	}
	return "", errors.New("release signature verification failed")
}

// ParseChecksums parses GNU/BSD sha256sum output ("<64-hex>  <filename>" or
// "<64-hex> *<filename>"). Duplicate conflicting entries for the same filename
// are rejected so an attacker cannot shadow a verified digest.
func ParseChecksums(data []byte) (map[string]string, error) {
	entries := make(map[string]string)
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		digest := strings.ToLower(fields[0])
		if len(digest) != 64 {
			continue
		}
		if _, err := hex.DecodeString(digest); err != nil {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		if existing, exists := entries[name]; exists && existing != digest {
			return nil, fmt.Errorf("conflicting checksum entries for %s", name)
		}
		entries[name] = digest
	}
	if len(entries) == 0 {
		return nil, errors.New("checksums file contains no entries")
	}
	return entries, nil
}

// VerifyFileSHA256 compares a file's streaming SHA-256 digest against expectedHex
// using constant-time comparison while enforcing maxBytes.
func VerifyFileSHA256(path, expectedHex string, maxBytes int64) error {
	expected, err := hex.DecodeString(strings.ToLower(strings.TrimSpace(expectedHex)))
	if err != nil || len(expected) != sha256.Size {
		return fmt.Errorf("invalid expected sha256 digest %q", expectedHex)
	}
	handle, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open archive: %w", err)
	}
	defer handle.Close()
	sum := sha256.New()
	var reader io.Reader = handle
	if maxBytes > 0 {
		reader = io.LimitReader(handle, maxBytes+1)
	}
	written, err := io.Copy(sum, reader)
	if err != nil {
		return fmt.Errorf("hash archive: %w", err)
	}
	if maxBytes > 0 && written > maxBytes {
		return fmt.Errorf("archive exceeds %d bytes", maxBytes)
	}
	if subtle.ConstantTimeCompare(sum.Sum(nil), expected) != 1 {
		return fmt.Errorf("checksum mismatch for %s", path)
	}
	return nil
}

// VerifyDigestConstantTime checks raw SHA-256 bytes against expectedHex in constant time.
func VerifyDigestConstantTime(actual []byte, expectedHex string) bool {
	expected, err := hex.DecodeString(strings.ToLower(strings.TrimSpace(expectedHex)))
	if err != nil || len(expected) != sha256.Size || len(actual) != sha256.Size {
		return false
	}
	return subtle.ConstantTimeCompare(actual, expected) == 1
}
