package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseLink(t *testing.T) {
	for in, want := range map[string]string{
		"@karpathy":                         "x https://x.com/karpathy",
		"https://twitter.com/karpathy?s=20": "x https://x.com/karpathy",
		"x.com/karpathy/":                   "x https://x.com/karpathy",
		"https://x.com/karpathy/status/1":   "web https://x.com/karpathy/status/1",
		"https://x.com/home":                "web https://x.com/home",
		"t.me/s/durov":                      "telegram https://t.me/durov",
		"https://t.me/+AbCdEf":              "web https://t.me/+AbCdEf",
		"Example.com/A?b=1":                 "web https://example.com/A?b=1",
		"javascript:alert(1)":               "error",
		"javascript://x.com/%0aalert(1)":    "error",
		"data:text/html,x":                  "error",
		"ftp://example.com":                 "error",
		"https://user:pass@example.com/":    "error",
		"localhost":                         "error",
		"":                                  "error",
	} {
		it, err := parseLink(in)
		got := it.Kind + " " + it.URL
		if err != nil {
			got = "error"
		}
		if got != want {
			t.Errorf("%q: got %s, want %s", in, got, want)
		}
	}
}

func TestPublicAddr(t *testing.T) {
	for in, want := range map[string]bool{
		"1.1.1.1": true, "2606:4700::1111": true,
		"127.0.0.1": false, "10.1.2.3": false, "192.168.1.1": false, "169.254.169.254": false, "100.100.100.200": false, "0.0.0.0": false,
		"::1": false, "::ffff:127.0.0.1": false, "::ffff:10.0.0.1": false, "fd00::1": false, "fe80::1": false, "64:ff9b::7f00:1": false,
	} {
		if got := publicAddr(netip.MustParseAddr(in)); got != want {
			t.Errorf("%s: got %v", in, got)
		}
	}
	// The real client must refuse a local server.
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	if _, err := newFetchClient().Get(srv.URL); !errors.Is(err, errBlockedAddr) {
		t.Errorf("local fetch: %v", err)
	}
}

func TestParseMeta(t *testing.T) {
	m := parseMeta(strings.NewReader(`<html><head><title>A &amp; B</title><meta property="og:description" content="说明"><link rel="shortcut icon" href="/a.png"><link rel="icon" href="/x.svg"><link rel="apple-touch-icon" href="/big.png"></head><body><title>no</title>`))
	if m.title != "A & B" || m.desc != "说明" || m.icon != "/big.png" {
		t.Errorf("%+v", m)
	}
}

type client struct {
	t    *testing.T
	base string
	http *http.Client
}

func (c client) do(method, path string, body any, want int) map[string]any {
	c.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, c.base+path, bytes.NewReader(b))
	req.Header.Set("User-Agent", "Mozilla/5.0")
	res, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	var raw any
	_ = json.NewDecoder(res.Body).Decode(&raw)
	if res.StatusCode != want {
		c.t.Fatalf("%s %s: %d %v, want %d", method, path, res.StatusCode, raw, want)
	}
	m, _ := raw.(map[string]any)
	if l, ok := raw.([]any); ok {
		m = map[string]any{"list": l}
	}
	return m
}

func (c client) page(path string) (int, string) {
	c.t.Helper()
	req, _ := http.NewRequest("GET", c.base+path, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0")
	res, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	var b bytes.Buffer
	_, _ = b.ReadFrom(res.Body)
	return res.StatusCode, b.String()
}

func TestFlow(t *testing.T) {
	st, err := OpenStore(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.db.Close()
	if err := st.SetAdmin("root", "root-password"); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewServer(st, Config{BaseURL: "http://nav.test", Signup: true, InsecureCookie: true}).Handler())
	defer srv.Close()
	as := func(path, name, pass string) client {
		jar, _ := cookiejar.New(nil)
		c := client{t, srv.URL, &http.Client{Jar: jar}}
		if path != "" {
			c.do("POST", path, map[string]string{"name": name, "pass": pass}, 200)
		}
		return c
	}
	anon, ann, bob, root := as("", "", ""), as("/api/signup", "ann", "ann-password"), as("/api/signup", "bob", "bob-password"), as("/api/login", "root", "root-password")
	anon.do("GET", "/api/sites", nil, 401)
	anon.do("POST", "/api/signup", map[string]string{"name": "ANN", "pass": "other-password"}, 400)
	anon.do("POST", "/api/login", map[string]string{"name": "ann", "pass": "wrong-password"}, 400)

	items := []Item{{URL: "@karpathy", Title: `<script>alert(1)</script>`, Tags: []string{"#研究"}}}
	for i := range 5 {
		items = append(items, Item{URL: fmt.Sprintf("https://e%d.com", i)})
	}
	site := ann.do("POST", "/api/sites", Site{Slug: "ai", Title: "AI", Groups: []Group{{Name: "人", Items: items}}, Published: true, Review: "approved"}, 200)
	path := fmt.Sprintf("/api/sites/%v", site["id"])
	if site["published"] != false || site["review"] != "" {
		t.Fatal("clients must not publish or approve on create")
	}
	if code, _ := anon.page("/s/ai"); code != 404 {
		t.Fatal("draft is visible")
	}
	bob.do("GET", path, nil, 404)
	bob.do("PUT", path, site, 404)

	// Publish; an unreviewed page opens by link but stays out of search and the home page.
	site["published"], site["open_submit"], site["review"] = true, true, "approved"
	ann.do("PUT", path, site, 200)
	ann.do("PUT", path, site, 409) // stale revision
	code, body := anon.page("/s/ai")
	if code != 200 || !strings.Contains(body, `content="noindex"`) || strings.Contains(body, "<script>alert") || !strings.Contains(body, `href="https://x.com/karpathy"`) {
		t.Fatalf("page %d\n%s", code, body)
	}
	if _, home := anon.page("/"); strings.Contains(home, "/s/ai") {
		t.Fatal("unreviewed site is listed")
	}
	ann.do("POST", path+"/list", nil, 200)
	ann.do("GET", "/api/admin/queue", nil, 403)
	ann.do("POST", fmt.Sprintf("/api/admin/sites/%v", site["id"]), map[string]string{"Action": "approve"}, 403)
	if q := root.do("GET", "/api/admin/queue", nil, 200)["list"].([]any); len(q) != 1 {
		t.Fatalf("queue %v", q)
	}
	root.do("POST", fmt.Sprintf("/api/admin/sites/%v", site["id"]), map[string]string{"Action": "approve"}, 200)
	if _, home := anon.page("/"); !strings.Contains(home, "/s/ai") {
		t.Fatal("approved site is missing from home")
	}
	if _, sm := anon.page("/sitemap.xml"); !strings.Contains(sm, "http://nav.test/s/ai") {
		t.Fatal("sitemap " + sm)
	}
	if _, b := anon.page("/s/ai"); strings.Contains(b, "noindex") {
		t.Fatal("approved page must be indexable")
	}

	// Copy.
	cp := bob.do("POST", "/api/sites", map[string]any{"slug": "bob-ai", "title": "Bob", "from_slug": "ai"}, 200)
	if n := len(cp["groups"].([]any)[0].(map[string]any)["items"].([]any)); n != 6 || cp["published"] != false {
		t.Fatalf("copy %v", cp)
	}
	bob.do("POST", "/api/sites", map[string]any{"slug": "ai", "title": "dup"}, 400)

	// Visitor suggestion: duplicates refused, only the owner decides.
	anon.do("POST", "/api/public/ai/submit", map[string]string{"url": "x.com/Karpathy"}, 400)
	anon.do("POST", "/api/public/ai/submit", map[string]string{"url": "@simonw", "title": "Simon"}, 200)
	sub := ann.do("GET", path+"/submissions", nil, 200)["list"].([]any)[0].(map[string]any)
	sp := fmt.Sprintf("/api/submissions/%v", sub["id"])
	bob.do("POST", sp, map[string]any{"Accept": true}, 404)
	ann.do("POST", sp, map[string]any{"Accept": true}, 200)
	ann.do("POST", sp, map[string]any{"Accept": true}, 404)
	if _, b := anon.page("/s/ai"); !strings.Contains(b, "https://x.com/simonw") {
		t.Fatal("accepted suggestion is missing")
	}

	// Likes and clicks: once per visitor, only for items on the page.
	id := iconID("https://x.com/karpathy")
	for range 2 {
		if r := anon.do("POST", "/api/public/ai/like", map[string]any{"Item": id, "On": true}, 200); r["likes"] != 1.0 {
			t.Fatalf("like %v", r)
		}
		anon.do("POST", "/api/public/ai/click", map[string]any{"Item": id}, 200)
	}
	anon.do("POST", "/api/public/ai/like", map[string]any{"Item": "nope", "On": true}, 404)
	stats := ann.do("GET", path+"/stats", nil, 200)
	last := stats["days"].([]any)[29].(map[string]any)
	if last["clicks"] != 1.0 || last["views"] != 1.0 || stats["items"].([]any)[0].(map[string]any)["likes"] != 1.0 {
		t.Fatalf("stats %v %v", last, stats["items"])
	}
	bob.do("GET", path+"/stats", nil, 404)

	// Drafts preview for their owner only; the profile lists approved work only.
	pv := fmt.Sprintf("/preview/%v", cp["id"])
	if code, _ := bob.page(pv); code != 200 {
		t.Fatal("owner cannot preview")
	}
	if code, _ := ann.page(pv); code != 404 {
		t.Fatal("preview leaks")
	}
	bob.do("PUT", "/api/me", map[string]string{"bio": "hi", "link": "javascript:alert(1)"}, 400)
	ann.do("PUT", "/api/me", map[string]string{"bio": "爱收集", "link": "@ann"}, 200)
	if code, b := anon.page("/u/ann"); code != 200 || !strings.Contains(b, "爱收集") || !strings.Contains(b, "https://x.com/ann") {
		t.Fatal("profile", code)
	}
	if code, _ := anon.page("/u/bob"); code != 404 {
		t.Fatal("profile without approved work must be hidden")
	}
	bob.do("PUT", "/api/me/password", map[string]string{"old": "wrong-password", "new": "new-password-1"}, 400)
	bob.do("PUT", "/api/me/password", map[string]string{"old": "bob-password", "new": "new-password-1"}, 200)
	bob.do("GET", "/api/sites", nil, 200)
	as("/api/login", "bob", "new-password-1")
	if code, b := anon.page("/s/ai/cover.png"); code != 200 || !strings.HasPrefix(b, "\x89PNG") {
		t.Fatal("cover", code)
	}

	// A backup is a working database.
	bk := filepath.Join(t.TempDir(), "b.db")
	if err := st.Backup(bk); err != nil {
		t.Fatal(err)
	}
	st2, err := OpenStore(bk)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.db.Close()
	if v, err := st2.PublicSite("ai"); err != nil || v.Count() != 7 {
		t.Fatal("restore", err)
	}

	// Report, then ban the user: every page of theirs disappears and the session ends.
	anon.do("POST", "/api/public/ai/report", map[string]string{"reason": "诈骗"}, 200)
	root.do("POST", fmt.Sprintf("/api/admin/sites/%v", site["id"]), map[string]string{"Action": "ban_user"}, 200)
	if code, _ := anon.page("/s/ai"); code != 404 {
		t.Fatal("banned site is visible")
	}
	ann.do("GET", "/api/sites", nil, 401)

	// Cross-site writes are refused.
	req, _ := http.NewRequest("POST", srv.URL+"/api/logout", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	if res, _ := bob.http.Do(req); res.StatusCode != 403 {
		t.Fatalf("cross-site write: %d", res.StatusCode)
	}
}

func TestCover(t *testing.T) {
	if l := wrap("X 上的 AI 信息源😀", 112, 480); strings.Join(l, "|") == "" || strings.Contains(strings.Join(l, ""), "😀") || len(l) < 2 {
		t.Errorf("%q", l)
	}
	if _, err := drawCover("clean", strings.Repeat("很长的标题", 12), "x", [][]byte{[]byte("not an image")}); err != nil {
		t.Error(err)
	}
}

func TestSeed(t *testing.T) {
	b, err := os.ReadFile("seed/x-ai.json")
	if err != nil {
		t.Fatal(err)
	}
	var s Site
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	if err := s.clean(); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, g := range s.Groups {
		for _, it := range g.Items {
			if it.Kind != "x" || it.Desc == "" || len(it.Tags) < 2 || seen[strings.ToLower(it.URL)] {
				t.Errorf("bad seed item %+v", it)
			}
			seen[strings.ToLower(it.URL)] = true
		}
	}
}
