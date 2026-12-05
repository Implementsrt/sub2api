package upstreampricing

import "context"

func (s *Store) ReorderRelays(ctx context.Context, ids []int64) error {
	if len(ids) == 0 || len(ids) > 1000 {
		return safeError("中转站排序列表无效")
	}
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			return safeError("中转站排序列表包含无效或重复账号")
		}
		seen[id] = true
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT id FROM fork_relay_accounts WHERE archived_at IS NULL ORDER BY id FOR UPDATE`)
	if err != nil {
		return err
	}
	count := 0
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		if !seen[id] {
			rows.Close()
			return safeError("中转站列表已变化，请刷新后重新排序")
		}
		count++
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if count != len(ids) {
		return safeError("中转站列表已变化，请刷新后重新排序")
	}
	for order, id := range ids {
		_, err = tx.ExecContext(ctx, `WITH changed AS (UPDATE fork_relay_accounts SET sort_order=$2,revision=revision+1,updated_at=clock_timestamp() WHERE id=$1 AND sort_order<>$2 RETURNING id,revision)
 UPDATE fork_relay_catalog_cache c SET revision=r.revision FROM changed r WHERE c.relay_id=r.id AND c.revision=r.revision-1`, id, order)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
