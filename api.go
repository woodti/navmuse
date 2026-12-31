package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"navmuse/web"
)

type Config struct {
	BaseURL        string
	Signup         bool // let visitors create accounts
	InsecureCookie bool
	Source         string // where users can get the code (AGPL section 13); empty hides the link
	Fetch          bool   // allow outgoing requests for titles and icons
}

type Server struct {
	st     *Store
	cfg    Config
	client *http.Client
	limit  limiter
	covers coverCache
}

func NewServer(st *Store, cfg Config) *Server {
	return &Server{st: st, cfg: cfg, client: newFetchClient(), limit: limiter{hits: map[string][]time.Time{}}, covers: coverCache{pics: map[string]coverPic{}}}
}

type httpError struct {
	code int
	msg  string
}

func (e *httpError) Error() string { return e.msg }

func bad(msg string) error { return &httpError{400, msg} }

var errTooMany = &httpError{429, "操作太频繁，过一会儿再试"}

// limiter counts recent hits per key.
type limiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

// allow records a hit unless key already had max of them inside window.
func (l *limiter) allow(key string, max int, window time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.hits) > 20000 { // drop stale keys before the map grows without bound
		for k, v := range l.hits {
			if time.Since(v[len(v)-1]) > time.Hour {
				delete(l.hits, k)
			}
		}
	}
	var keep []time.Time
	for _, t := range l.hits[key] {
		if time.Since(t) < window {
			keep = append(keep, t)
		}
	}
	ok := len(keep) < max
	if ok {
		keep = append(keep, time.Now())
	}
	l.hits[key] = keep
	return ok
}

// clientIP trusts X-Real-IP only from a reverse proxy on this host or a private network.
func clientIP(r *http.Request) string {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if ip := net.ParseIP(host); ip != nil && (ip.IsLoopback() || ip.IsPrivate()) {
		if x := r.Header.Get("X-Real-IP"); x != "" {
			return x
		}
	}
	return host
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	var h *httpError
	if !errors.As(err, &h) {
		log.Print(err)
		h = &httpError{500, "服务器出错了"}
	}
	writeJSON(w, h.code, map[string]string{"error": h.msg})
}

func readJSON(r *http.Request, v any) error {
	if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 2<<20)).Decode(v); err != nil {
		return bad("请求内容不对")
	}
	return nil
}

const sessionCookie = "navmuse_session"

func (s *Server) user(r *http.Request) *User {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return nil
	}
	return s.st.SessionUser(c.Value)
}

func (s *Server) signIn(w http.ResponseWriter, u *User) (any, error) {
	tok, err := s.st.CreateSession(u.ID)
	if err != nil {
		return nil, err
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: tok, Path: "/", MaxAge: int(sessionTTL.Seconds()), HttpOnly: true, Secure: !s.cfg.InsecureCookie, SameSite: http.SameSiteLaxMode})
	return map[string]any{"user": u, "signup": s.cfg.Signup}, nil
}

type login struct {
	Name string `json:"name"`
	Pass string `json:"pass"`
}

var okReply = map[string]bool{"ok": true}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	open := func(pat string, f func(http.ResponseWriter, *http.Request) (any, error)) {
		mux.HandleFunc(pat, func(w http.ResponseWriter, r *http.Request) {
			if v, err := f(w, r); err != nil {
				writeErr(w, err)
			} else {
				writeJSON(w, 200, v)
			}
		})
	}
	authed := func(pat string, f func(*User, *http.Request) (any, error)) {
		open(pat, func(_ http.ResponseWriter, r *http.Request) (any, error) {
			u := s.user(r)
			if u == nil {
				return nil, &httpError{401, "请先登录"}
			}
			return f(u, r)
		})
	}
	admin := func(pat string, f func(*User, *http.Request) (any, error)) {
		authed(pat, func(u *User, r *http.Request) (any, error) {
			if !u.Admin {
				return nil, &httpError{403, "需要管理员"}
			}
			return f(u, r)
		})
	}

	open("GET /api/me", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		u, todo := s.user(r), 0
		if u != nil && u.Admin {
			_ = s.st.db.QueryRow(`SELECT count(*) FROM sites WHERE review='pending' OR id IN (SELECT site_id FROM reports)`).Scan(&todo)
		}
		return map[string]any{"user": u, "signup": s.cfg.Signup, "todo": todo}, nil
	})
	open("POST /api/login", s.login)
	open("POST /api/signup", s.signup)
	open("POST /api/logout", func(w http.ResponseWriter, r *http.Request) (any, error) {
		if c, err := r.Cookie(sessionCookie); err == nil {
			_, _ = s.st.db.Exec(`DELETE FROM sessions WHERE token_hash=?`, sum(c.Value))
		}
		http.SetCookie(w, &http.Cookie{Name: sessionCookie, Path: "/", MaxAge: -1})
		return okReply, nil
	})
	open("POST /api/public/{slug}/submit", s.submit)
	open("POST /api/public/{slug}/report", s.report)
	open("POST /api/public/{slug}/like", s.like)
	open("POST /api/public/{slug}/click", s.click)

	authed("PUT /api/me", s.saveProfile)
	authed("PUT /api/me/password", s.savePassword)
	authed("GET /api/sites/{id}/stats", s.siteStats)

	authed("GET /api/sites", func(u *User, _ *http.Request) (any, error) {
		return s.st.sites(`s.owner_id=? ORDER BY s.updated_at DESC, s.id DESC`, u.ID)
	})
	authed("POST /api/sites", s.createSite)
	authed("GET /api/sites/{id}", s.ownSite)
	authed("PUT /api/sites/{id}", s.saveSite)
	authed("DELETE /api/sites/{id}", func(u *User, r *http.Request) (any, error) {
		_, err := s.st.db.Exec(`DELETE FROM sites WHERE id=? AND owner_id=?`, r.PathValue("id"), u.ID)
		return okReply, err
	})
	authed("POST /api/sites/{id}/list", s.askListing)
	authed("GET /api/sites/{id}/submissions", s.submissions)
	authed("POST /api/submissions/{id}", s.decideSubmission)
	authed("POST /api/lookup", func(u *User, r *http.Request) (any, error) {
		var in struct{ Text string }
		if err := readJSON(r, &in); err != nil {
			return nil, err
		}
		if !s.limit.allow(fmt.Sprint("lookup:", u.ID), 200, time.Hour) {
			return nil, errTooMany
		}
		return s.lookup(r.Context(), in.Text)
	})
	admin("GET /api/admin/queue", s.queue)
	admin("POST /api/admin/sites/{id}", s.moderate)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) { writeErr(w, &httpError{404, "没有这个接口"}) })

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprintf(w, "ok %s\n", version) })
	mux.Handle("GET /app/", http.StripPrefix("/app", editor(web.Dist())))
	s.pages(mux)

	// The outer handler rejects cross-site writes from browsers (CSRF).
	return securityHeaders(http.NewCrossOriginProtection().Handler(mux))
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		frame := "'none'"
		if strings.HasPrefix(r.URL.Path, "/preview/") {
			frame = "'self'" // the editor shows it beside the form
		}
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'none'; frame-ancestors "+frame+"; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		next.ServeHTTP(w, r)
	})
}

func editor(dist fs.FS) http.Handler {
	files := http.FileServerFS(dist)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			files.ServeHTTP(w, r)
			return
		}
		b, err := fs.ReadFile(dist, "index.html")
		if err != nil {
			http.Error(w, "编辑器还没有构建，先运行 make web", 503)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(b)
	})
}

// ---- accounts ----

func (s *Server) login(w http.ResponseWriter, r *http.Request) (any, error) {
	var in login
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	if !s.limit.allow("login:"+clientIP(r), 10, 10*time.Minute) {
		return nil, errTooMany
	}
	u := s.st.CheckLogin(in.Name, in.Pass)
	if u == nil {
		return nil, bad("账号或密码不对")
	}
	return s.signIn(w, u)
}

func (s *Server) signup(w http.ResponseWriter, r *http.Request) (any, error) {
	if !s.cfg.Signup {
		return nil, &httpError{403, "这个站点没有开放注册"}
	}
	var in login
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	if !s.limit.allow("signup:"+clientIP(r), 5, time.Hour) {
		return nil, errTooMany
	}
	u, err := s.st.CreateUser(in.Name, in.Pass)
	if err != nil {
		return nil, err
	}
	return s.signIn(w, u)
}

// ---- own sites ----

func pathID(r *http.Request) int64 { n, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return n }

func (s *Server) own(u *User, id int64) (*Site, error) {
	return s.st.site(`s.id=? AND s.owner_id=?`, id, u.ID)
}

func (s *Server) ownSite(u *User, r *http.Request) (any, error) { return s.own(u, pathID(r)) }

// createSite starts an empty directory, copies a public one, or imports an exported file.
func (s *Server) createSite(u *User, r *http.Request) (any, error) {
	var in Site
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	var n int
	if err := s.st.db.QueryRow(`SELECT count(*) FROM sites WHERE owner_id=?`, u.ID).Scan(&n); err != nil {
		return nil, err
	}
	if n >= 50 {
		return nil, bad("一个账号最多 50 个导航")
	}
	if in.FromSlug != "" {
		src, err := s.st.PublicSite(in.FromSlug)
		if err != nil {
			return nil, err
		}
		in.Groups, in.Theme = src.Groups, src.Theme
		if in.Desc == "" {
			in.Desc = src.Desc
		}
	}
	in.OwnerID, in.Owner, in.Published, in.Review = u.ID, u.Name, false, ""
	if err := in.clean(); err != nil {
		return nil, err
	}
	if err := s.st.CreateSite(&in); err != nil {
		return nil, err
	}
	if in.FromSlug != "" {
		_, _ = s.st.db.Exec(`UPDATE sites SET clones=clones+1 WHERE slug=? AND owner_id<>?`, in.FromSlug, u.ID)
	}
	return s.own(u, in.ID)
}

func (s *Server) saveSite(u *User, r *http.Request) (any, error) {
	var in Site
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	cur, err := s.own(u, pathID(r))
	if err != nil {
		return nil, err
	}
	cur.Slug, cur.Title, cur.Desc, cur.Theme, cur.Groups = in.Slug, in.Title, in.Desc, in.Theme, in.Groups
	cur.Published, cur.OpenSubmit, cur.Rev = in.Published, in.OpenSubmit, in.Rev
	if err := cur.clean(); err != nil {
		return nil, err
	}
	if err := s.st.SaveSite(cur); err != nil {
		return nil, err
	}
	return map[string]any{"rev": cur.Rev, "slug": cur.Slug}, nil
}

// askListing requests a place on the home page; admins skip the review.
func (s *Server) askListing(u *User, r *http.Request) (any, error) {
	v, err := s.own(u, pathID(r))
	if err != nil {
		return nil, err
	}
	if !v.Published {
		return nil, bad("先发布，再申请展示")
	}
	if v.Count() < 5 {
		return nil, bad("至少收录 5 条再申请")
	}
	if v.Review == "approved" {
		return map[string]string{"review": v.Review}, nil
	}
	review := "pending"
	if u.Admin {
		review = "approved"
	}
	_, err = s.st.db.Exec(`UPDATE sites SET review=? WHERE id=?`, review, v.ID)
	return map[string]string{"review": review}, err
}

// ---- submissions and reports ----

func (s *Server) submit(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		URL, Title, Desc string
		Website          string // hidden field that only bots fill in
	}
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	if in.Website != "" {
		return okReply, nil
	}
	v, err := s.st.PublicSite(r.PathValue("slug"))
	if err != nil {
		return nil, err
	}
	if !v.OpenSubmit {
		return nil, bad("这个导航没有开放投稿")
	}
	it, err := parseLink(in.URL)
	if err != nil {
		return nil, err
	}
	for _, g := range v.Groups {
		for _, x := range g.Items {
			if strings.EqualFold(x.URL, it.URL) {
				return nil, bad("已经收录了，感谢推荐")
			}
		}
	}
	if !s.limit.allow("submit:"+clientIP(r), 10, time.Hour) {
		return nil, errTooMany
	}
	var n int
	if err := s.st.db.QueryRow(`SELECT count(*) FROM submissions WHERE site_id=?`, v.ID).Scan(&n); err != nil {
		return nil, err
	}
	if n >= 500 {
		return nil, bad("待处理的投稿太多了，过几天再来")
	}
	if t := clip(in.Title, 80); t != "" {
		it.Title = t
	}
	_, err = s.st.db.Exec(`INSERT OR IGNORE INTO submissions(site_id,url,title,descr,created_at) VALUES(?,?,?,?,?)`, v.ID, it.URL, it.Title, clip(in.Desc, 200), time.Now().Unix())
	return okReply, err
}

func (s *Server) report(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct{ Reason string }
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	v, err := s.st.PublicSite(r.PathValue("slug"))
	if err != nil {
		return nil, err
	}
	if in.Reason = clip(in.Reason, 300); in.Reason == "" {
		return nil, bad("写一下举报原因")
	}
	if !s.limit.allow("report:"+clientIP(r), 5, time.Hour) {
		return nil, errTooMany
	}
	_, err = s.st.db.Exec(`INSERT INTO reports(site_id,reason,created_at) VALUES(?,?,?)`, v.ID, in.Reason, time.Now().Unix())
	return okReply, err
}

type submission struct {
	ID     int64  `json:"id"`
	SiteID int64  `json:"-"`
	URL    string `json:"url"`
	Title  string `json:"title"`
	Desc   string `json:"desc"`
}

func (s *Server) submissions(u *User, r *http.Request) (any, error) {
	v, err := s.own(u, pathID(r))
	if err != nil {
		return nil, err
	}
	rows, err := s.st.db.Query(`SELECT id,url,title,descr FROM submissions WHERE site_id=? ORDER BY id`, v.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []submission{}
	for rows.Next() {
		var x submission
		if err := rows.Scan(&x.ID, &x.URL, &x.Title, &x.Desc); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// decideSubmission removes a submission, first adding it to a group when accepted.
func (s *Server) decideSubmission(u *User, r *http.Request) (any, error) {
	var in struct {
		Accept bool
		Group  int
	}
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	var x submission
	if err := s.st.db.QueryRow(`SELECT id,site_id,url,title,descr FROM submissions WHERE id=?`, pathID(r)).Scan(&x.ID, &x.SiteID, &x.URL, &x.Title, &x.Desc); err != nil {
		if notFound(err) {
			return nil, &httpError{404, "这条投稿已经处理过了"}
		}
		return nil, err
	}
	v, err := s.own(u, x.SiteID)
	if err != nil {
		return nil, err
	}
	if in.Accept {
		if len(v.Groups) == 0 {
			v.Groups = []Group{{Name: "推荐"}}
		}
		if in.Group < 0 || in.Group >= len(v.Groups) {
			return nil, bad("没有这个分组")
		}
		g := &v.Groups[in.Group]
		g.Items = append(g.Items, Item{URL: x.URL, Title: x.Title, Desc: x.Desc})
		if err := v.clean(); err != nil {
			return nil, err
		}
		if err := s.st.SaveSite(v); err != nil {
			return nil, err
		}
	}
	if _, err := s.st.db.Exec(`DELETE FROM submissions WHERE id=?`, x.ID); err != nil {
		return nil, err
	}
	return v, nil
}

// ---- moderation ----

type report struct {
	Reason string `json:"reason"`
	At     int64  `json:"at"`
}

type queued struct {
	*Site
	Reports []report `json:"reports"`
}

func (s *Server) queue(_ *User, _ *http.Request) (any, error) {
	l, err := s.st.sites(`s.review='pending' OR s.banned=1 OR u.banned=1 OR s.id IN (SELECT site_id FROM reports) ORDER BY s.updated_at LIMIT 200`)
	if err != nil {
		return nil, err
	}
	out := []queued{}
	for _, v := range l {
		q := queued{Site: v, Reports: []report{}}
		rows, err := s.st.db.Query(`SELECT reason,created_at FROM reports WHERE site_id=? ORDER BY id DESC LIMIT 20`, v.ID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var x report
			if err := rows.Scan(&x.Reason, &x.At); err != nil {
				rows.Close()
				return nil, err
			}
			q.Reports = append(q.Reports, x)
		}
		rows.Close()
		out = append(out, q)
	}
	return out, nil
}

func (s *Server) moderate(u *User, r *http.Request) (any, error) {
	var in struct{ Action string }
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	v, err := s.st.site(`s.id=?`, pathID(r))
	if err != nil {
		return nil, err
	}
	if v.OwnerID == u.ID && in.Action == "ban_user" {
		return nil, bad("不能封禁自己")
	}
	sqls := map[string]string{
		"approve":       `UPDATE sites SET review='approved' WHERE id=?`,
		"reject":        `UPDATE sites SET review='rejected' WHERE id=?`,
		"ban":           `UPDATE sites SET banned=1,review='rejected' WHERE id=?`,
		"unban":         `UPDATE sites SET banned=0 WHERE id=?`,
		"ban_user":      `UPDATE users SET banned=1 WHERE id=(SELECT owner_id FROM sites WHERE id=?)`,
		"unban_user":    `UPDATE users SET banned=0 WHERE id=(SELECT owner_id FROM sites WHERE id=?)`,
		"clear_reports": `DELETE FROM reports WHERE site_id=?`,
	}
	q, ok := sqls[in.Action]
	if !ok {
		return nil, bad("没有这个操作")
	}
	_, err = s.st.db.Exec(q, v.ID)
	return okReply, err
}
