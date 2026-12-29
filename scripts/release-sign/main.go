// release-sign generates Ed25519 keys, signs release checksums, and verifies
// detached signatures for Protonman Desktop OTA updates.
//
// Usage:
//
//	go run scripts/release-sign/main.go keygen [--key-id 2026-main]
//	go run scripts/release-sign/main.go sign   --key-id ID --in checksums.txt --out checksums.txt.sig
//	go run scripts/release-sign/main.go verify --pub-keys JSON --in checksums.txt --sig checksums.txt.sig
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
)

type trustedKeyEntry struct {
	ID  string `json:"id"`
	Key string `json:"key"`
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "keygen":
		err = cmdKeygen(os.Args[2:])
	case "sign":
		err = cmdSign(os.Args[2:])
	case "verify":
		err = cmdVerify(os.Args[2:])
	case "-h", "--help", "help":
		usage()
		return
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "release-sign: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: release-sign <keygen|sign|verify> [flags]")
}

func cmdKeygen(args []string) error {
	fs := flag.NewFlagSet("keygen", flag.ContinueOnError)
	keyID := fs.String("key-id", "2026-main", "identifier for the generated key")
	if err := fs.Parse(args); err != nil {
		return err
	}
	id := strings.TrimSpace(*keyID)
	if id == "" {
		return errors.New("key-id must not be empty")
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	keyring, err := json.Marshal([]trustedKeyEntry{{
		ID:  id,
		Key: base64.StdEncoding.EncodeToString(pub),
	}})
	if err != nil {
		return err
	}
	fmt.Printf("KEY_ID=%s\n", id)
	fmt.Printf("PROTONMAN_UPDATE_SIGNING_KEY=%s\n", base64.StdEncoding.EncodeToString(priv))
	fmt.Printf("PROTONMAN_UPDATE_PUBLIC_KEYS=%s\n", string(keyring))
	return nil
}

func cmdSign(args []string) error {
	fs := flag.NewFlagSet("sign", flag.ContinueOnError)
	keyID := fs.String("key-id", strings.TrimSpace(os.Getenv("PROTONMAN_UPDATE_KEY_ID")), "key id prefix for signature")
	inPath := fs.String("in", "", "input file to sign (e.g. checksums.txt)")
	outPath := fs.String("out", "", "output signature file (e.g. checksums.txt.sig)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *inPath == "" || *outPath == "" {
		return errors.New("--in and --out are required")
	}
	rawKey := strings.TrimSpace(os.Getenv("PROTONMAN_UPDATE_SIGNING_KEY"))
	if rawKey == "" {
		return errors.New("PROTONMAN_UPDATE_SIGNING_KEY env var is required")
	}
	priv, err := decodePrivateKey(rawKey)
	if err != nil {
		return err
	}
	payload, err := os.ReadFile(*inPath)
	if err != nil {
		return err
	}
	sig := ed25519.Sign(priv, payload)
	encoded := base64.StdEncoding.EncodeToString(sig)
	id := strings.TrimSpace(*keyID)
	if id == "" {
		id = "default"
	}
	line := id + ":" + encoded + "\n"
	if err := os.WriteFile(*outPath, []byte(line), 0o644); err != nil {
		return err
	}
	return nil
}

func cmdVerify(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	pubKeys := fs.String("pub-keys", strings.TrimSpace(os.Getenv("PROTONMAN_UPDATE_PUBLIC_KEYS")), "JSON keyring")
	inPath := fs.String("in", "", "input file to verify")
	sigPath := fs.String("sig", "", "signature file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *pubKeys == "" || *inPath == "" || *sigPath == "" {
		return errors.New("--pub-keys, --in, and --sig are required")
	}
	var entries []trustedKeyEntry
	if err := json.Unmarshal([]byte(*pubKeys), &entries); err != nil {
		return fmt.Errorf("parse --pub-keys: %w", err)
	}
	payload, err := os.ReadFile(*inPath)
	if err != nil {
		return err
	}
	sigData, err := os.ReadFile(*sigPath)
	if err != nil {
		return err
	}
	keyID, sig, err := decodeSignature(sigData)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if keyID != "" && entry.ID != keyID {
			continue
		}
		pub, err := decodePublicKey(entry.Key)
		if err != nil {
			continue
		}
		if ed25519.Verify(pub, payload, sig) {
			fmt.Printf("verified with key %s\n", entry.ID)
			return nil
		}
	}
	return errors.New("signature verification failed")
}

func decodePrivateKey(encoded string) (ed25519.PrivateKey, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		raw, err = hex.DecodeString(encoded)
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

func decodePublicKey(encoded string) (ed25519.PublicKey, error) {
	if raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded)); err == nil && len(raw) == ed25519.PublicKeySize {
		return ed25519.PublicKey(raw), nil
	}
	if raw, err := hex.DecodeString(strings.TrimSpace(encoded)); err == nil && len(raw) == ed25519.PublicKeySize {
		return ed25519.PublicKey(raw), nil
	}
	return nil, errors.New("invalid ed25519 public key")
}

func decodeSignature(data []byte) (string, []byte, error) {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return "", nil, errors.New("empty signature")
	}
	keyID := ""
	if prefix, rest, ok := strings.Cut(trimmed, ":"); ok {
		keyID = strings.TrimSpace(prefix)
		trimmed = strings.TrimSpace(rest)
	}
	if raw, err := base64.StdEncoding.DecodeString(trimmed); err == nil && len(raw) == ed25519.SignatureSize {
		return keyID, raw, nil
	}
	if raw, err := hex.DecodeString(trimmed); err == nil && len(raw) == ed25519.SignatureSize {
		return keyID, raw, nil
	}
	return "", nil, errors.New("invalid ed25519 signature")
}
