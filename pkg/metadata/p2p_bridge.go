package metadata

import (
	"context"
	"errors"

	"gamevault/pkg/database"
)

// ErrCommunityOnlyMiss is returned when CommunityOnly mode is active and no local or P2P copy is available.
var ErrCommunityOnlyMiss = errors.New("community only mode: data not available locally or from community peers")

// P2PMetadataProvider bridges pkg/metadata to pkg/community without creating a circular import.
type P2PMetadataProvider interface {
	LookupMetadata(ctx context.Context, appID int) (*database.SteamMetadata, database.MetadataProvenance, bool)
	LookupTitleMapping(ctx context.Context, canonicalKey, searchTitle string) (int, database.MetadataProvenance, bool)
	LookupReviews(ctx context.Context, appID int, lang, cursor string) (*SteamReviewsResponse, database.MetadataProvenance, bool)
	LookupImage(ctx context.Context, urlKey string, appID int, kind string) ([]byte, string, database.MetadataProvenance, bool)
	IsCommunityOnly() bool
	IsP2PEnabled() bool
}
