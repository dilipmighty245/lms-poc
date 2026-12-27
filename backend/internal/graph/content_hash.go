package graph

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	nx "lms-poc/build/nexus-client"
)

// versionContentHash uses a versioned, fixed-field JSON encoding with ordered
// arrays, explicit empty arrays and UTF-8 strings (encoding/json escaping).
// Identity is part of the content; publication and course metadata are not.
func versionContentHash(v *Version) string {
	type lesson struct {
		ID      string `json:"id"`
		Title   string `json:"title"`
		Kind    string `json:"kind"`
		Minutes int    `json:"minutes"`
		Body    string `json:"body"`
	}
	type module struct {
		ID      string   `json:"id"`
		Title   string   `json:"title"`
		Lessons []lesson `json:"lessons"`
	}
	tree := struct {
		Encoding int      `json:"encoding"`
		Outcomes []string `json:"outcomes"`
		Modules  []module `json:"modules"`
	}{1, nonNil(v.Outcomes), []module{}}
	for _, m := range v.Modules {
		cm := module{m.ID, m.Title, []lesson{}}
		for _, l := range m.Lessons {
			cm.Lessons = append(cm.Lessons, lesson{l.ID, l.Title, l.Kind, l.Minutes, l.Body})
		}
		tree.Modules = append(tree.Modules, cm)
	}
	b, _ := json.Marshal(tree) // Only strings, integers and slices: cannot fail.
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Merge patches preserve the object on failure. The resourceVersion precondition
// rejects stale writes; successful patches wait for the Nexus cache to catch up.
func (t *Tenant) patchCourse(ctx context.Context, cn *nx.DirectoryCourse, spec map[string]any) error {
	b, err := json.Marshal(map[string]any{"metadata": map[string]string{"resourceVersion": cn.GetResourceVersion()}, "spec": spec})
	if err != nil {
		return err
	}
	updateCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	updated, err := t.roles.DirectoryLmsV1().Courses().Patch(updateCtx, cn.GetName(), types.MergePatchType, b, metav1.PatchOptions{})
	if err != nil {
		return classifyUpdatePatchError(err)
	}
	waitForCachedUpdate(updateCtx, func() bool {
		cached, e := t.inst.GetCourses(updateCtx, cn.Spec.CourseID)
		return e == nil && cached.GetResourceVersion() == updated.ResourceVersion
	})
	return nil
}

func (t *Tenant) patchVersion(ctx context.Context, cn *nx.DirectoryCourse, vn *nx.DirectoryCourseVersion, spec map[string]any) error {
	b, err := json.Marshal(map[string]any{"metadata": map[string]string{"resourceVersion": vn.GetResourceVersion()}, "spec": spec})
	if err != nil {
		return err
	}
	updateCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	updated, err := t.roles.DirectoryLmsV1().CourseVersions().Patch(updateCtx, vn.GetName(), types.MergePatchType, b, metav1.PatchOptions{})
	if err != nil {
		return classifyUpdatePatchError(err)
	}
	waitForCachedUpdate(updateCtx, func() bool {
		cached, e := cn.GetVersions(updateCtx, vname(vn.Spec.Number))
		return e == nil && cached.GetResourceVersion() == updated.ResourceVersion
	})
	return nil
}
