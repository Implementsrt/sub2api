package service

import (
	"context"
	"strings"
)

type relayModelMappingInitializer interface {
	InitializeRelayModelMapping(ctx context.Context, account *Account, mapping map[string]string) error
}

// SyncImportedRelayModels seeds the same identity mapping the admin whitelist
// editor creates. The repository checks that the initial credentials still match.
func (s *AccountTestService) SyncImportedRelayModels(ctx context.Context, account *Account) error {
	catalog, err := s.SyncUpstreamModelCatalog(ctx, account)
	if err != nil {
		return err
	}
	mapping := make(map[string]string, len(catalog.Models))
	for _, id := range catalog.Models {
		if id != "" && !strings.Contains(id, "*") {
			mapping[id] = id
		}
	}
	if initializer, ok := s.accountRepo.(relayModelMappingInitializer); ok && len(mapping) > 0 {
		return initializer.InitializeRelayModelMapping(ctx, account, mapping)
	}
	return nil
}
