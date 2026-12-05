package repository

import (
	"context"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreampricing"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestRelayRateSnapshotRejectsStalePanelOrKeyAssociation(t *testing.T) {
	for _, changed := range []string{"revision", "key", "confirmation", "unbound"} {
		t.Run(changed, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
			repo := newAccountRepositoryWithSQL(client, nil, nil)
			mock.ExpectBegin()
			tx, err := client.Tx(context.Background())
			require.NoError(t, err)
			rows := sqlmock.NewRows([]string{"revision", "remote_key_id", "key_fingerprint"})
			if changed == "revision" {
				rows.AddRow(2, "11", "")
			}
			if changed == "key" {
				rows.AddRow(1, "12", "")
			}
			if changed == "confirmation" {
				rows.AddRow(1, "11", "new-confirmation")
			}
			mock.ExpectQuery(`(?s)SELECT r.revision, b.remote_key_id.*FOR SHARE OF b,r`).WithArgs(int64(7), int64(1)).WillReturnRows(rows)
			ctx := upstreampricing.WithRelayRateGuard(dbent.NewTxContext(context.Background(), tx), &upstreampricing.RelayRateGuard{AccountID: 7, RelayID: 1, Revision: 1, RemoteKeyID: "11"})
			err = repo.UpdateUpstreamBillingProbeSnapshot(ctx, &service.Account{ID: 7}, &service.UpstreamBillingProbeSnapshot{Status: service.UpstreamBillingProbeStatusOK}, nil, service.BillingGroupInfo{})
			require.ErrorIs(t, err, service.ErrUpstreamBillingProbeIdentityChanged)
			mock.ExpectRollback()
			require.NoError(t, tx.Rollback())
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
