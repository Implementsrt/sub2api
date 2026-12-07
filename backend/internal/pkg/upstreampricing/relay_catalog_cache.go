package upstreampricing

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

type relayCatalogSnapshot struct {
	Document               []byte
	CheckedAt, AttemptedAt *time.Time
	LastError              string
}

func (s *Store) relayCatalog(ctx context.Context, relay *RelayAccount, kind string, page int) (*relayCatalogSnapshot, error) {
	v := &relayCatalogSnapshot{}
	err := s.DB.QueryRowContext(ctx, `SELECT document,checked_at,attempted_at,last_error FROM fork_relay_catalog_cache WHERE relay_id=$1 AND kind=$2 AND page=$3 AND revision=$4`, relay.ID, kind, page, relay.Revision).Scan(&v.Document, &v.CheckedAt, &v.AttemptedAt, &v.LastError)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return v, err
}

func (s *Store) beginRelayCatalog(ctx context.Context, relay *RelayAccount, kind string, page int) error {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO fork_relay_catalog_cache(relay_id,kind,page,revision,attempted_at)
 SELECT $1,$2,$3,$4,clock_timestamp() FROM fork_relay_accounts WHERE id=$1 AND revision=$4 AND archived_at IS NULL
 ON CONFLICT(relay_id,kind,page) DO UPDATE SET revision=EXCLUDED.revision,
 document=CASE WHEN fork_relay_catalog_cache.revision=EXCLUDED.revision THEN fork_relay_catalog_cache.document END,
 checked_at=CASE WHEN fork_relay_catalog_cache.revision=EXCLUDED.revision THEN fork_relay_catalog_cache.checked_at END,
 attempted_at=EXCLUDED.attempted_at,last_error='' WHERE fork_relay_catalog_cache.revision<=EXCLUDED.revision`, relay.ID, kind, page, relay.Revision)
	if err == nil {
		if n, e := res.RowsAffected(); e != nil {
			return e
		} else if n == 0 {
			return ErrConflict
		}
	}
	return err
}

func (s *Store) finishRelayCatalog(ctx context.Context, relay *RelayAccount, kind string, page int, value any, fetchErr error) error {
	if fetchErr != nil {
		message, _ := PublicMessage(fetchErr)
		_, err := s.DB.ExecContext(ctx, `UPDATE fork_relay_catalog_cache SET last_error=$5 WHERE relay_id=$1 AND kind=$2 AND page=$3 AND revision=$4`, relay.ID, kind, page, relay.Revision, message)
		return err
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE fork_relay_catalog_cache SET document=$5,checked_at=clock_timestamp(),last_error=''
 WHERE relay_id=$1 AND kind=$2 AND page=$3 AND revision=$4 AND EXISTS(SELECT 1 FROM fork_relay_accounts WHERE id=$1 AND revision=$4 AND archived_at IS NULL)`, relay.ID, kind, page, relay.Revision, string(encoded(value)))
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrConflict
	}
	return err
}

func (m *Manager) CachedRelayKeys(ctx context.Context, id int64, page int, refresh bool) (*RelayKeys, error) {
	if page < 1 || page > 100000 {
		return nil, safeError("Key 页码无效")
	}
	relay, err := m.Store.Relay(ctx, id)
	if err != nil {
		return nil, err
	}
	saved, err := m.Store.relayCatalog(ctx, relay, "keys", page)
	if err != nil {
		return nil, err
	}
	if !refresh && saved != nil && len(saved.Document) > 0 {
		var keys RelayKeys
		if json.Unmarshal(saved.Document, &keys) != nil {
			return nil, safeError("Key 缓存格式无效，请刷新")
		}
		keys.CheckedAt, keys.LastError = saved.CheckedAt, saved.LastError
		return &keys, nil
	}
	c, _, err := m.relayConfig(ctx, id)
	if err != nil {
		return nil, err
	}
	if err = m.Store.beginRelayCatalog(ctx, relay, "keys", page); err != nil {
		return nil, err
	}
	keys, fetchErr := m.Remote.relayKeys(ctx, c, page)
	if err = m.Store.finishRelayCatalog(ctx, relay, "keys", page, keys, fetchErr); err != nil {
		return nil, err
	}
	if fetchErr != nil {
		if saved != nil && len(saved.Document) > 0 {
			var retained RelayKeys
			if json.Unmarshal(saved.Document, &retained) == nil {
				retained.CheckedAt = saved.CheckedAt
				retained.LastError, _ = PublicMessage(fetchErr)
				return &retained, nil
			}
		}
		return nil, fetchErr
	}
	now := time.Now()
	keys.CheckedAt = &now
	return keys, nil
}

type cachedRelayGroup struct {
	Group
	PeakRateEnabled bool `json:"peak_rate_enabled"`
}

func (m *Manager) RelayGroups(ctx context.Context, id int64, refresh bool) ([]Group, error) {
	relay, err := m.Store.Relay(ctx, id)
	if err != nil {
		return nil, err
	}
	saved, err := m.Store.relayCatalog(ctx, relay, "groups", 0)
	if err != nil {
		return nil, err
	}
	if !refresh && saved != nil && len(saved.Document) > 0 {
		var values []cachedRelayGroup
		if json.Unmarshal(saved.Document, &values) != nil {
			return nil, safeError("分组缓存格式无效，请刷新")
		}
		groups := make([]Group, 0, len(values))
		for _, v := range values {
			v.Group.peakRateEnabled = v.PeakRateEnabled
			groups = append(groups, v.Group)
		}
		return groups, nil
	}
	c, _, err := m.relayConfig(ctx, id)
	if err != nil {
		return nil, err
	}
	if err = m.Store.beginRelayCatalog(ctx, relay, "groups", 0); err != nil {
		return nil, err
	}
	groups, fetchErr := m.Remote.Groups(ctx, c)
	values := make([]cachedRelayGroup, 0, len(groups))
	for _, group := range groups {
		values = append(values, cachedRelayGroup{group, group.peakRateEnabled})
	}
	if err = m.Store.finishRelayCatalog(ctx, relay, "groups", 0, values, fetchErr); err != nil {
		return nil, err
	}
	return groups, fetchErr
}

func (m *Manager) relayCatalogDue(ctx context.Context, relay *RelayAccount, kind string, page int) bool {
	v, err := m.Store.relayCatalog(ctx, relay, kind, page)
	if err != nil {
		return false
	}
	return v == nil || ((v.CheckedAt == nil || time.Since(*v.CheckedAt) >= time.Hour) && (v.AttemptedAt == nil || time.Since(*v.AttemptedAt) >= 5*time.Minute))
}

func (m *Manager) relayCatalogLoop() {
	defer m.wg.Done()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		m.relayCatalogCycle()
		m.autoRelayPricingCycle()
		select {
		case <-m.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (m *Manager) relayCatalogCycle() {
	ctx, cancel := context.WithTimeout(m.ctx, 5*time.Second)
	relays, err := m.Store.Relays(ctx)
	cancel()
	if err != nil {
		return
	}
	for i := range relays {
		if m.ctx.Err() != nil {
			return
		}
		relay := &relays[i]
		if relay.Provider == ProviderAIComing {
			continue
		}
		ctx, cancel = context.WithTimeout(m.ctx, 2*time.Minute)
		if m.relayCatalogDue(ctx, relay, "keys", 1) {
			if keys, e := m.CachedRelayKeys(ctx, relay.ID, 1, true); e == nil {
				for page := 2; int64((page-1)*50) < keys.Total && page <= 100; page++ {
					if _, e = m.CachedRelayKeys(ctx, relay.ID, page, true); e != nil {
						break
					}
				}
			}
		}
		if m.relayCatalogDue(ctx, relay, "groups", 0) {
			_, _ = m.RelayGroups(ctx, relay.ID, true)
		}
		cancel()
	}
}
