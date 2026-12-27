// Package graph is the persistence boundary, implemented on the Nexus graph
// (generated client in build/). Tenant data is only reachable through a Tenant
// handle, which starts at the Institution node and walks down; there is no
// function that fetches tenant data by ID alone.
package graph

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	buildclient "lms-poc/build/client/clientset/versioned"

	dirv1 "lms-poc/build/apis/directory.lms.io/v1"
	platv1 "lms-poc/build/apis/platform.lms.io/v1"
	rootv1 "lms-poc/build/apis/root.lms.io/v1"
	nx "lms-poc/build/nexus-client"
)

var (
	ErrNotFound = errors.New("not found")
	ErrExists   = errors.New("already exists")
)

type PartialWriteError struct{ Err error }

func (e *PartialWriteError) Error() string { return e.Err.Error() }
func (e *PartialWriteError) Unwrap() error { return e.Err }

type AmbiguousWriteError struct{ Err error }

func (e *AmbiguousWriteError) Error() string { return e.Err.Error() }
func (e *AmbiguousWriteError) Unwrap() error { return e.Err }

func classifyCreateCourseError(err error) error {
	var status apierrors.APIStatus
	if errors.As(err, &status) && status.Status().Code >= 500 ||
		apierrors.IsTimeout(err) ||
		apierrors.IsServerTimeout(err) ||
		apierrors.IsInternalError(err) ||
		apierrors.IsServiceUnavailable(err) ||
		apierrors.IsTooManyRequests(err) {
		return &AmbiguousWriteError{Err: err}
	}
	if errors.As(err, &status) {
		return mapErr(err)
	}
	return &AmbiguousWriteError{Err: err}
}

func classifyUpdatePatchError(err error) error {
	if apierrors.IsNotFound(err) {
		return ErrNotFound
	}
	return classifyCreateCourseError(err)
}

func waitForCachedUpdate(ctx context.Context, matches func() bool) {
	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		if matches() {
			return
		}
		select {
		case <-ctx.Done():
			log.Printf("warning: graph update succeeded but cache did not converge before context ended")
			return
		case <-deadline.C:
			log.Printf("warning: graph update succeeded but cache did not converge before timeout")
			return
		case <-ticker.C:
		}
	}
}

func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case nx.IsNotFound(err), nx.IsChildNotFound(err):
		return ErrNotFound
	case nx.IsAlreadyExists(err):
		return ErrExists
	}
	return err
}

// NewID returns a random, label-safe identifier with a readable prefix.
func NewID(prefix string) string {
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand failure is unrecoverable
	}
	return prefix + "_" + hex.EncodeToString(b)
}

// EmailKey is the node name for an email: raw emails are not valid label values.
func EmailKey(email string) string {
	h := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return hex.EncodeToString(h[:16])
}

func meta(name string) metav1.ObjectMeta { return metav1.ObjectMeta{Name: name} }

type Graph struct {
	courseWrites sync.Mutex
	c            *nx.Clientset
	// typed is the plain generated Kubernetes clientset. It is used where the Nexus helpers
	// would delete the object on a failed update or retry for minutes (role patches, sessions).
	typed buildclient.Interface
	// versionWriteFault is set only by integration tests (fault_integration.go). It is atomic
	// because Tenant is called concurrently by every request.
	versionWriteFault atomic.Pointer[error]
}

// Connect opens the Nexus graph on the cluster in kubeconfig (or in-cluster),
// starts the relationship subscriptions and ensures the root singletons exist.
func Connect(ctx context.Context, kubeconfig string) (*Graph, error) {
	var cfg *rest.Config
	var err error
	if kubeconfig != "" {
		cfg, err = clientcmd.BuildConfigFromFlags("", kubeconfig)
	} else {
		cfg, err = rest.InClusterConfig()
	}
	if err != nil {
		return nil, fmt.Errorf("kubernetes config: %w", err)
	}
	cfg.QPS, cfg.Burst = 50, 100
	c, err := nx.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	typed, err := buildclient.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	c.SubscribeAll()
	syncCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if err := c.WaitForCacheSync(syncCtx); err != nil {
		return nil, fmt.Errorf("graph cache sync: %w", err)
	}
	g := &Graph{c: c, typed: typed}
	if err := g.ensureRoots(ctx); err != nil {
		return nil, err
	}
	return g, nil
}

func (g *Graph) Close() { g.c.UnsubscribeAll() }

func (g *Graph) ensureRoots(ctx context.Context) error {
	root, err := g.c.GetRootRoot(ctx)
	if nx.IsNotFound(err) {
		root, err = g.c.AddRootRoot(ctx, &rootv1.Root{ObjectMeta: meta("default")})
		if nx.IsAlreadyExists(err) {
			root, err = g.c.GetRootRoot(ctx)
		}
	}
	if err != nil {
		return fmt.Errorf("root node: %w", err)
	}
	if _, err := root.GetPlatform(ctx); err != nil {
		if _, err = root.AddPlatform(ctx, &platv1.Platform{ObjectMeta: meta("default")}); err != nil && !nx.IsAlreadyExists(err) {
			return fmt.Errorf("platform node: %w", err)
		}
	}
	if _, err := root.GetDirectory(ctx); err != nil {
		if _, err = root.AddDirectory(ctx, &dirv1.Directory{ObjectMeta: meta("default")}); err != nil && !nx.IsAlreadyExists(err) {
			return fmt.Errorf("directory node: %w", err)
		}
	}
	return nil
}

func (g *Graph) platform(ctx context.Context) (*nx.PlatformPlatform, error) {
	root, err := g.c.GetRootRoot(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	p, err := root.GetPlatform(ctx)
	return p, mapErr(err)
}

func (g *Graph) directory(ctx context.Context) (*nx.DirectoryDirectory, error) {
	root, err := g.c.GetRootRoot(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	d, err := root.GetDirectory(ctx)
	return d, mapErr(err)
}

// ---- platform principals and sessions ----

type PlatformAdmin struct {
	MustChangePassword                     bool
	ID, Email, DisplayName, Status, PwHash string
	Failed                                 int
	LockedUntil                            int64
}

// FounderID is the fixed name of the first platform admin. Creating it is
// atomic, so platform bootstrap can happen exactly once.
const FounderID = "founder"

func (g *Graph) CreatePlatformAdmin(ctx context.Context, a PlatformAdmin) error {
	p, err := g.platform(ctx)
	if err != nil {
		return err
	}
	n, err := p.AddAdmins(ctx, &platv1.PlatformAdmin{ObjectMeta: meta(a.ID), Spec: platv1.PlatformAdminSpec{
		Email: a.Email, DisplayName: a.DisplayName, Status: a.Status, PwHash: a.PwHash,
		Failed: a.Failed, LockedUntil: a.LockedUntil, MustChangePassword: a.MustChangePassword}})
	if err != nil {
		return mapErr(err)
	}
	// The generated Add* is idempotent: if the node already existed it returns the
	// existing one without error. The salted hash is unique to this call, so a
	// mismatch means another caller created it first.
	if n.Spec.PwHash != a.PwHash {
		return ErrExists
	}
	return nil
}

func (g *Graph) DeletePlatformAdmin(ctx context.Context, id string) error {
	p, err := g.platform(ctx)
	if err != nil {
		return err
	}
	if err := mapErr(p.DeleteAdmins(ctx, id)); err != nil {
		return err
	}
	_, err = g.DeleteSessionsBySubject(ctx, id)
	return err
}

func (g *Graph) GetPlatformAdmin(ctx context.Context, id string) (*PlatformAdmin, error) {
	p, err := g.platform(ctx)
	if err != nil {
		return nil, err
	}
	n, err := p.GetAdmins(ctx, id)
	if err != nil {
		return nil, mapErr(err)
	}
	s := n.Spec
	return &PlatformAdmin{ID: id, Email: s.Email, DisplayName: s.DisplayName, Status: s.Status, PwHash: s.PwHash,
		Failed: s.Failed, LockedUntil: s.LockedUntil, MustChangePassword: s.MustChangePassword}, nil
}

func (g *Graph) UpdatePlatformAdmin(ctx context.Context, a PlatformAdmin) error {
	p, err := g.platform(ctx)
	if err != nil {
		return err
	}
	n, err := p.GetAdmins(ctx, a.ID)
	if err != nil {
		return mapErr(err)
	}
	patch, err := json.Marshal(struct {
		Spec struct {
			Status             string `json:"status"`
			PwHash             string `json:"pwHash"`
			Failed             int    `json:"failed"`
			LockedUntil        int64  `json:"lockedUntil"`
			MustChangePassword bool   `json:"mustChangePassword"`
		} `json:"spec"`
	}{Spec: struct {
		Status             string `json:"status"`
		PwHash             string `json:"pwHash"`
		Failed             int    `json:"failed"`
		LockedUntil        int64  `json:"lockedUntil"`
		MustChangePassword bool   `json:"mustChangePassword"`
	}{a.Status, a.PwHash, a.Failed, a.LockedUntil, a.MustChangePassword}})
	if err != nil {
		return err
	}
	updateCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err = g.typed.PlatformLmsV1().PlatformAdmins().Patch(updateCtx, n.GetName(), types.MergePatchType, patch, metav1.PatchOptions{})
	if err != nil {
		return classifyUpdatePatchError(err)
	}
	waitForCachedUpdate(updateCtx, func() bool {
		cached, getErr := g.GetPlatformAdmin(updateCtx, a.ID)
		return getErr == nil && cached.Status == a.Status && cached.PwHash == a.PwHash && cached.Failed == a.Failed && cached.LockedUntil == a.LockedUntil && cached.MustChangePassword == a.MustChangePassword
	})
	return nil
}

type Session struct {
	ID, SubjectID, TenantID, RefreshHash string
	ExpiresAt                            int64
	Revoked                              bool
}

func (g *Graph) PutSession(ctx context.Context, s Session) error {
	p, err := g.platform(ctx)
	if err != nil {
		return err
	}
	_, err = p.AddSessions(ctx, &platv1.Session{ObjectMeta: meta(s.ID), Spec: platv1.SessionSpec{
		SubjectID: s.SubjectID, TenantID: s.TenantID, RefreshHash: s.RefreshHash, ExpiresAt: s.ExpiresAt, Revoked: s.Revoked}})
	return mapErr(err)
}

func (g *Graph) GetSession(ctx context.Context, id string) (*Session, error) {
	p, err := g.platform(ctx)
	if err != nil {
		return nil, err
	}
	n, err := p.GetSessions(ctx, id)
	if err != nil {
		return nil, mapErr(err)
	}
	sp := n.Spec
	return &Session{ID: id, SubjectID: sp.SubjectID, TenantID: sp.TenantID, RefreshHash: sp.RefreshHash,
		ExpiresAt: sp.ExpiresAt, Revoked: sp.Revoked}, nil
}

func (g *Graph) UpdateSession(ctx context.Context, s Session) error {
	p, err := g.platform(ctx)
	if err != nil {
		return err
	}
	n, err := p.GetSessions(ctx, s.ID)
	if err != nil {
		return mapErr(err)
	}
	patch, err := json.Marshal(struct {
		Spec struct {
			RefreshHash string `json:"refreshHash"`
			ExpiresAt   int64  `json:"expiresAt"`
			Revoked     bool   `json:"revoked"`
		} `json:"spec"`
	}{Spec: struct {
		RefreshHash string `json:"refreshHash"`
		ExpiresAt   int64  `json:"expiresAt"`
		Revoked     bool   `json:"revoked"`
	}{s.RefreshHash, s.ExpiresAt, s.Revoked}})
	if err != nil {
		return err
	}
	updateCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err = g.typed.PlatformLmsV1().Sessions().Patch(updateCtx, n.GetName(), types.MergePatchType, patch, metav1.PatchOptions{})
	if err != nil {
		return classifyUpdatePatchError(err)
	}
	waitForCachedUpdate(updateCtx, func() bool {
		cached, getErr := g.GetSession(updateCtx, s.ID)
		return getErr == nil && cached.RefreshHash == s.RefreshHash && cached.ExpiresAt == s.ExpiresAt && cached.Revoked == s.Revoked
	})
	return nil
}

func (g *Graph) DeleteSessionsBySubject(ctx context.Context, subjectID string) (int, error) {
	p, err := g.platform(ctx)
	if err != nil {
		return 0, err
	}
	sessions, err := p.GetAllSessions(ctx)
	if err != nil {
		return 0, mapErr(err)
	}
	deleted := 0
	var failures []error
	for _, n := range sessions {
		if err := ctx.Err(); err != nil {
			return deleted, errors.Join(errors.Join(failures...), err)
		}
		if n.Spec.SubjectID != subjectID {
			continue
		}
		if err := g.deleteSession(ctx, n.Name); err != nil {
			failures = append(failures, fmt.Errorf("delete session: %w", err))
			continue
		}
		deleted++
	}
	return deleted, errors.Join(failures...)
}

func (g *Graph) DeleteSessionsByTenant(ctx context.Context, tenantID string) (int, error) {
	p, err := g.platform(ctx)
	if err != nil {
		return 0, err
	}
	sessions, err := p.GetAllSessions(ctx)
	if err != nil {
		return 0, mapErr(err)
	}
	deleted := 0
	var failures []error
	for _, n := range sessions {
		if err := ctx.Err(); err != nil {
			return deleted, errors.Join(errors.Join(failures...), err)
		}
		if n.Spec.TenantID != tenantID {
			continue
		}
		if err := g.deleteSession(ctx, n.Name); err != nil {
			failures = append(failures, fmt.Errorf("delete session: %w", err))
			continue
		}
		deleted++
	}
	return deleted, errors.Join(failures...)
}

type SweepResult struct {
	Seen, Expired, Orphaned, Candidates, Deleted int
}

type OrphanCandidates map[string]struct{}

func (g *Graph) SweepSessions(ctx context.Context, now time.Time, previous OrphanCandidates) (SweepResult, OrphanCandidates, error) {
	return g.sweepSessions(ctx, now, previous, nil)
}

// The internal selector lets real-cluster tests exercise sweeps on only their
// own fixtures. Production sweeps always use the public, unfiltered entry point.
func (g *Graph) sweepSessions(ctx context.Context, now time.Time, previous OrphanCandidates, include func(subject, tenant string) bool) (SweepResult, OrphanCandidates, error) {
	p, err := g.platform(ctx)
	if err != nil {
		return SweepResult{}, nil, err
	}
	sessions, err := p.GetAllSessions(ctx)
	if err != nil {
		return SweepResult{}, nil, mapErr(err)
	}
	result := SweepResult{}
	candidates := OrphanCandidates{}
	var failures []error
	for _, n := range sessions {
		if include != nil && !include(n.Spec.SubjectID, n.Spec.TenantID) {
			continue
		}
		result.Seen++
		if err := ctx.Err(); err != nil {
			return result, candidates, errors.Join(errors.Join(failures...), err)
		}
		s := n.Spec
		sessionID := n.Name
		if s.ExpiresAt >= now.Unix() {
			if s.TenantID == PlatformTenant {
				if _, err := g.GetPlatformAdmin(ctx, s.SubjectID); err == nil {
					continue
				} else if err != ErrNotFound {
					failures = append(failures, fmt.Errorf("check platform session subject: %w", err))
					continue
				}
			} else {
				tenant, err := g.Tenant(ctx, s.TenantID)
				if err == nil {
					if _, err := tenant.GetUser(ctx, s.SubjectID); err == nil {
						continue
					} else if err != ErrNotFound {
						failures = append(failures, fmt.Errorf("check tenant session subject: %w", err))
						continue
					}
				} else if err != ErrNotFound {
					failures = append(failures, fmt.Errorf("check tenant session: %w", err))
					continue
				}
			}
			result.Orphaned++
			if _, seen := previous[sessionID]; !seen {
				candidates[sessionID] = struct{}{}
				result.Candidates++
				continue
			}
		} else {
			result.Expired++
		}
		if err := g.deleteSession(ctx, sessionID); err != nil {
			failures = append(failures, fmt.Errorf("delete session: %w", err))
			continue
		}
		result.Deleted++
	}
	return result, candidates, errors.Join(failures...)
}

func (g *Graph) deleteSession(ctx context.Context, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	deleteCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err := g.typed.PlatformLmsV1().Sessions().Delete(deleteCtx, name, metav1.DeleteOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	return err
}

// ---- email index (resolves tenant from the account) ----

const PlatformTenant = "_platform"

type EmailEntry struct{ TenantID, UserID string }

func (g *Graph) PutEmail(ctx context.Context, email string, e EmailEntry) error {
	d, err := g.directory(ctx)
	if err != nil {
		return err
	}
	n, err := d.AddEmailIndex(ctx, &dirv1.EmailIndex{ObjectMeta: meta(EmailKey(email)),
		Spec: dirv1.EmailIndexSpec{TenantID: e.TenantID, UserID: e.UserID}})
	if err != nil {
		return mapErr(err)
	}
	// Add* is idempotent (see CreatePlatformAdmin); the caller's user id is unique
	// per attempt, so a different owner means the email was already registered.
	if n.Spec.UserID != e.UserID || n.Spec.TenantID != e.TenantID {
		return ErrExists
	}
	return nil
}

func (g *Graph) LookupEmail(ctx context.Context, email string) (*EmailEntry, error) {
	d, err := g.directory(ctx)
	if err != nil {
		return nil, err
	}
	n, err := d.GetEmailIndex(ctx, EmailKey(email))
	if err != nil {
		return nil, mapErr(err)
	}
	return &EmailEntry{TenantID: n.Spec.TenantID, UserID: n.Spec.UserID}, nil
}

func (g *Graph) DeleteEmail(ctx context.Context, email string) error {
	d, err := g.directory(ctx)
	if err != nil {
		return err
	}
	return mapErr(d.DeleteEmailIndex(ctx, EmailKey(email)))
}

// ---- tenants ----

type Institution struct{ ID, Name, Slug, Country, Status string }

func (g *Graph) CreateInstitution(ctx context.Context, in Institution) error {
	d, err := g.directory(ctx)
	if err != nil {
		return err
	}
	_, err = d.AddInstitutions(ctx, &dirv1.Institution{ObjectMeta: meta(in.ID), Spec: dirv1.InstitutionSpec{
		InstitutionID: in.ID, Name: in.Name, Slug: in.Slug, Country: in.Country, Status: in.Status}})
	return mapErr(err)
}

func (g *Graph) ListInstitutions(ctx context.Context) ([]Institution, error) {
	d, err := g.directory(ctx)
	if err != nil {
		return nil, err
	}
	all, err := d.GetAllInstitutions(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	var out []Institution
	for _, n := range all {
		s := n.Spec
		out = append(out, Institution{ID: s.InstitutionID, Name: s.Name, Slug: s.Slug, Country: s.Country, Status: s.Status})
	}
	return out, nil
}

// Tenant returns the handle for one tenant. This is the only entry point to
// tenant data; an unknown tenant is ErrNotFound.
func (g *Graph) Tenant(ctx context.Context, id string) (*Tenant, error) {
	d, err := g.directory(ctx)
	if err != nil {
		return nil, err
	}
	inst, err := d.GetInstitutions(ctx, id)
	if err != nil {
		return nil, mapErr(err)
	}
	return &Tenant{ID: id, inst: inst, roles: g.typed, versionWriteFault: &g.versionWriteFault, courseWrites: &g.courseWrites}, nil
}

func (g *Graph) TenantIDs(ctx context.Context) ([]string, error) {
	items, err := g.c.Directory().ListInstitutions(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, mapErr(err)
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.Spec.InstitutionID)
	}
	return ids, nil
}

type Tenant struct {
	courseWrites      *sync.Mutex
	ID                string
	inst              *nx.DirectoryInstitution
	roles             buildclient.Interface
	versionWriteFault *atomic.Pointer[error]
}

func (t *Tenant) takeVersionWriteFault() error {
	if t.versionWriteFault == nil {
		return nil
	}
	if fault := t.versionWriteFault.Swap(nil); fault != nil {
		return *fault
	}
	return nil
}

func (t *Tenant) Info() Institution {
	s := t.inst.Spec
	return Institution{ID: s.InstitutionID, Name: s.Name, Slug: s.Slug, Country: s.Country, Status: s.Status}
}

// DeleteInstitution removes a tenant node (used to roll back a failed provision).
func (g *Graph) DeleteInstitution(ctx context.Context, id string) error {
	d, err := g.directory(ctx)
	if err != nil {
		return err
	}
	return mapErr(d.DeleteInstitutions(ctx, id))
}

// DefaultAdminID is the fixed name of the configured default platform admin.
const DefaultAdminID = "default-admin"

// EnsureDefaultAdmin creates the configured default platform admin if it does not
// exist. It never overwrites an existing account, so a changed password or a
// changed environment value does not reset a live admin. Returns true if created.
func (g *Graph) EnsureDefaultAdmin(ctx context.Context, email, displayName, pwHash string) (bool, error) {
	return g.EnsureSeededAdmin(ctx, DefaultAdminID, email, displayName, pwHash)
}

// EnsureSeededAdmin is the environment-seeding path; new admins must change their password.
// It never overwrites an existing account. Returns true if created.
func (g *Graph) EnsureSeededAdmin(ctx context.Context, id, email, displayName, pwHash string) (bool, error) {
	if _, err := g.GetPlatformAdmin(ctx, id); err == nil {
		return false, nil
	} else if err != ErrNotFound {
		return false, err
	}
	err := g.CreatePlatformAdmin(ctx, PlatformAdmin{ID: id, Email: email, DisplayName: displayName, Status: "active", PwHash: pwHash, MustChangePassword: true})
	if err == ErrExists {
		return false, nil // another instance created it first
	}
	if err != nil {
		return false, err
	}
	if err := g.PutEmail(ctx, email, EmailEntry{TenantID: PlatformTenant, UserID: id}); err != nil {
		_ = g.DeletePlatformAdmin(ctx, id) // created above, so undoing is safe
		if err == ErrExists {
			return false, fmt.Errorf("admin email %s is already registered to another account", email)
		}
		return false, err
	}
	return true, nil
}
