package session

import "context"

// Repository owns persisted session state independently of the storage medium.
// Inbound and application layers depend on this contract rather than FileStore.
type Repository interface {
	Load(context.Context, string) (State, bool, error)
	LatestSession(context.Context, string) (string, State, bool, error)
	Save(context.Context, string, State) error
	Delete(context.Context, string) error
	List(context.Context, string) ([]string, error)
	ListSummaries(context.Context, ListOptions) ([]Summary, error)
}

// MetadataRepository is an optional repository capability for loading session
// state without reading external image payloads. Image parts keep their Blob
// reference and leave Data empty so metadata-only callers do not materialize
// base64 sidecars they will discard.
type MetadataRepository interface {
	LoadMetadata(context.Context, string) (State, bool, error)
}

// LoadMetadata uses the repository's non-hydrating load path when available and
// falls back to Load for simpler repositories.
func LoadMetadata(ctx context.Context, repository Repository, sessionID string) (State, bool, error) {
	if metadata, ok := repository.(MetadataRepository); ok {
		return metadata.LoadMetadata(ctx, sessionID)
	}
	return repository.Load(ctx, sessionID)
}
