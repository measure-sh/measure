package measure

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/leporo/sqlf"
	"go.opentelemetry.io/otel/attribute"
)

// funnelPinsLockClass is the first key of the two-key advisory lock around
// changes to an app's pinned funnels; the second key is a hash of the app id.
// The fixed first key keeps these locks apart from advisory locks other
// features take. It encodes the ASCII letters "msfp" (measure funnel pins).
const funnelPinsLockClass int32 = 0x6d736670

// dashboardPinsLockClass is the first key of the two-key advisory lock around
// changes to an app's pinned dashboards; the second key is a hash of the app
// id. It encodes the ASCII letters "msdp" (measure dashboard pins).
const dashboardPinsLockClass int32 = 0x6d736470

// withPinsLock runs fn in a transaction that holds the app's pins lock. A pin
// computes its position from the positions taken so far, and a reorder checks
// the pinned set before rewriting it, so two changes running at once would
// each act on a set the other is changing.
func withPinsLock(ctx context.Context, pg *pgxpool.Pool, lockClass int32, entity string, appID uuid.UUID, fn func(tx pgx.Tx) error) error {
	tx, err := pg.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	stmt := sqlf.PostgreSQL.
		Select("pg_advisory_xact_lock(?::int4, hashtext(?))", lockClass, appID.String())
	defer stmt.Close()

	lockCtx, lockSpan := tracer.Start(ctx, entity+".pins_lock")
	lockSpan.SetAttributes(attribute.String(entity+".app_id", appID.String()))
	_, err = tx.Exec(lockCtx, stmt.String(), stmt.Args()...)
	endFunnelSpan(lockSpan, err)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
