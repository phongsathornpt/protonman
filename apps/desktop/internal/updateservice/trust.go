package updateservice

import (
	"encoding/base64"
	"strings"

	"github.com/phongsathornpt/protonman/packages/shared/releasecheck"
)

// trustedKeysRaw holds the pinned Ed25519 release-signing keyring as either
// raw JSON ([{"id":"2026-main","key":"<base64>"}]) or base64-encoded JSON.
// It may be populated directly or injected at release build time via:
//
//	-ldflags "-X github.com/phongsathornpt/protonman/apps/desktop/internal/updateservice.trustedKeysRaw=<b64>"
//
// When empty, in-app update verification fails closed rather than accepting
// unsigned downloads.
var trustedKeysRaw = ""

// DefaultTrustedKeys parses the build-time pinned Ed25519 keyring.
func DefaultTrustedKeys() ([]releasecheck.TrustedKey, error) {
	return parseTrustedKeys(trustedKeysRaw)
}

func parseTrustedKeys(raw string) ([]releasecheck.TrustedKey, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	if !strings.HasPrefix(trimmed, "[") {
		decoded, err := base64.StdEncoding.DecodeString(trimmed)
		if err != nil {
			return nil, err
		}
		trimmed = string(decoded)
	}
	return releasecheck.ParseTrustedKeysJSON(trimmed)
}
