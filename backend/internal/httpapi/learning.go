package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"lms-poc/internal/authz"
	"lms-poc/internal/graph"
)

type lessonIn struct {
	Title   string `json:"title"`
	Kind    string `json:"kind"`
	Body    string `json:"body"`
	Minutes int    `json:"minutes"`
}
type moduleIn struct {
	Title   string     `json:"title"`
	Lessons []lessonIn `json:"lessons"`
}
type courseIn struct {
	Title    string     `json:"title"`
	Category string     `json:"category"`
	Summary  string     `json:"summary"`
	Outcomes []string   `json:"outcomes"`
	Modules  []moduleIn `json:"modules"`
}

// validate checks authoring input and returns graph modules with fresh IDs.
func (in *courseIn) validate() ([]graph.Module, string) {
	in.Title, in.Category, in.Summary = strings.TrimSpace(in.Title), strings.TrimSpace(in.Category), strings.TrimSpace(in.Summary)
	if in.Title == "" || len(in.Title) > 200 || len(in.Summary) > 2000 || len(in.Category) > 80 {
		return nil, "title is required; title, category and summary must be within length limits"
	}
	if len(in.Modules) > 50 {
		return nil, "too many modules"
	}
	var mods []graph.Module
	for _, m := range in.Modules {
		if strings.TrimSpace(m.Title) == "" || len(m.Lessons) > 100 {
			return nil, "every module needs a title"
		}
		gm := graph.Module{ID: graph.NewID("m"), Title: strings.TrimSpace(m.Title)}
		for _, l := range m.Lessons {
			if strings.TrimSpace(l.Title) == "" || len(l.Body) > 100000 || l.Minutes < 0 || l.Minutes > 1000 {
				return nil, "every lesson needs a title; minutes must be 0-1000"
			}
			switch l.Kind {
			case "text":
			case "link":
				u, err := url.Parse(l.Body)
				if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
					return nil, "link lessons need an http(s) URL in body"
				}
			default:
				return nil, "lesson kind must be text or link"
			}
			gm.Lessons = append(gm.Lessons, graph.Lesson{ID: graph.NewID("l"), Title: strings.TrimSpace(l.Title), Kind: l.Kind, Body: l.Body, Minutes: l.Minutes})
		}
		mods = append(mods, gm)
	}
	return mods, ""
}

type courseResp struct {
	ID               string `json:"id"`
	Title            string `json:"title"`
	Category         string `json:"category"`
	Summary          string `json:"summary"`
	PublishedVersion int    `json:"publishedVersion"`
	LatestVersion    int    `json:"latestVersion"`
	Modules          int    `json:"modules"`
	Lessons          int    `json:"lessons"`
	Minutes          int    `json:"minutes"`
}

func counts(v *graph.Version) (mods, lessons, minutes int) {
	if v == nil {
		return
	}
	mods = len(v.Modules)
	for _, m := range v.Modules {
		lessons += len(m.Lessons)
		for _, l := range m.Lessons {
			minutes += l.Minutes
		}
	}
	return
}

func (s *Server) courseResp(c *Call, k graph.Course, staff bool) courseResp {
	n := k.PublishedVersion
	if staff && k.LatestVersion > n {
		n = k.LatestVersion
	}
	var v *graph.Version
	if n > 0 {
		v, _ = c.T.GetVersion(c.R.Context(), k.ID, n)
	}
	m, l, min := counts(v)
	return courseResp{k.ID, k.Title, k.Category, k.Summary, k.PublishedVersion, k.LatestVersion, m, l, min}
}

// canSeeDrafts: staff with course:edit on this course see unpublished work.
func (c *Call) canEdit(courseID string) bool {
	return authz.Allow(c.P, authz.CourseEdit, authz.Resource{Scopes: map[string]string{authz.ScopeCourse: courseID}})
}

func (s *Server) listCourses(c *Call) {
	if !c.requireTenant() {
		return
	}
	all, err := c.T.ListCourses(c.R.Context())
	if err != nil {
		c.Internal(err)
		return
	}
	q := strings.ToLower(strings.TrimSpace(c.R.URL.Query().Get("q")))
	cat := c.R.URL.Query().Get("category")
	out := []courseResp{}
	cats := map[string]bool{}
	for _, k := range all {
		res := authz.Resource{Scopes: map[string]string{authz.ScopeCourse: k.ID}}
		if !authz.Allow(c.P, authz.CourseRead, res) {
			continue
		}
		staff := c.canEdit(k.ID)
		if k.PublishedVersion == 0 && !staff {
			continue // learners see published courses only
		}
		if k.Category != "" {
			cats[k.Category] = true
		}
		if cat != "" && k.Category != cat {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(k.Title+" "+k.Summary+" "+k.Category), q) {
			continue
		}
		out = append(out, s.courseResp(c, k, staff))
	}
	cl := []string{}
	for k := range cats {
		cl = append(cl, k)
	}
	sort.Strings(cl)
	c.JSON(http.StatusOK, map[string]any{"courses": out, "categories": cl})
}

type lessonOut struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Kind    string `json:"kind"`
	Minutes int    `json:"minutes"`
	Done    *bool  `json:"done,omitempty"`
}
type moduleOut struct {
	ID      string      `json:"id"`
	Title   string      `json:"title"`
	Lessons []lessonOut `json:"lessons"`
}

func syllabus(v *graph.Version, done map[string]int64) []moduleOut {
	out := []moduleOut{}
	for _, m := range v.Modules {
		mo := moduleOut{ID: m.ID, Title: m.Title, Lessons: []lessonOut{}}
		for _, l := range m.Lessons {
			lo := lessonOut{ID: l.ID, Title: l.Title, Kind: l.Kind, Minutes: l.Minutes}
			if done != nil {
				_, d := done[l.ID]
				lo.Done = &d
			}
			mo.Lessons = append(mo.Lessons, lo)
		}
		out = append(out, mo)
	}
	return out
}

func (s *Server) getCourse(c *Call) {
	if !c.requireTenant() {
		return
	}
	ctx := c.R.Context()
	id := c.R.PathValue("id")
	k, err := c.T.GetCourse(ctx, id)
	if err != nil {
		c.NotFoundOr(err)
		return
	}
	res := authz.Resource{Scopes: map[string]string{authz.ScopeCourse: id}}
	staff := c.canEdit(id)
	if !c.Allow(authz.CourseRead, res) || (k.PublishedVersion == 0 && !staff) {
		c.Fail(http.StatusNotFound, "not found")
		return
	}
	n := k.PublishedVersion
	if n == 0 {
		n = k.LatestVersion
	}
	v, err := c.T.GetVersion(ctx, id, n)
	if err != nil {
		c.Internal(err)
		return
	}
	resp := map[string]any{"course": s.courseResp(c, *k, staff), "outcomes": v.Outcomes, "modules": syllabus(v, nil), "version": n, "state": v.State}
	if v.ContentHash != "" {
		resp["contentHash"] = v.ContentHash
	}
	// Include the caller's enrolment, if any, so the UI can offer enrol vs resume.
	if en, err := c.T.Enrolments(ctx, c.P.UserID); err == nil {
		for _, e := range en {
			if e.CourseID == id {
				resp["enrolmentId"] = e.ID
			}
		}
	}
	c.JSON(http.StatusOK, resp)
}

func (s *Server) createCourse(c *Call) {
	if !c.requireTenant() || !c.Allow(authz.CourseCreate, authz.Resource{}) {
		c.AuditDenied("permission_denied")
		c.Fail(http.StatusForbidden, "forbidden")
		return
	}
	var in courseIn
	if !c.Decode(&in) {
		return
	}
	mods, msg := in.validate()
	if msg != "" {
		c.Fail(http.StatusBadRequest, msg)
		return
	}
	id := graph.NewID("c")
	if !c.BeginAudit("course", id) {
		return
	}
	err := c.T.CreateCourse(c.R.Context(), graph.Course{ID: id, Title: in.Title, Category: in.Category, Summary: in.Summary,
		CreatedBy: c.P.UserID, LatestVersion: 1, CreatedAt: time.Now().Unix()},
		graph.Version{Number: 1, State: "draft", Outcomes: in.Outcomes, Modules: mods})
	if err != nil {
		var partial *graph.PartialWriteError
		var ambiguous *graph.AmbiguousWriteError
		if errors.As(err, &partial) {
			c.Partial()
		} else if errors.As(err, &ambiguous) {
			c.Unknown()
		} else {
			c.Failed("internal_error")
		}
		c.Internal(err)
		return
	}
	c.SetAuditObject("course", id)
	c.Succeeded()
	c.JSON(http.StatusCreated, map[string]any{"id": id, "version": 1})
}

func (s *Server) getDraft(c *Call) {
	if !c.requireTenant() {
		return
	}
	ctx := c.R.Context()
	id := c.R.PathValue("id")
	k, err := c.T.GetCourse(ctx, id)
	if err != nil {
		c.NotFoundOr(err)
		return
	}
	if !c.Allow(authz.CourseEdit, authz.Resource{Scopes: map[string]string{authz.ScopeCourse: id}}) {
		c.AuditDenied("permission_denied")
		c.Fail(http.StatusNotFound, "not found")
		return
	}
	v, err := c.T.GetVersion(ctx, id, k.LatestVersion)
	if err != nil {
		c.Internal(err)
		return
	}
	mods := []map[string]any{}
	for _, m := range v.Modules {
		ls := []lessonIn{}
		for _, l := range m.Lessons {
			ls = append(ls, lessonIn{l.Title, l.Kind, l.Body, l.Minutes})
		}
		mods = append(mods, map[string]any{"title": m.Title, "lessons": ls})
	}
	c.JSON(http.StatusOK, map[string]any{"title": k.Title, "category": k.Category, "summary": k.Summary,
		"outcomes": v.Outcomes, "modules": mods, "version": v.Number, "state": v.State})
}

// saveDraft updates the latest draft, or starts a successor draft if the latest
// version is published (published versions are immutable).
func (s *Server) saveDraft(c *Call) {
	if !c.requireTenant() {
		return
	}
	ctx := c.R.Context()
	id := c.R.PathValue("id")
	k, err := c.T.GetCourse(ctx, id)
	if err != nil {
		c.NotFoundOr(err)
		return
	}
	if !c.Allow(authz.CourseEdit, authz.Resource{Scopes: map[string]string{authz.ScopeCourse: id}}) {
		c.AuditDenied("permission_denied")
		c.Fail(http.StatusForbidden, "forbidden")
		return
	}
	var in courseIn
	if !c.Decode(&in) {
		return
	}
	mods, msg := in.validate()
	if msg != "" {
		c.Fail(http.StatusBadRequest, msg)
		return
	}
	if !c.BeginAudit("course", id) {
		return
	}
	latest, err := c.T.GetVersion(ctx, id, k.LatestVersion)
	if err != nil {
		c.Failed("internal_error")
		c.Internal(err)
		return
	}
	number := latest.Number
	if latest.State == "draft" {
		err = c.T.ReplaceDraft(ctx, id, number, graph.Course{Title: in.Title, Category: in.Category, Summary: in.Summary}, in.Outcomes, mods)
	} else {
		number++
		err = c.T.AddDraftVersion(ctx, id, graph.Version{Number: number, State: "draft", Outcomes: in.Outcomes, Modules: mods})
	}
	if err != nil {
		reportWriteError(c, err)
		c.Internal(err)
		return
	}
	c.SetAuditObject("course", id)
	c.Succeeded()
	c.JSON(http.StatusOK, map[string]any{"id": id, "version": number})
}

func (s *Server) publish(c *Call) {
	if !c.requireTenant() {
		return
	}
	ctx := c.R.Context()
	id := c.R.PathValue("id")
	k, err := c.T.GetCourse(ctx, id)
	if err != nil {
		c.NotFoundOr(err)
		return
	}
	if !c.Allow(authz.CoursePublish, authz.Resource{Scopes: map[string]string{authz.ScopeCourse: id}}) {
		c.AuditDenied("permission_denied")
		c.Fail(http.StatusNotFound, "not found")
		return
	}
	v, err := c.T.GetVersion(ctx, id, k.LatestVersion)
	if err != nil {
		c.Internal(err)
		return
	}
	if v.State != "draft" {
		c.Fail(http.StatusConflict, "latest version is already published")
		return
	}
	if _, lessons, _ := counts(v); lessons == 0 {
		c.Fail(http.StatusUnprocessableEntity, "add at least one lesson before publishing")
		return
	}
	if !c.BeginAudit("course", id) {
		return
	}
	if err := c.T.Publish(ctx, id, v.Number, time.Now().Unix()); err != nil {
		reportWriteError(c, err)
		c.Internal(err)
		return
	}
	c.SetAuditObject("course", id)
	c.Succeeded()
	c.JSON(http.StatusOK, map[string]any{"id": id, "version": v.Number})
}

// ---- enrolment and progress ----

type enrolmentResp struct {
	ID           string `json:"id"`
	CourseID     string `json:"courseId"`
	Title        string `json:"title"`
	Category     string `json:"category"`
	Version      int    `json:"version"`
	Status       string `json:"status"`
	Total        int    `json:"totalLessons"`
	Done         int    `json:"completedLessons"`
	Progress     int    `json:"progress"`
	EnrolledAt   int64  `json:"enrolledAt"`
	LastActivity int64  `json:"lastActivity"`
	NextLesson   string `json:"nextLessonId,omitempty"`
	NextTitle    string `json:"nextLessonTitle,omitempty"`
}

// derive computes progress on read from the pinned version; nothing is stored.
func (s *Server) derive(c *Call, e graph.Enrolment) (*enrolmentResp, *graph.Version, map[string]int64, error) {
	ctx := c.R.Context()
	k, err := c.T.GetCourse(ctx, e.CourseID)
	if err != nil {
		return nil, nil, nil, err
	}
	v, err := c.T.GetVersion(ctx, e.CourseID, e.Version)
	if err != nil {
		return nil, nil, nil, err
	}
	done, err := c.T.Completions(ctx, e.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	r := &enrolmentResp{ID: e.ID, CourseID: e.CourseID, Title: k.Title, Category: k.Category, Version: e.Version,
		EnrolledAt: e.EnrolledAt, LastActivity: e.LastActivity}
	for _, m := range v.Modules {
		for _, l := range m.Lessons {
			r.Total++
			if _, ok := done[l.ID]; ok {
				r.Done++
			} else if r.NextLesson == "" {
				r.NextLesson, r.NextTitle = l.ID, l.Title
			}
		}
	}
	if r.Total > 0 {
		r.Progress = r.Done * 100 / r.Total
	}
	r.Status = "active"
	if r.Total > 0 && r.Done == r.Total {
		r.Status = "completed"
	}
	return r, v, done, nil
}

func enrolmentID(userID, courseID string) string {
	h := sha256.Sum256([]byte(userID + "|" + courseID))
	return "e_" + hex.EncodeToString(h[:10])
}

func (s *Server) enrol(c *Call) {
	if !c.requireTenant() {
		return
	}
	ctx := c.R.Context()
	cid := c.R.PathValue("id")
	k, err := c.T.GetCourse(ctx, cid)
	if err != nil || k.PublishedVersion == 0 {
		c.Fail(http.StatusNotFound, "not found")
		return
	}
	res := authz.Resource{OwnerID: c.P.UserID, Scopes: map[string]string{authz.ScopeCourse: cid}}
	if !c.Allow(authz.CourseRead, res) || !c.Allow(authz.EnrolmentCreate, res) {
		c.AuditDenied("permission_denied")
		c.Fail(http.StatusForbidden, "forbidden")
		return
	}
	// Deterministic id makes this idempotent per user and course, and atomic.
	id := enrolmentID(c.P.UserID, cid)
	if !c.BeginAudit("enrolment", id) {
		return
	}
	now := time.Now().Unix()
	err = c.T.CreateEnrolment(ctx, graph.Enrolment{ID: id, UserID: c.P.UserID, CourseID: cid, Version: k.PublishedVersion,
		Status: "active", EnrolledAt: now, LastActivity: now})
	created := err == nil
	if err != nil && err != graph.ErrExists {
		reportWriteError(c, err)
		c.Internal(err)
		return
	}
	if created {
		c.SetAuditObject("enrolment", id)
		c.Succeeded()
	} else {
		c.NoOp()
	}
	code := http.StatusOK
	if created {
		code = http.StatusCreated
	}
	c.JSON(code, map[string]string{"id": id})
}

// loadEnrolment fetches an enrolment and checks the permission against its owner
// and course; any failure is a 404 so other users' enrolment ids are not revealed.
func (s *Server) loadEnrolment(c *Call, perm string) (*graph.Enrolment, bool) {
	if !c.requireTenant() {
		return nil, false
	}
	e, err := c.T.GetEnrolment(c.R.Context(), c.R.PathValue("id"))
	if err != nil {
		if err == graph.ErrNotFound {
			c.Fail(http.StatusNotFound, "not found")
		} else {
			c.Internal(err)
		}
		return nil, false
	}
	if !c.Allow(perm, authz.Resource{OwnerID: e.UserID, Scopes: map[string]string{authz.ScopeCourse: e.CourseID}}) {
		c.AuditDenied("permission_denied")
		c.Fail(http.StatusNotFound, "not found")
		return nil, false
	}
	return e, true
}

func (s *Server) outline(c *Call) {
	e, ok := s.loadEnrolment(c, authz.EnrolmentRead)
	if !ok {
		return
	}
	if e.UserID != c.P.UserID && !c.BeginAudit("enrolment", e.ID) {
		return
	}
	r, v, done, err := s.derive(c, *e)
	if err != nil {
		if e.UserID != c.P.UserID {
			c.Failed("internal_error")
		}
		c.Internal(err)
		return
	}
	if e.UserID != c.P.UserID {
		c.Succeeded()
	}
	resp := map[string]any{"enrolment": r, "modules": syllabus(v, done)}
	if v.ContentHash != "" {
		resp["contentHash"] = v.ContentHash
	}
	c.JSON(http.StatusOK, resp)
}

func (s *Server) lesson(c *Call) {
	e, ok := s.loadEnrolment(c, authz.LessonRead)
	if !ok {
		return
	}
	lid := c.R.PathValue("lesson")
	v, err := c.T.GetVersion(c.R.Context(), e.CourseID, e.Version)
	if err != nil {
		if e.UserID != c.P.UserID {
			c.Failed("internal_error")
		}
		c.Internal(err)
		return
	}
	done, err := c.T.Completions(c.R.Context(), e.ID)
	if err != nil {
		if e.UserID != c.P.UserID {
			c.Failed("internal_error")
		}
		c.Internal(err)
		return
	}
	for _, m := range v.Modules {
		for i, l := range m.Lessons {
			if l.ID != lid {
				continue
			}
			if e.UserID != c.P.UserID && !c.BeginAudit("lesson", l.ID) {
				return
			}
			_, d := done[l.ID]
			resp := map[string]any{"id": l.ID, "title": l.Title, "kind": l.Kind, "body": l.Body, "minutes": l.Minutes,
				"module": m.Title, "done": d}
			if i+1 < len(m.Lessons) {
				resp["nextLessonId"] = m.Lessons[i+1].ID
			}
			if e.UserID != c.P.UserID {
				c.Succeeded()
			}
			c.JSON(http.StatusOK, resp)
			return
		}
	}
	c.Fail(http.StatusNotFound, "not found")
}

func (s *Server) complete(c *Call) {
	e, ok := s.loadEnrolment(c, authz.ProgressWrite)
	if !ok {
		return
	}
	ctx := c.R.Context()
	lid := c.R.PathValue("lesson")
	v, err := c.T.GetVersion(ctx, e.CourseID, e.Version)
	if err != nil {
		c.Internal(err)
		return
	}
	found := false
	for _, m := range v.Modules {
		for _, l := range m.Lessons {
			found = found || l.ID == lid
		}
	}
	if !found {
		c.Fail(http.StatusNotFound, "not found")
		return
	}
	done, err := c.T.Completions(ctx, e.ID)
	if err != nil {
		c.Internal(err)
		return
	}
	if !c.BeginAudit("lesson", lid) {
		return
	}
	if _, alreadyDone := done[lid]; alreadyDone {
		c.NoOp()
	} else {
		if err := c.T.Complete(ctx, e.ID, lid, time.Now().Unix()); err != nil {
			reportWriteError(c, err)
			c.Internal(err)
			return
		}
		c.Succeeded()
	}
	c.SetAuditObject("lesson", lid)
	e2, err := c.T.GetEnrolment(ctx, e.ID)
	if err != nil {
		c.Internal(err)
		return
	}
	r, _, _, err := s.derive(c, *e2)
	if err != nil {
		c.Internal(err)
		return
	}
	c.JSON(http.StatusOK, r)
}

func (s *Server) myEnrolments(c *Call) {
	if !c.requireTenant() {
		return
	}
	list, err := c.T.Enrolments(c.R.Context(), c.P.UserID)
	if err != nil {
		c.Internal(err)
		return
	}
	out := []*enrolmentResp{}
	for _, e := range list {
		if !c.Allow(authz.EnrolmentRead, authz.Resource{OwnerID: e.UserID, Scopes: map[string]string{authz.ScopeCourse: e.CourseID}}) {
			continue
		}
		r, _, _, err := s.derive(c, e)
		if err != nil {
			c.Internal(err)
			return
		}
		out = append(out, r)
	}
	c.JSON(http.StatusOK, out)
}

// dashboard aggregates real records only; platform principals have none.
func (s *Server) dashboard(c *Call) {
	if !c.requireTenant() {
		return
	}
	list, err := c.T.Enrolments(c.R.Context(), c.P.UserID)
	if err != nil {
		c.Internal(err)
		return
	}
	var items []*enrolmentResp
	active, completed, sum := 0, 0, 0
	for _, e := range list {
		r, _, _, err := s.derive(c, e)
		if err != nil {
			c.Internal(err)
			return
		}
		items = append(items, r)
		if r.Status == "completed" {
			completed++
		} else {
			active++
			sum += r.Progress
		}
	}
	avg := 0
	if active > 0 {
		avg = sum / active
	}
	sort.Slice(items, func(i, j int) bool { return items[i].LastActivity > items[j].LastActivity })
	cont := []*enrolmentResp{}
	for _, r := range items {
		if r.Status == "active" && len(cont) < 3 {
			cont = append(cont, r)
		}
	}
	c.JSON(http.StatusOK, map[string]any{"activeCourses": active, "completedCourses": completed,
		"averageProgress": avg, "continueLearning": cont})
}
