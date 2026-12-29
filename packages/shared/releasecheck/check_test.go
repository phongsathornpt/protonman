package releasecheck

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func generateTestKey(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

func TestSignatureFailClosedAndRotation(t *testing.T) {
	pub1, priv1 := generateTestKey(t)
	pub2, priv2 := generateTestKey(t)
	payload := []byte("abc123  protonman-desktop_1.0.0_darwin_arm64.app.tar.gz\n")
	sig1 := FormatSignature("key-1", ed25519.Sign(priv1, payload))

	if _, err := VerifySignature(payload, []byte(sig1), nil); !errors.Is(err, ErrNoTrustedKeys) {
		t.Fatalf("empty keyring error = %v, want ErrNoTrustedKeys", err)
	}

	keyring := []TrustedKey{
		{ID: "key-1", PublicKey: pub1},
		{ID: "key-2", PublicKey: pub2},
	}
	gotID, err := VerifySignature(payload, []byte(sig1), keyring)
	if err != nil || gotID != "key-1" {
		t.Fatalf("VerifySignature(key-1) = (%q, %v)", gotID, err)
	}

	// Raw signature without key prefix still matches the keyring.
	rawSig := ed25519.Sign(priv2, payload)
	if gotID, err := VerifySignature(payload, rawSig, keyring); err != nil || gotID != "key-2" {
		t.Fatalf("VerifySignature(raw key-2) = (%q, %v)", gotID, err)
	}

	// Tampered payload fails.
	if _, err := VerifySignature(append([]byte("x"), payload...), []byte(sig1), keyring); err == nil {
		t.Fatal("expected error on tampered payload")
	}

	// Unknown key prefix fails even if another key could sign.
	wrongID := FormatSignature("key-9", ed25519.Sign(priv1, payload))
	if _, err := VerifySignature(payload, []byte(wrongID), keyring); err == nil {
		t.Fatal("expected error on unknown key id")
	}

	// Empty signature fails.
	if _, err := VerifySignature(payload, nil, keyring); err == nil {
		t.Fatal("expected error on missing signature")
	}
}

func TestParseTrustedKeysJSON(t *testing.T) {
	pub, _ := generateTestKey(t)
	raw, err := json.Marshal([]map[string]string{
		{"id": "2026-main", "key": base64.StdEncoding.EncodeToString(pub)},
	})
	if err != nil {
		t.Fatal(err)
	}
	keys, err := ParseTrustedKeysJSON(string(raw))
	if err != nil || len(keys) != 1 || keys[0].ID != "2026-main" {
		t.Fatalf("ParseTrustedKeysJSON = (%v, %v)", keys, err)
	}
	dup, _ := json.Marshal([]map[string]string{
		{"id": "dup", "key": base64.StdEncoding.EncodeToString(pub)},
		{"id": "dup", "key": base64.StdEncoding.EncodeToString(pub)},
	})
	if _, err := ParseTrustedKeysJSON(string(dup)); err == nil {
		t.Fatal("expected error on duplicate key id")
	}
}

func TestParseChecksumsAndVerifyFile(t *testing.T) {
	if _, err := ParseChecksums([]byte("junk\n")); err == nil {
		t.Fatal("expected no entries error")
	}
	a := strings.Repeat("a", 64)
	b := strings.Repeat("b", 64)
	if _, err := ParseChecksums([]byte(a + "  app.tar.gz\n" + b + "  app.tar.gz\n")); err == nil {
		t.Fatal("expected conflicting checksum error")
	}
	entries, err := ParseChecksums([]byte("# comment\n" + a + " *app.tar.gz\n"))
	if err != nil || entries["app.tar.gz"] != a {
		t.Fatalf("ParseChecksums = (%v, %v)", entries, err)
	}

	dir := t.TempDir()
	file := filepath.Join(dir, "app.tar.gz")
	content := []byte("hello release")
	if err := os.WriteFile(file, content, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(content)
	hexSum := hex.EncodeToString(sum[:])
	if err := VerifyFileSHA256(file, hexSum, 1024); err != nil {
		t.Fatalf("VerifyFileSHA256 unexpected error: %v", err)
	}
	if err := VerifyFileSHA256(file, hexSum, 4); err == nil {
		t.Fatal("expected size limit error")
	}
	if err := VerifyFileSHA256(file, strings.Repeat("0", 64), 1024); err == nil {
		t.Fatal("expected digest mismatch error")
	}
}
