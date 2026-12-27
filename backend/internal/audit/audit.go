// Package audit stores append-only hash-chained audit events. Truncating a chain's tail is not
// detectable without external checkpoints.
package audit

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const PlatformChain = "platform"
const zeroHash = "0000000000000000000000000000000000000000000000000000000000000000"

var ErrUnavailable = errors.New("audit store unavailable")
var ErrBadCursor = errors.New("invalid audit cursor")

type ValidationError struct{ Field string }

func (e *ValidationError) Error() string { return "invalid audit event field: " + e.Field }

type Event struct {
	SchemaVersion int       `json:"schema_version"`
	EventID       string    `json:"event_id"`
	OperationID   string    `json:"operation_id"`
	Phase         string    `json:"phase"`
	ChainID       string    `json:"chain_id"`
	TenantID      *string   `json:"tenant_id"`
	Seq           int64     `json:"seq"`
	OccurredAt    time.Time `json:"occurred_at"`
	ActorType     string    `json:"actor_type"`
	ActorID       *string   `json:"actor_id"`
	Action        string    `json:"action"`
	ObjectType    string    `json:"object_type"`
	ObjectID      *string   `json:"object_id"`
	ObjectVersion *int      `json:"object_version"`
	SubjectID     *string   `json:"subject_id"`
	RoleCode      *string   `json:"role_code"`
	ScopeKind     *string   `json:"scope_kind"`
	ScopeID       *string   `json:"scope_id"`
	Result        *string   `json:"result"`
	ReasonCode    string    `json:"reason_code"`
	RequestID     string    `json:"request_id"`
	IPClass       string    `json:"ip_class"`
	PrevHash      string    `json:"prev_hash"`
	Hash          string    `json:"hash"`
}
type Filter struct {
	Object, Actor, Action string
	From, To              time.Time
	Unresolved            bool
	Cursor                string
	Limit                 int
}
type VerifyResult struct {
	Chain       string
	OK          bool
	Checked     int
	FirstBadSeq int64
}
type Store interface {
	Append(context.Context, Event) (Event, error)
	List(context.Context, string, Filter) ([]Event, string, error)
	Unresolved(context.Context, string, time.Duration) ([]Event, error)
	Verify(context.Context, string) (VerifyResult, error)
	Close()
}
type PgStore struct{ pool *pgxpool.Pool }

//go:embed migrations/*.sql
var migrationFiles embed.FS

const idPattern = `^[a-z0-9][a-z0-9_-]{0,127}$`

var idRE = regexp.MustCompile(idPattern)
var codeRE = regexp.MustCompile(`^[a-z_]{1,64}$`)

func oneOf(v string, values ...string) bool {
	for _, x := range values {
		if v == x {
			return true
		}
	}
	return false
}

// ValidAction reports whether action is in the event action allow-list.
func ValidAction(action string) bool {
	return oneOf(action, Actions()...)
}

// Actions returns the audit action allow-list.
func Actions() []string {
	return []string{"auth.attempt", "auth.login", "auth.refresh", "auth.logout", "auth.password.change", "platform.bootstrap", "admin.seed", "tenant.provision", "tenant.list", "tenant.delete", "user.list", "user.create", "role.assign", "role.remove", "course.create", "course.edit", "course.publish", "enrolment.create", "enrolment.read", "lesson.read", "progress.complete", "audit.read", "audit.verify"}
}

func Validate(e Event) error {
	// Callers must pass only identifiers taken from the graph.
	if e.EventID != "" && !idRE.MatchString(e.EventID) {
		return &ValidationError{"event_id"}
	}
	if !idRE.MatchString(e.OperationID) {
		return &ValidationError{"operation_id"}
	}
	if !idRE.MatchString(e.ChainID) {
		return &ValidationError{"chain_id"}
	}
	if e.RequestID != "" && !idRE.MatchString(e.RequestID) {
		return &ValidationError{"request_id"}
	}
	for _, f := range []struct {
		name  string
		value *string
	}{{"tenant_id", e.TenantID}, {"actor_id", e.ActorID}, {"object_id", e.ObjectID}, {"subject_id", e.SubjectID}, {"scope_id", e.ScopeID}} {
		if f.value != nil && !idRE.MatchString(*f.value) {
			return &ValidationError{f.name}
		}
	}
	if !oneOf(e.Phase, "intent", "outcome") {
		return &ValidationError{"phase"}
	}
	if !oneOf(e.ActorType, "anonymous", "user", "service", "device", "system") {
		return &ValidationError{"actor_type"}
	}
	if !oneOf(e.IPClass, "public", "private", "loopback", "unknown") {
		return &ValidationError{"ip_class"}
	}
	if !oneOf(e.ReasonCode, "none", "permission_denied", "validation_failed", "not_found", "conflict", "rate_limited", "lockout", "bad_credentials", "internal_error", "partial_write", "unknown_state") {
		return &ValidationError{"reason_code"}
	}
	if !oneOf(e.ObjectType, "platform", "tenant", "user", "role_binding", "course", "enrolment", "lesson", "session", "audit_chain") {
		return &ValidationError{"object_type"}
	}
	if !ValidAction(e.Action) {
		return &ValidationError{"action"}
	}
	if e.Phase == "intent" && e.Result != nil {
		return &ValidationError{"result"}
	}
	if e.Phase == "outcome" && (e.Result == nil || !oneOf(*e.Result, "success", "denied", "error", "partial", "unknown", "no_op")) {
		return &ValidationError{"result"}
	}
	for name, v := range map[string]*string{"role_code": e.RoleCode, "scope_kind": e.ScopeKind} {
		if v != nil && !codeRE.MatchString(*v) {
			return &ValidationError{name}
		}
	}
	return nil
}

func eventMap(e Event) map[string]any {
	return map[string]any{"schema_version": e.SchemaVersion, "event_id": e.EventID, "operation_id": e.OperationID, "phase": e.Phase, "chain_id": e.ChainID, "tenant_id": e.TenantID, "seq": e.Seq, "occurred_at": e.OccurredAt.UTC().Format(time.RFC3339Nano), "actor_type": e.ActorType, "actor_id": e.ActorID, "action": e.Action, "object_type": e.ObjectType, "object_id": e.ObjectID, "object_version": e.ObjectVersion, "subject_id": e.SubjectID, "role_code": e.RoleCode, "scope_kind": e.ScopeKind, "scope_id": e.ScopeID, "result": e.Result, "reason_code": e.ReasonCode, "request_id": e.RequestID, "ip_class": e.IPClass, "prev_hash": e.PrevHash}
}
func CanonicalJSONV1(e Event) []byte {
	m := eventMap(e)
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(',')
		}
		kb, _ := json.Marshal(k)
		vb, _ := json.Marshal(m[k])
		b.Write(kb)
		b.WriteByte(':')
		b.Write(vb)
	}
	b.WriteByte('}')
	return []byte(b.String())
}
func Hash(e Event) string {
	sum := sha256.Sum256(CanonicalJSONV1(e))
	return hex.EncodeToString(sum[:])
}
func encodeCursor(chain string, seq int64) string {
	b, _ := json.Marshal([]any{chain, seq})
	return base64.RawURLEncoding.EncodeToString(b)
}
func decodeCursor(cursor, requested string) (string, int64, error) {
	b, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return "", 0, ErrBadCursor
	}
	var v []json.RawMessage
	if json.Unmarshal(b, &v) != nil || len(v) != 2 {
		return "", 0, ErrBadCursor
	}
	var chain string
	var seq int64
	if json.Unmarshal(v[0], &chain) != nil || json.Unmarshal(v[1], &seq) != nil || chain != requested || seq < 1 {
		return "", 0, ErrBadCursor
	}
	return chain, seq, nil
}

func Open(ctx context.Context, dsn string) (*PgStore, error) {
	p, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("open audit store: %s", connectionFailureClass(err))
	}
	if err = p.Ping(ctx); err != nil {
		p.Close()
		return nil, fmt.Errorf("open audit store: %s", connectionFailureClass(err))
	}
	return &PgStore{p}, nil
}

func connectionFailureClass(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "28P01", "28000":
			return "authentication failed"
		case "3D000":
			return "database missing"
		default:
			return "other"
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "timeout"
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return "network refused or unreachable"
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		return "network refused or unreachable"
	}
	return "other"
}
func (s *PgStore) Chains(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT chain_id FROM audit.events ORDER BY chain_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	chains := []string{}
	for rows.Next() {
		var chain string
		if err := rows.Scan(&chain); err != nil {
			return nil, err
		}
		chains = append(chains, chain)
	}
	return chains, rows.Err()
}

func (s *PgStore) Close() { s.pool.Close() }

func Migrate(ctx context.Context, dsn, runtimePassword string) error {
	p, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return errors.New("connect for audit migration: connection failed")
	}
	defer p.Close()
	if err = p.Ping(ctx); err != nil {
		return errors.New("connect for audit migration: connection failed")
	}
	if _, err = p.Exec(ctx, `CREATE SCHEMA IF NOT EXISTS audit; CREATE TABLE IF NOT EXISTS audit.schema_migrations (version text PRIMARY KEY, checksum text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return fmt.Errorf("prepare audit migrations: %w", err)
	}
	entries, err := migrationFiles.ReadDir("migrations")
	if err != nil {
		return fmt.Errorf("read audit migrations: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := "migrations/" + entry.Name()
		body, err := migrationFiles.ReadFile(name)
		if err != nil {
			return fmt.Errorf("read audit migration: %w", err)
		}
		sum := sha256.Sum256(body)
		checksum := hex.EncodeToString(sum[:])
		tx, err := p.Begin(ctx)
		if err != nil {
			return fmt.Errorf("begin audit migration: %w", err)
		}
		var old string
		err = tx.QueryRow(ctx, `SELECT checksum FROM audit.schema_migrations WHERE version=$1`, entry.Name()).Scan(&old)
		if err == nil {
			if old != checksum {
				tx.Rollback(ctx)
				return fmt.Errorf("audit migration checksum mismatch: %s", entry.Name())
			}
			tx.Rollback(ctx)
			continue
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			tx.Rollback(ctx)
			return fmt.Errorf("check audit migration: %w", err)
		}
		if _, err = tx.Exec(ctx, string(body), pgx.QueryExecModeSimpleProtocol); err == nil {
			_, err = tx.Exec(ctx, `INSERT INTO audit.schema_migrations(version,checksum) VALUES($1,$2)`, entry.Name(), checksum)
		}
		if err != nil {
			tx.Rollback(ctx)
			return fmt.Errorf("apply audit migration: %w", err)
		}
		if err = tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit audit migration: %w", err)
		}
	}
	if runtimePassword == "" {
		return errors.New("LMS_AUDIT_RUNTIME_PASSWORD is required")
	}
	var exists bool
	if err = p.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_roles WHERE rolname='lms_runtime')`).Scan(&exists); err != nil {
		return fmt.Errorf("check audit runtime role: %w", err)
	}
	quoted := `'` + strings.ReplaceAll(runtimePassword, `'`, `''`) + `'`
	statement := `CREATE ROLE lms_runtime LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD ` + quoted
	if exists {
		statement = `ALTER ROLE lms_runtime LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD ` + quoted
	}
	if _, err = p.Exec(ctx, statement); err != nil {
		return errors.New("configure audit runtime role failed")
	}
	rows, err := p.Query(ctx, `SELECT r.rolname FROM pg_auth_members m JOIN pg_roles r ON r.oid=m.roleid JOIN pg_roles u ON u.oid=m.member WHERE u.rolname='lms_runtime'`)
	if err != nil {
		return fmt.Errorf("inspect audit runtime memberships: %w", err)
	}
	var memberships []string
	for rows.Next() {
		var role string
		if err = rows.Scan(&role); err != nil {
			rows.Close()
			return fmt.Errorf("inspect audit runtime memberships: %w", err)
		}
		memberships = append(memberships, role)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return fmt.Errorf("inspect audit runtime memberships: %w", err)
	}
	for _, role := range memberships {
		if _, err = p.Exec(ctx, `REVOKE `+pgx.Identifier{role}.Sanitize()+` FROM lms_runtime`); err != nil {
			return fmt.Errorf("remove audit runtime membership: %w", err)
		}
	}
	for _, q := range []string{`REVOKE ALL ON SCHEMA audit FROM PUBLIC`, `REVOKE ALL ON ALL TABLES IN SCHEMA audit FROM PUBLIC`, `REVOKE ALL ON SCHEMA audit FROM lms_runtime`, `REVOKE ALL ON ALL TABLES IN SCHEMA audit FROM lms_runtime`, `GRANT USAGE ON SCHEMA audit TO lms_runtime`, `GRANT INSERT, SELECT ON audit.events TO lms_runtime`} {
		if _, err = p.Exec(ctx, q); err != nil {
			return fmt.Errorf("grant audit runtime privileges: %w", err)
		}
	}
	return nil
}

const columns = `schema_version,event_id,operation_id,phase,chain_id,tenant_id,seq,occurred_at,actor_type,actor_id,action,object_type,object_id,object_version,subject_id,role_code,scope_kind,scope_id,result,reason_code,request_id,ip_class,prev_hash,hash`

func scanEvent(row pgx.Row) (Event, error) {
	var e Event
	err := row.Scan(&e.SchemaVersion, &e.EventID, &e.OperationID, &e.Phase, &e.ChainID, &e.TenantID, &e.Seq, &e.OccurredAt, &e.ActorType, &e.ActorID, &e.Action, &e.ObjectType, &e.ObjectID, &e.ObjectVersion, &e.SubjectID, &e.RoleCode, &e.ScopeKind, &e.ScopeID, &e.Result, &e.ReasonCode, &e.RequestID, &e.IPClass, &e.PrevHash, &e.Hash)
	return e, err
}
func (s *PgStore) Append(ctx context.Context, e Event) (Event, error) {
	e.EventID = uuid.NewString()
	if e.RequestID == "" {
		e.RequestID = uuid.NewString()
	}
	if e.ReasonCode == "" {
		e.ReasonCode = "none"
	}
	e.SchemaVersion = 1
	e.OccurredAt = time.Now().UTC().Truncate(time.Microsecond)
	if err := Validate(e); err != nil {
		return Event{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Event{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer tx.Rollback(context.Background())
	if _, err = tx.Exec(ctx, `SET LOCAL lock_timeout='2s'`); err != nil {
		return Event{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, e.ChainID); err != nil {
		return Event{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	var headSeq int64
	var prev string
	err = tx.QueryRow(ctx, `SELECT seq,hash FROM audit.events WHERE chain_id=$1 ORDER BY seq DESC LIMIT 1`, e.ChainID).Scan(&headSeq, &prev)
	if errors.Is(err, pgx.ErrNoRows) {
		prev = zeroHash
	} else if err != nil {
		return Event{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	e.Seq = headSeq + 1
	e.PrevHash = prev
	e.Hash = Hash(e)
	_, err = tx.Exec(ctx, `INSERT INTO audit.events (`+columns+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24)`, e.SchemaVersion, e.EventID, e.OperationID, e.Phase, e.ChainID, e.TenantID, e.Seq, e.OccurredAt, e.ActorType, e.ActorID, e.Action, e.ObjectType, e.ObjectID, e.ObjectVersion, e.SubjectID, e.RoleCode, e.ScopeKind, e.ScopeID, e.Result, e.ReasonCode, e.RequestID, e.IPClass, e.PrevHash, e.Hash)
	if err != nil {
		return Event{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if err = tx.Commit(ctx); err != nil {
		return Event{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return e, nil
}

func (s *PgStore) List(ctx context.Context, chain string, f Filter) ([]Event, string, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	before := int64(0)
	if f.Cursor != "" {
		_, seq, err := decodeCursor(f.Cursor, chain)
		if err != nil {
			return nil, "", err
		}
		before = seq
	}
	rows, err := s.pool.Query(ctx, `SELECT `+columns+` FROM audit.events WHERE chain_id=$1 AND ($2='' OR object_id=$2) AND ($3='' OR actor_id=$3) AND ($4='' OR action=$4) AND ($5::timestamptz IS NULL OR occurred_at >= $5) AND ($6::timestamptz IS NULL OR occurred_at <= $6) AND ($7=0 OR seq<$7) AND (NOT $8 OR (phase='intent' AND NOT EXISTS (SELECT 1 FROM audit.events o WHERE o.chain_id=audit.events.chain_id AND o.operation_id=audit.events.operation_id AND o.phase='outcome'))) ORDER BY seq DESC LIMIT $9`, chain, f.Object, f.Actor, f.Action, nullTime(f.From), nullTime(f.To), before, f.Unresolved, limit+1)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	out := make([]Event, 0, limit)
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, "", err
		}
		out = append(out, e)
	}
	if err = rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		next = encodeCursor(chain, out[len(out)-1].Seq)
	}
	return out, next, nil
}
func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}
func (s *PgStore) Unresolved(ctx context.Context, chain string, olderThan time.Duration) ([]Event, error) {
	cutoff := time.Now().UTC().Add(-olderThan)
	rows, err := s.pool.Query(ctx, `SELECT `+columns+` FROM audit.events i WHERE i.chain_id=$1 AND i.phase='intent' AND i.occurred_at < $2 AND NOT EXISTS (SELECT 1 FROM audit.events o WHERE o.chain_id=i.chain_id AND o.operation_id=i.operation_id AND o.phase='outcome') ORDER BY i.seq`, chain, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
func (s *PgStore) Verify(ctx context.Context, chain string) (VerifyResult, error) {
	res := VerifyResult{Chain: chain, OK: true}
	rows, err := s.pool.Query(ctx, `SELECT `+columns+` FROM audit.events WHERE chain_id=$1 ORDER BY seq`, chain)
	if err != nil {
		return res, err
	}
	defer rows.Close()
	expected := int64(1)
	prev := zeroHash
	intents, outcomes := map[string]bool{}, map[string]bool{}
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return res, err
		}
		res.Checked++
		bad := e.Seq != expected || e.PrevHash != prev || e.Hash != Hash(e)
		if e.Phase == "intent" {
			if intents[e.OperationID] {
				bad = true
			}
			if outcomes[e.OperationID] {
				bad = true
			}
			intents[e.OperationID] = true
		} else {
			if outcomes[e.OperationID] || (!intents[e.OperationID] && (e.Result == nil || *e.Result != "denied")) {
				bad = true
			}
			outcomes[e.OperationID] = true
		}
		if bad {
			res.OK = false
			res.FirstBadSeq = e.Seq
			return res, nil
		}
		expected++
		prev = e.Hash
	}
	if err = rows.Err(); err != nil {
		return res, err
	}
	return res, nil
}
