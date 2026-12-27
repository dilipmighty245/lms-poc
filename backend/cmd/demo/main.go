// Command demo provisions a local tenant, users and courses by calling the
// public HTTP API, exactly as a real operator would. It is a setup tool, not
// application code: nothing here is imported by the service.
package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
)

var base = env("LMS_URL", "http://127.0.0.1:8090")

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

type client struct{ token string }

func (c *client) do(method, path string, in, out any) (int, error) {
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, base+path, body)
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("%s %s: %d %s", method, path, resp.StatusCode, strings.TrimSpace(string(data)))
	}
	if out != nil {
		return resp.StatusCode, json.Unmarshal(data, out)
	}
	return resp.StatusCode, nil
}

func login(email, pw string) *client {
	var s struct{ AccessToken string }
	c := &client{}
	must(c.do("POST", "/api/auth/login", map[string]string{"email": email, "password": pw}, &s))
	c.token = s.AccessToken
	return c
}

func must(_ int, err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func randPW() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func main() {
	pw := os.Getenv("LMS_DEMO_PASSWORD")
	if pw == "" {
		pw = randPW()
		fmt.Println("generated password for all demo accounts:", pw)
	}
	domain := env("LMS_DEMO_DOMAIN", "northfield.example")
	boot := os.Getenv("LMS_BOOTSTRAP_TOKEN")
	if boot == "" {
		fmt.Fprintln(os.Stderr, "LMS_BOOTSTRAP_TOKEN is required")
		os.Exit(1)
	}
	anon := &client{}
	platformEmail := "platform@" + domain
	// Bootstrap succeeds once; a 409 means it was done on an earlier run.
	code, err := anon.do("POST", "/api/platform/bootstrap", map[string]string{
		"token": boot, "email": platformEmail, "displayName": "Platform Admin", "password": pw}, nil)
	if err != nil && code != http.StatusConflict {
		must(code, err)
	}
	plat := login(platformEmail, pw)

	adminEmail := "admin@" + domain
	var tenant struct{ ID string }
	code, err = plat.do("POST", "/api/platform/tenants", map[string]string{
		"name": "Northfield Technical College", "slug": "northfield", "country": "GB",
		"adminEmail": adminEmail, "adminName": "Amara Okafor", "adminPassword": pw}, &tenant)
	if err != nil && code != http.StatusConflict {
		must(code, err)
	}
	admin := login(adminEmail, pw)

	for _, u := range []struct{ email, name, role string }{
		{"author@" + domain, "Priya Raman", "content_author"},
		{"teacher@" + domain, "Tomás Álvarez", "teacher"},
		{"student1@" + domain, "Jordan Lee", "student"},
		{"student2@" + domain, "Mei Tanaka", "student"},
	} {
		code, err := admin.do("POST", "/api/users", map[string]any{"email": u.email, "displayName": u.name,
			"password": pw, "role": map[string]string{"role": u.role}}, nil)
		if err != nil && code != http.StatusConflict {
			must(code, err)
		}
	}

	author := login("author@"+domain, pw)
	var existing struct{ Courses []struct{ Title string } }
	must(author.do("GET", "/api/courses", nil, &existing))
	have := map[string]bool{}
	for _, c := range existing.Courses {
		have[c.Title] = true
	}
	var ids []string
	for _, c := range courses {
		if have[c["title"].(string)] {
			continue
		}
		var created struct{ ID string }
		must(author.do("POST", "/api/courses", c, &created))
		must(author.do("POST", "/api/courses/"+created.ID+"/publish", nil, nil))
		ids = append(ids, created.ID)
		fmt.Println("published:", c["title"])
	}

	// One learner starts a course so progress and "continue learning" are real.
	if len(ids) > 0 {
		s1 := login("student1@"+domain, pw)
		var en struct{ ID string }
		must(s1.do("POST", "/api/courses/"+ids[0]+"/enrolments", nil, &en))
		var o struct {
			Modules []struct{ Lessons []struct{ ID string } }
		}
		must(s1.do("GET", "/api/enrolments/"+en.ID+"/outline", nil, &o))
		for i := 0; i < 2 && i < len(o.Modules[0].Lessons); i++ {
			must(s1.do("PUT", "/api/enrolments/"+en.ID+"/lessons/"+o.Modules[0].Lessons[i].ID+"/completion", nil, nil))
		}
	}
	fmt.Printf("\nTenant ready. Sign in at the UI with any of (password above):\n  %s (admin)\n  author@%s\n  teacher@%s\n  student1@%s\n  student2@%s\n  %s (platform)\n",
		adminEmail, domain, domain, domain, domain, platformEmail)
}
