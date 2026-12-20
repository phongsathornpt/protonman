package memory

import "github.com/phongsathornpt/protonman/internal/base/secretredact"

const redactedSecret = secretredact.Marker

func redactSecrets(value string) string {
	return secretredact.Redact(value)
}
