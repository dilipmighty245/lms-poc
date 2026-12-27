package graph

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	nx "lms-poc/build/nexus-client"
	"sort"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	dirv1 "lms-poc/build/apis/directory.lms.io/v1"
)

// ---- users, roles, bindings ----

type User struct {
	ID, Email, DisplayName, Status, PwHash string
	Failed                                 int
	LockedUntil                            int64
}

func userFrom(s dirv1.UserSpec) User {
	return User{ID: s.UserID, Email: s.Email, DisplayName: s.DisplayName, Status: s.Status, PwHash: s.PwHash,
		Failed: s.Failed, LockedUntil: s.LockedUntil}
}

func (t *Tenant) CreateUser(ctx context.Context, u User) error {
	_, err := t.inst.AddUsers(ctx, &dirv1.User{ObjectMeta: meta(u.ID), Spec: dirv1.UserSpec{
		UserID: u.ID, Email: u.Email, DisplayName: u.DisplayName, Status: u.Status, PwHash: u.PwHash,
		Failed: u.Failed, LockedUntil: u.LockedUntil}})
	return mapErr(err)
}

func (t *Tenant) GetUser(ctx context.Context, id string) (*User, error) {
	n, err := t.inst.GetUsers(ctx, id)
	if err != nil {
		return nil, mapErr(err)
	}
	u := userFrom(n.Spec)
	return &u, nil
}

func (t *Tenant) UpdateUser(ctx context.Context, u User) error {
	n, err := t.inst.GetUsers(ctx, u.ID)
	if err != nil {
		return mapErr(err)
	}
	patch, err := json.Marshal(struct {
		Spec struct {
			DisplayName string `json:"displayName"`
			Status      string `json:"status"`
			PwHash      string `json:"pwHash"`
			Failed      int    `json:"failed"`
			LockedUntil int64  `json:"lockedUntil"`
		} `json:"spec"`
	}{Spec: struct {
		DisplayName string `json:"displayName"`
		Status      string `json:"status"`
		PwHash      string `json:"pwHash"`
		Failed      int    `json:"failed"`
		LockedUntil int64  `json:"lockedUntil"`
	}{u.DisplayName, u.Status, u.PwHash, u.Failed, u.LockedUntil}})
	if err != nil {
		return err
	}
	updateCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err = t.roles.DirectoryLmsV1().Users().Patch(updateCtx, n.GetName(), types.MergePatchType, patch, metav1.PatchOptions{})
	if err != nil {
		return classifyUpdatePatchError(err)
	}
	waitForCachedUpdate(updateCtx, func() bool {
		cached, getErr := t.GetUser(updateCtx, u.ID)
		return getErr == nil && cached.DisplayName == u.DisplayName && cached.Status == u.Status && cached.PwHash == u.PwHash && cached.Failed == u.Failed && cached.LockedUntil == u.LockedUntil
	})
	return nil
}

func (t *Tenant) ListUsers(ctx context.Context) ([]User, error) {
	all, err := t.inst.GetAllUsers(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	var out []User
	for _, n := range all {
		out = append(out, userFrom(n.Spec))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Email < out[j].Email })
	return out, nil
}

type Role struct {
	Name        string
	Permissions []string
	System      bool
}

func (t *Tenant) CreateRole(ctx context.Context, r Role) error {
	_, err := t.inst.AddRoles(ctx, &dirv1.Role{ObjectMeta: meta(r.Name), Spec: dirv1.RoleSpec{
		RoleName: r.Name, Permissions: r.Permissions, System: r.System}})
	return mapErr(err)
}

func (t *Tenant) GetRole(ctx context.Context, name string) (*Role, error) {
	n, err := t.inst.GetRoles(ctx, name)
	if err != nil {
		return nil, mapErr(err)
	}
	return &Role{Name: n.Spec.RoleName, Permissions: nonNil(n.Spec.Permissions), System: n.Spec.System}, nil
}

// EnsurePermission returns a copy of permissions with perm present exactly once.
func EnsurePermission(permissions []string, perm string) ([]string, bool) {
	for _, existing := range permissions {
		if existing == perm {
			return append([]string(nil), permissions...), false
		}
	}
	updated := append(append([]string(nil), permissions...), perm)
	return updated, true
}

// EnsureSystemRolePermission adds a permission to an existing system role without
// removing any permission already stored on that role.
func (t *Tenant) EnsureSystemRolePermission(ctx context.Context, name, perm string) (bool, error) {
	role, err := t.GetRole(ctx, name)
	if err != nil {
		return false, err
	}
	if !role.System {
		return false, fmt.Errorf("role %q is not a system role", name)
	}
	permissions, changed := EnsurePermission(role.Permissions, perm)
	if !changed {
		return false, nil
	}
	role.Permissions = permissions
	if err := t.updateRole(ctx, *role); err != nil {
		return false, err
	}
	return true, nil
}

// SetSystemRolePermissions updates a system role's permissions while preserving metadata.
func (t *Tenant) SetSystemRolePermissions(ctx context.Context, name string, permissions []string) error {
	role, err := t.GetRole(ctx, name)
	if err != nil {
		return err
	}
	if !role.System {
		return fmt.Errorf("role %q is not a system role", name)
	}
	role.Permissions = append([]string(nil), permissions...)
	return t.updateRole(ctx, *role)
}

func (t *Tenant) updateRole(ctx context.Context, role Role) error {
	n, err := t.inst.GetRoles(ctx, role.Name)
	if err != nil {
		return mapErr(err)
	}
	patch, err := json.Marshal(struct {
		Spec struct {
			Permissions []string `json:"permissions"`
		} `json:"spec"`
	}{Spec: struct {
		Permissions []string `json:"permissions"`
	}{Permissions: role.Permissions}})
	if err != nil {
		return err
	}
	updateCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err = t.roles.DirectoryLmsV1().Roles().Patch(updateCtx, n.GetName(), types.MergePatchType, patch, metav1.PatchOptions{})
	if apierrors.IsNotFound(err) {
		return ErrNotFound
	}
	// The role subscription refreshes the generated-client cache from this patch.
	return err
}

func (t *Tenant) ListRoles(ctx context.Context) ([]Role, error) {
	all, err := t.inst.GetAllRoles(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	var out []Role
	for _, n := range all {
		out = append(out, Role{Name: n.Spec.RoleName, Permissions: nonNil(n.Spec.Permissions), System: n.Spec.System})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

type Binding struct{ ID, UserID, Role, ScopeKind, ScopeID string }

func bindingFrom(s dirv1.RoleBindingSpec) Binding {
	return Binding{ID: s.BindingID, UserID: s.UserID, Role: s.RoleName, ScopeKind: s.ScopeKind, ScopeID: s.ScopeID}
}

func (t *Tenant) AddBinding(ctx context.Context, b Binding) error {
	_, err := t.inst.AddRoleBindings(ctx, &dirv1.RoleBinding{ObjectMeta: meta(b.ID), Spec: dirv1.RoleBindingSpec{
		BindingID: b.ID, UserID: b.UserID, RoleName: b.Role, ScopeKind: b.ScopeKind, ScopeID: b.ScopeID}})
	return mapErr(err)
}

func (t *Tenant) GetBinding(ctx context.Context, id string) (*Binding, error) {
	n, err := t.inst.GetRoleBindings(ctx, id)
	if err != nil {
		return nil, mapErr(err)
	}
	b := bindingFrom(n.Spec)
	return &b, nil
}

func (t *Tenant) DeleteBinding(ctx context.Context, id string) error {
	return mapErr(t.inst.DeleteRoleBindings(ctx, id))
}

// Bindings lists bindings; userID "" lists every binding in the tenant.
func (t *Tenant) Bindings(ctx context.Context, userID string) ([]Binding, error) {
	all, err := t.inst.GetAllRoleBindings(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	var out []Binding
	for _, n := range all {
		if userID == "" || n.Spec.UserID == userID {
			out = append(out, bindingFrom(n.Spec))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// ---- courses ----

type Course struct {
	ID, Title, Category, Summary, CreatedBy string
	LatestVersion, PublishedVersion         int
	CreatedAt                               int64
}

func courseFrom(s dirv1.CourseSpec) Course {
	return Course{ID: s.CourseID, Title: s.Title, Category: s.Category, Summary: s.Summary, CreatedBy: s.CreatedBy,
		LatestVersion: s.LatestVersion, PublishedVersion: s.PublishedVersion, CreatedAt: s.CreatedAt}
}

type Lesson struct {
	ID, Title, Kind, Body string
	Order, Minutes        int
}
type Module struct {
	ID, Title string
	Order     int
	Lessons   []Lesson
}

var ErrImmutableVersion = errors.New("published versions are immutable")

type Version struct {
	ContentHash string
	Number      int
	State       string // draft | published | retired
	Outcomes    []string
	PublishedAt int64
	Modules     []Module
}

func vname(n int) string { return "v" + itoa(n) }

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for ; n > 0; n /= 10 {
		s = string(rune('0'+n%10)) + s
	}
	return s
}

// CreateCourse stores the course and its first draft version.
func (t *Tenant) CreateCourse(ctx context.Context, c Course, v Version) error {
	t.courseWrites.Lock()
	defer t.courseWrites.Unlock()
	if _, err := t.inst.GetCourses(ctx, c.ID); err == nil {
		return ErrExists
	} else if mapErr(err) != ErrNotFound {
		return mapErr(err)
	}
	if v.State != "draft" || v.ContentHash != "" || v.PublishedAt != 0 {
		return ErrImmutableVersion
	}
	n, err := t.inst.AddCourses(ctx, &dirv1.Course{ObjectMeta: meta(c.ID), Spec: dirv1.CourseSpec{
		CourseID: c.ID, Title: c.Title, Category: c.Category, Summary: c.Summary, CreatedBy: c.CreatedBy,
		LatestVersion: c.LatestVersion, PublishedVersion: c.PublishedVersion, CreatedAt: c.CreatedAt}})
	if err != nil {
		return classifyCreateCourseError(err)
	}
	if err := t.takeVersionWriteFault(); err != nil {
		return &PartialWriteError{Err: err}
	}
	if err := t.writeVersion(ctx, n, v); err != nil {
		return &PartialWriteError{Err: err}
	}
	return nil
}

func (t *Tenant) writeVersion(ctx context.Context, course interface {
	AddVersions(context.Context, *dirv1.CourseVersion) (*nx.DirectoryCourseVersion, error)
}, v Version) error {
	if v.State != "draft" || v.ContentHash != "" || v.PublishedAt != 0 {
		return ErrImmutableVersion
	}
	vn, err := course.AddVersions(ctx, &dirv1.CourseVersion{ObjectMeta: meta(vname(v.Number)), Spec: dirv1.CourseVersionSpec{
		Number: v.Number, State: v.State, Outcomes: v.Outcomes, PublishedAt: v.PublishedAt}})
	if err != nil {
		return classifyCreateCourseError(err)
	}
	if vn.Spec.State != "draft" || vn.Spec.ContentHash != "" {
		return ErrImmutableVersion
	}
	if err := t.writeModules(ctx, vn, v.Modules); err != nil {
		return &PartialWriteError{Err: err}
	}
	return nil
}

func (t *Tenant) writeModules(ctx context.Context, vn *nx.DirectoryCourseVersion, mods []Module) error {
	for i, m := range mods {
		mn, err := vn.AddModules(ctx, &dirv1.Module{ObjectMeta: meta(m.ID), Spec: dirv1.ModuleSpec{
			ModuleID: m.ID, Order: i + 1, Title: m.Title}})
		if err != nil {
			return mapErr(err)
		}
		for j, l := range m.Lessons {
			if _, err := mn.AddLessons(ctx, &dirv1.Lesson{ObjectMeta: meta(l.ID), Spec: dirv1.LessonSpec{
				LessonID: l.ID, Order: j + 1, Title: l.Title, Kind: l.Kind, Body: l.Body, Minutes: l.Minutes}}); err != nil {
				return mapErr(err)
			}
		}
	}
	return nil
}

func (t *Tenant) GetCourse(ctx context.Context, id string) (*Course, error) {
	n, err := t.inst.GetCourses(ctx, id)
	if err != nil {
		return nil, mapErr(err)
	}
	c := courseFrom(n.Spec)
	return &c, nil
}

func (t *Tenant) ListCourses(ctx context.Context) ([]Course, error) {
	all, err := t.inst.GetAllCourses(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	var out []Course
	for _, n := range all {
		out = append(out, courseFrom(n.Spec))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Title < out[j].Title })
	return out, nil
}

func (t *Tenant) GetVersion(ctx context.Context, courseID string, number int) (*Version, error) {
	cn, err := t.inst.GetCourses(ctx, courseID)
	if err != nil {
		return nil, mapErr(err)
	}
	vn, err := cn.GetVersions(ctx, vname(number))
	if err != nil {
		return nil, mapErr(err)
	}
	v := &Version{ContentHash: vn.Spec.ContentHash, Number: vn.Spec.Number, State: vn.Spec.State, Outcomes: nonNil(vn.Spec.Outcomes), PublishedAt: vn.Spec.PublishedAt}
	mods, err := vn.GetAllModules(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	for _, mn := range mods {
		m := Module{ID: mn.Spec.ModuleID, Title: mn.Spec.Title, Order: mn.Spec.Order}
		ls, err := mn.GetAllLessons(ctx)
		if err != nil {
			return nil, mapErr(err)
		}
		for _, ln := range ls {
			s := ln.Spec
			m.Lessons = append(m.Lessons, Lesson{ID: s.LessonID, Title: s.Title, Kind: s.Kind, Body: s.Body, Minutes: s.Minutes, Order: s.Order})
		}
		sort.Slice(m.Lessons, func(i, j int) bool { return m.Lessons[i].Order < m.Lessons[j].Order })
		v.Modules = append(v.Modules, m)
	}
	sort.Slice(v.Modules, func(i, j int) bool { return v.Modules[i].Order < v.Modules[j].Order })
	return v, nil
}

// ReplaceDraft rewrites the modules and outcomes of an existing draft version.
// Published and retired versions are rejected at the persistence boundary.
func (t *Tenant) ReplaceDraft(ctx context.Context, courseID string, number int, c Course, outcomes []string, mods []Module) error {
	t.courseWrites.Lock()
	defer t.courseWrites.Unlock()
	cn, err := t.inst.GetCourses(ctx, courseID)
	if err != nil {
		return mapErr(err)
	}
	vn, err := cn.GetVersions(ctx, vname(number))
	if err != nil {
		return mapErr(err)
	}
	if vn.Spec.State != "draft" {
		return ErrImmutableVersion
	}
	existing, err := vn.GetAllModules(ctx)
	if err != nil {
		return mapErr(err)
	}
	wrote := false
	for _, mn := range existing {
		if err := vn.DeleteModules(ctx, mn.DisplayName()); err != nil {
			if wrote {
				return &PartialWriteError{Err: mapErr(err)}
			}
			return classifyCreateCourseError(err)
		}
		wrote = true
	}
	if err := t.patchVersion(ctx, cn, vn, map[string]any{"outcomes": nonNil(outcomes)}); err != nil {
		if wrote {
			return &PartialWriteError{Err: mapErr(err)}
		}
		return classifyCreateCourseError(err)
	}
	wrote = true
	if err := t.takeVersionWriteFault(); err != nil {
		return &PartialWriteError{Err: err}
	}
	if err := t.patchCourse(ctx, cn, map[string]any{"title": c.Title, "category": c.Category, "summary": c.Summary}); err != nil {
		return &PartialWriteError{Err: mapErr(err)}
	}
	if err := t.writeModules(ctx, vn, mods); err != nil {
		return &PartialWriteError{Err: err}
	}
	return nil
}

// AddDraftVersion creates a successor draft (published versions are immutable).
func (t *Tenant) AddDraftVersion(ctx context.Context, courseID string, v Version) error {
	t.courseWrites.Lock()
	defer t.courseWrites.Unlock()
	cn, err := t.inst.GetCourses(ctx, courseID)
	if err != nil {
		return mapErr(err)
	}
	if v.Number != cn.Spec.LatestVersion+1 {
		return ErrExists
	}
	if err := t.writeVersion(ctx, cn, v); err != nil {
		return err
	}
	if err := t.takeVersionWriteFault(); err != nil {
		return &PartialWriteError{Err: err}
	}
	if err := t.patchCourse(ctx, cn, map[string]any{"latestVersion": v.Number}); err != nil {
		return &PartialWriteError{Err: mapErr(err)}
	}
	return nil
}

// Publish marks the version published and makes it the course's live version.
func (t *Tenant) Publish(ctx context.Context, courseID string, number int, at int64) error {
	t.courseWrites.Lock()
	defer t.courseWrites.Unlock()
	cn, err := t.inst.GetCourses(ctx, courseID)
	if err != nil {
		return mapErr(err)
	}
	vn, err := cn.GetVersions(ctx, vname(number))
	if err != nil {
		return mapErr(err)
	}
	if vn.Spec.State != "draft" {
		return ErrImmutableVersion
	}
	v, err := t.GetVersion(ctx, courseID, number)
	if err != nil {
		return err
	}
	hash := versionContentHash(v)
	if err := t.patchVersion(ctx, cn, vn, map[string]any{"state": "published", "publishedAt": at, "contentHash": hash}); err != nil {
		return classifyCreateCourseError(err)
	}
	if err := t.takeVersionWriteFault(); err != nil {
		return &PartialWriteError{Err: err}
	}
	if prev := cn.Spec.PublishedVersion; prev != 0 && prev != number {
		if pn, err := cn.GetVersions(ctx, vname(prev)); err == nil {
			_ = t.patchVersion(ctx, cn, pn, map[string]any{"state": "retired"}) // best effort: enrolments pin the number, not the state
		}
	}
	if err := t.patchCourse(ctx, cn, map[string]any{"publishedVersion": number}); err != nil {
		return &PartialWriteError{Err: mapErr(err)}
	}
	return nil
}

// ---- enrolments and progress ----

type Enrolment struct {
	ID, UserID, CourseID, Status string
	Version                      int
	EnrolledAt, LastActivity     int64
}

func enrolmentFrom(s dirv1.EnrolmentSpec) Enrolment {
	return Enrolment{ID: s.EnrolmentID, UserID: s.UserID, CourseID: s.CourseID, Status: s.Status,
		Version: s.Version, EnrolledAt: s.EnrolledAt, LastActivity: s.LastActivity}
}

// CreateEnrolment returns ErrExists if the enrolment id is already taken. The
// generated Add* is idempotent, so existence is checked first; a concurrent
// duplicate resolves to the same deterministic node, which is the desired result.
func (t *Tenant) CreateEnrolment(ctx context.Context, e Enrolment) error {
	if _, err := t.inst.GetEnrolments(ctx, e.ID); err == nil {
		return ErrExists
	}
	_, err := t.inst.AddEnrolments(ctx, &dirv1.Enrolment{ObjectMeta: meta(e.ID), Spec: dirv1.EnrolmentSpec{
		EnrolmentID: e.ID, UserID: e.UserID, CourseID: e.CourseID, Version: e.Version, Status: e.Status,
		EnrolledAt: e.EnrolledAt, LastActivity: e.LastActivity}})
	return mapErr(err)
}

func (t *Tenant) GetEnrolment(ctx context.Context, id string) (*Enrolment, error) {
	n, err := t.inst.GetEnrolments(ctx, id)
	if err != nil {
		return nil, mapErr(err)
	}
	e := enrolmentFrom(n.Spec)
	return &e, nil
}

// Enrolments lists enrolments; userID "" lists all in the tenant.
func (t *Tenant) Enrolments(ctx context.Context, userID string) ([]Enrolment, error) {
	all, err := t.inst.GetAllEnrolments(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	var out []Enrolment
	for _, n := range all {
		if userID == "" || n.Spec.UserID == userID {
			out = append(out, enrolmentFrom(n.Spec))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].EnrolledAt > out[j].EnrolledAt })
	return out, nil
}

// Completions returns lessonID -> completedAt for an enrolment.
func (t *Tenant) Completions(ctx context.Context, enrolmentID string) (map[string]int64, error) {
	en, err := t.inst.GetEnrolments(ctx, enrolmentID)
	if err != nil {
		return nil, mapErr(err)
	}
	all, err := en.GetAllCompletions(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make(map[string]int64, len(all))
	for _, n := range all {
		out[n.Spec.LessonID] = n.Spec.CompletedAt
	}
	return out, nil
}

// Complete records a lesson completion. Idempotent.
func (t *Tenant) Complete(ctx context.Context, enrolmentID, lessonID string, at int64) error {
	en, err := t.inst.GetEnrolments(ctx, enrolmentID)
	if err != nil {
		return mapErr(err)
	}
	if _, err := en.GetCompletions(ctx, lessonID); err == nil {
		return nil
	}
	created := false
	if _, err := en.AddCompletions(ctx, &dirv1.LessonCompletion{ObjectMeta: meta(lessonID),
		Spec: dirv1.LessonCompletionSpec{LessonID: lessonID, CompletedAt: at}}); err != nil && mapErr(err) != ErrExists {
		return classifyCreateCourseError(err)
	} else if err == nil {
		created = true
	}
	if created {
		if err := t.takeVersionWriteFault(); err != nil {
			return &PartialWriteError{Err: err}
		}
	}
	if err := t.patchEnrolmentActivity(ctx, en, at); err != nil {
		if created {
			return &PartialWriteError{Err: err}
		}
		return err
	}
	return nil
}

// patchEnrolmentActivity leaves the enrolment and its completion children intact
// on failure. The version precondition rejects stale writes without deleting or
// replacing the object; only the activity timestamp is changed.
func (t *Tenant) patchEnrolmentActivity(ctx context.Context, en *nx.DirectoryEnrolment, at int64) error {
	patch, err := json.Marshal(map[string]any{
		"metadata": map[string]string{"resourceVersion": en.GetResourceVersion()},
		"spec":     map[string]int64{"lastActivity": at},
	})
	if err != nil {
		return err
	}
	updateCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	updated, err := t.roles.DirectoryLmsV1().Enrolments().Patch(updateCtx, en.GetName(), types.MergePatchType, patch, metav1.PatchOptions{})
	if err != nil {
		return classifyUpdatePatchError(err)
	}
	waitForCachedUpdate(updateCtx, func() bool {
		cached, err := t.inst.GetEnrolments(updateCtx, en.Spec.EnrolmentID)
		return err == nil && cached.GetResourceVersion() == updated.ResourceVersion
	})
	return nil
}

// nonNil keeps empty lists as [] in API responses: Nexus omits empty fields, and
// a nil slice would serialise as null.
func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
