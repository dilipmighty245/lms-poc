//go:build integration

package audit

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func integrationStores(t *testing.T) (*PgStore, *PgStore, *pgxpool.Pool) {
	t.Helper()
	ownerDSN, runtimeDSN := os.Getenv("LMS_AUDIT_MIGRATE_DSN"), os.Getenv("LMS_AUDIT_DSN")
	if ownerDSN == "" || runtimeDSN == "" || os.Getenv("LMS_AUDIT_RUNTIME_PASSWORD") == "" {
		t.Skip("LMS_AUDIT_DSN, LMS_AUDIT_MIGRATE_DSN and LMS_AUDIT_RUNTIME_PASSWORD are required")
	}
	ctx := context.Background()
	owner, err := Open(ctx, ownerDSN)
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := Open(ctx, runtimeDSN)
	if err != nil {
		owner.Close()
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, ownerDSN)
	if err != nil {
		owner.Close()
		runtime.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close(); runtime.Close(); owner.Close() })
	return owner, runtime, pool
}
func chainID() string { return "test-" + uuid.NewString() }
func cleanupChain(t *testing.T, p *pgxpool.Pool, chains ...string) {
	t.Helper()
	for _, chain := range chains {
		if _, err := p.Exec(context.Background(), `DELETE FROM audit.events WHERE chain_id=$1`, chain); err != nil {
			t.Errorf("cleanup chain: %v", err)
		}
	}
}
func intent(chain, operation string) Event {
	return Event{OperationID: operation, Phase: "intent", ChainID: chain, ActorType: "system", ActorID: ptr("startup"), Action: "admin.seed", ObjectType: "platform", ReasonCode: "none", IPClass: "unknown"}
}
func outcome(chain, operation, result string) Event {
	e := intent(chain, operation)
	e.Phase = "outcome"
	e.Result = ptr(result)
	return e
}
func ptr(s string) *string { return &s }

func TestConcurrentAppendAndVerify(t *testing.T) {
	_, _, pool := integrationStores(t)
	c1, c2 := chainID(), chainID()
	defer cleanupChain(t, pool, c1, c2)
	const n = 16
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, n*2)
	stores := make([]*PgStore, n*2)
	for i := range stores {
		s, err := Open(context.Background(), os.Getenv("LMS_AUDIT_DSN"))
		if err != nil {
			t.Fatal(err)
		}
		stores[i] = s
		t.Cleanup(s.Close)
		wg.Add(1)
		go func(i int, s *PgStore) {
			defer wg.Done()
			<-start
			chain := c1
			if i%2 == 1 {
				chain = c2
			}
			_, err := s.Append(context.Background(), intent(chain, fmt.Sprintf("op-%d", i)))
			errs <- err
		}(i, s)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	store, err := Open(context.Background(), os.Getenv("LMS_AUDIT_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for _, chain := range []string{c1, c2} {
		v, err := store.Verify(context.Background(), chain)
		if err != nil || !v.OK || v.Checked != n {
			t.Fatalf("initial parallel append verify: %+v %v", v, err)
		}
	}
	start = make(chan struct{})
	errs = make(chan error, n)
	wg = sync.WaitGroup{}
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, err := stores[i].Append(context.Background(), intent(c1, fmt.Sprintf("same-%d", i)))
			errs <- err
		}(i)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	v, err := store.Verify(context.Background(), c1)
	if err != nil || !v.OK || v.Checked != n*2 {
		t.Fatalf("same-chain append verify: %+v %v", v, err)
	}
}

func TestAppendPreservesRequestIDAndDefaultsReasonCode(t *testing.T) {
	_, runtime, pool := integrationStores(t)
	chain := chainID()
	defer cleanupChain(t, pool, chain)
	e := intent(chain, "op-request-preserve")
	e.RequestID = "request-preserve"
	e.ReasonCode = ""
	got, err := runtime.Append(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	if got.RequestID != e.RequestID {
		t.Fatalf("request id = %q, want %q", got.RequestID, e.RequestID)
	}
	if got.ReasonCode != "none" {
		t.Fatalf("reason code = %q, want none", got.ReasonCode)
	}
}

func TestVerifyDetectsTamperDeleteReorder(t *testing.T) {
	owner, _, pool := integrationStores(t)
	chain := chainID()
	defer cleanupChain(t, pool, chain)
	for i := 0; i < 3; i++ {
		if _, err := owner.Append(context.Background(), intent(chain, fmt.Sprintf("op-%d", i))); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(context.Background(), `UPDATE audit.events SET action='course.edit' WHERE chain_id=$1 AND seq=2`, chain); err != nil {
		t.Fatal(err)
	}
	v, err := owner.Verify(context.Background(), chain)
	if err != nil || v.OK || v.FirstBadSeq != 2 {
		t.Fatalf("tamper result %+v %v", v, err)
	}
	if _, err = pool.Exec(context.Background(), `UPDATE audit.events SET action='admin.seed' WHERE chain_id=$1 AND seq=2`, chain); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(context.Background(), `DELETE FROM audit.events WHERE chain_id=$1 AND seq=2`, chain); err != nil {
		t.Fatal(err)
	}
	v, err = owner.Verify(context.Background(), chain)
	if err != nil || v.OK || v.FirstBadSeq != 3 {
		t.Fatalf("delete result %+v %v", v, err)
	}
	cleanupChain(t, pool, chain)
	for i := 0; i < 3; i++ {
		if _, err = owner.Append(context.Background(), intent(chain, fmt.Sprintf("reorder-%d", i))); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = pool.Exec(context.Background(), `UPDATE audit.events SET seq=seq+10 WHERE chain_id=$1 AND seq=2`, chain); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(context.Background(), `UPDATE audit.events SET seq=2 WHERE chain_id=$1 AND seq=3`, chain); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(context.Background(), `UPDATE audit.events SET seq=3 WHERE chain_id=$1 AND seq=12`, chain); err != nil {
		t.Fatal(err)
	}
	v, err = owner.Verify(context.Background(), chain)
	if err != nil || v.OK || v.FirstBadSeq != 2 {
		t.Fatalf("reorder result %+v %v", v, err)
	}
	cleanupChain(t, pool, chain)
	bad := outcome(chain, "orphan", "success")
	if _, err = owner.Append(context.Background(), bad); err != nil {
		t.Fatal(err)
	}
	v, err = owner.Verify(context.Background(), chain)
	if err != nil || v.OK || v.FirstBadSeq != 1 {
		t.Fatalf("orphan outcome result %+v %v", v, err)
	}
	cleanupChain(t, pool, chain)
	if _, err = owner.Append(context.Background(), intent(chain, "duplicate")); err != nil {
		t.Fatal(err)
	}
	if _, err = owner.Append(context.Background(), outcome(chain, "duplicate", "success")); err != nil {
		t.Fatal(err)
	}
	if _, err = owner.Append(context.Background(), outcome(chain, "duplicate", "success")); err == nil {
		t.Fatal("duplicate outcome accepted")
	}
}

func TestRuntimeRoleAppendOnly(t *testing.T) {
	_, runtime, pool := integrationStores(t)
	// Restore the intended privileges with plain SQL as the owner, so cleanup cannot depend on
	// Migrate succeeding. Registered before the over-grant so it always runs.
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), `REVOKE ALL ON SCHEMA audit FROM lms_runtime; REVOKE ALL ON ALL TABLES IN SCHEMA audit FROM lms_runtime; GRANT USAGE ON SCHEMA audit TO lms_runtime; GRANT INSERT, SELECT ON audit.events TO lms_runtime`); err != nil {
			t.Errorf("restore runtime privileges: %v", err)
		}
	})
	if _, err := pool.Exec(context.Background(), `GRANT ALL ON SCHEMA audit TO lms_runtime; GRANT ALL ON ALL TABLES IN SCHEMA audit TO lms_runtime`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(context.Background(), os.Getenv("LMS_AUDIT_MIGRATE_DSN"), os.Getenv("LMS_AUDIT_RUNTIME_PASSWORD")); err != nil {
		t.Fatalf("reapply migration: %v", err)
	}
	var create, eventsUpdate, eventsDelete, eventsTruncate bool
	var migrationPrivileges string
	if err := pool.QueryRow(context.Background(), `SELECT has_schema_privilege('lms_runtime','audit','CREATE'), has_table_privilege('lms_runtime','audit.events','UPDATE'), has_table_privilege('lms_runtime','audit.events','DELETE'), has_table_privilege('lms_runtime','audit.events','TRUNCATE'), COALESCE((SELECT string_agg(privilege_type, ',') FROM information_schema.role_table_grants WHERE grantee='lms_runtime' AND table_schema='audit' AND table_name='schema_migrations'),'')`).Scan(&create, &eventsUpdate, &eventsDelete, &eventsTruncate, &migrationPrivileges); err != nil {
		t.Fatal(err)
	}
	if create || eventsUpdate || eventsDelete || eventsTruncate || migrationPrivileges != "" {
		t.Fatalf("runtime privileges after migration: schema CREATE=%v events UPDATE=%v DELETE=%v TRUNCATE=%v schema_migrations=%q", create, eventsUpdate, eventsDelete, eventsTruncate, migrationPrivileges)
	}
	chain := chainID()
	defer cleanupChain(t, pool, chain)
	if _, err := runtime.Append(context.Background(), intent(chain, "runtime-op")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runtime.List(context.Background(), chain, Filter{}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`UPDATE audit.events SET action='admin.seed' WHERE chain_id='` + chain + `'`, `DELETE FROM audit.events WHERE chain_id='` + chain + `'`, `TRUNCATE audit.events`} {
		tx, err := runtime.pool.Begin(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(context.Background(), q)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			_ = tx.Rollback(context.Background())
			t.Fatalf("query %q error = %v, want SQLSTATE 42501", q, err)
		}
		if rollbackErr := tx.Rollback(context.Background()); rollbackErr != nil {
			t.Fatalf("rollback query %q: %v", q, rollbackErr)
		}
	}
	_, err := runtime.pool.Exec(context.Background(), `CREATE TABLE audit.runtime_forbidden(id int)`)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("CREATE TABLE error = %v, want SQLSTATE 42501", err)
	}
}

func TestLockTimeoutReturnsUnavailable(t *testing.T) {
	owner, store, pool := integrationStores(t)
	chain := chainID()
	defer cleanupChain(t, pool, chain)
	conn, err := pgx.Connect(context.Background(), os.Getenv("LMS_AUDIT_MIGRATE_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	tx, err := conn.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err = tx.Exec(context.Background(), `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, chain); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	_, err = store.Append(context.Background(), intent(chain, "timeout"))
	elapsed := time.Since(started)
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("append error = %v, want unavailable", err)
	}
	if elapsed < time.Second || elapsed > 4*time.Second {
		t.Fatalf("elapsed %s, want around two seconds", elapsed)
	}
	v, err := owner.Verify(context.Background(), chain)
	if err != nil || v.Checked != 0 {
		t.Fatalf("timeout wrote an event: %+v %v", v, err)
	}
}
