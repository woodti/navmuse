package main

import (
	"bytes"
	"embed"
	"encoding/xml"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"strings"
	"time"
)

//go:embed templates static
var assets embed.FS

var tmpl = template.Must(template.New("").ParseFS(assets, "templates/*.html"))

// mosaic picks the faces for the cover: enough for a full 6x4, 4x3 or 3x2 grid, or none.
func mosaic(v *Site, icons map[string]bool) []Item {
	f := v.Faces(icons, 24)
	for _, n := range []int{24, 12, 6} {
		if len(f) >= n {
			return f[:n]
		}
	}
	return nil
}

const projectName = "缪斯导航"

type view struct {
	Title, Desc, URL string
	Index            bool // let search engines list the page
	Theme            string
	Site             *Site
	Icons            map[string]bool
	Faces            []Item
	Likes, Heat      map[string]int
	User             *User
	Image            string // social preview picture
	Preview          bool   // the owner is looking at a draft
	Cover            *Site  // the home page's lead story
	Tags             []string
	Sites            []*Site
	Total            int
	Signup           bool
	Version          string
	Source           string
}

func (s *Server) render(w http.ResponseWriter, code int, name string, v view) {
	v.Version, v.Signup, v.Source = version, s.cfg.Signup, s.cfg.Source
	if v.Theme == "" {
		v.Theme = "clean"
	}
	var b bytes.Buffer
	if err := tmpl.ExecuteTemplate(&b, name, v); err != nil {
		log.Print(err)
		http.Error(w, "服务器出错了", 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(code)
	_, _ = w.Write(b.Bytes())
}

func (s *Server) pages(mux *http.ServeMux) {
	static := http.FileServerFS(assets)
	mux.HandleFunc("GET /static/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		static.ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("GET /s/{slug}", s.sitePage)
	mux.HandleFunc("GET /preview/{id}", s.preview)
	mux.HandleFunc("GET /u/{name}", s.userPage)
	mux.HandleFunc("GET /cover.png", s.homeCover)
	mux.HandleFunc("GET /s/{slug}/cover.png", s.siteCover)
	mux.HandleFunc("GET /s/{slug}/export.json", s.export)
	mux.HandleFunc("GET /icon/{id}", s.icon)
	mux.HandleFunc("GET /robots.txt", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "User-agent: *\nDisallow: /app/\nDisallow: /api/\nDisallow: /preview/\nSitemap: %s/sitemap.xml\n", s.cfg.BaseURL)
	})
	mux.HandleFunc("GET /sitemap.xml", s.sitemap)
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { s.missing(w) })
}

func (s *Server) missing(w http.ResponseWriter) {
	s.render(w, 404, "missing.html", view{Title: "没有找到这个页面 · " + projectName})
}

func (s *Server) listed() ([]*Site, error) {
	return s.st.sites(`s.published=1 AND s.review='approved' AND s.banned=0 AND u.banned=0 ORDER BY s.clones*20+s.views DESC, s.id LIMIT 200`)
}

func (s *Server) home(w http.ResponseWriter, _ *http.Request) {
	l, err := s.listed()
	if err != nil {
		log.Print(err)
		http.Error(w, "服务器出错了", 500)
		return
	}
	var cover *Site
	var faces []Item
	if len(l) > 0 {
		cover, l = l[0], l[1:]
		icons, err := s.st.ReadyIcons(cover)
		if err != nil {
			log.Print(err)
		}
		faces = mosaic(cover, icons)
	}
	s.render(w, 200, "home.html", view{Cover: cover, Faces: faces, Image: s.cfg.BaseURL + "/cover.png", Title: projectName + " · 做一个值得收藏的导航", Desc: "把你筛选过的链接、X 账号、Telegram 频道，做成一个好看、好分享的导航页。", URL: s.cfg.BaseURL + "/", Index: true, Sites: l})
}

func (s *Server) sitePage(w http.ResponseWriter, r *http.Request) {
	v, err := s.st.PublicSite(r.PathValue("slug"))
	if err != nil {
		if !notFound(err) {
			log.Print(err)
		}
		s.missing(w)
		return
	}
	s.countView(r, v)
	s.renderSite(w, v, false)
}

// preview shows owners their saved draft.
func (s *Server) preview(w http.ResponseWriter, r *http.Request) {
	u := s.user(r)
	if u == nil {
		s.missing(w)
		return
	}
	v, err := s.own(u, pathID(r))
	if err != nil {
		s.missing(w)
		return
	}
	s.renderSite(w, v, true)
}

func (s *Server) renderSite(w http.ResponseWriter, v *Site, preview bool) {
	icons, err := s.st.ReadyIcons(v)
	if err != nil {
		log.Print(err)
	}
	likes, err := s.st.Likes(v.ID)
	if err != nil {
		log.Print(err)
	}
	// Heat: a like is worth three clicks from the last 30 days.
	heat, err := s.st.Clicks(v.ID, time.Now().In(china()).AddDate(0, 0, -29).Format("2006-01-02"))
	if err != nil {
		log.Print(err)
		heat = map[string]int{}
	}
	for k, n := range likes {
		heat[k] += 3 * n
	}
	seen, tags := map[string]bool{}, []string{}
	for _, g := range v.Groups {
		for _, it := range g.Items {
			for _, t := range it.Tags {
				if !seen[t] {
					seen[t] = true
					tags = append(tags, t)
				}
			}
		}
	}
	desc := v.Desc
	if desc == "" {
		desc = fmt.Sprintf("%s：收录 %d 条", v.Title, v.Count())
	}
	d := view{Title: v.Title, Desc: desc, URL: s.cfg.BaseURL + "/s/" + v.Slug, Image: fmt.Sprintf("%s/s/%s/cover.png?v=%d", s.cfg.BaseURL, v.Slug, v.Rev),
		Index: v.Review == "approved" && !preview, Preview: preview, Theme: v.Theme, Site: v, Icons: icons, Faces: mosaic(v, icons), Tags: tags, Total: v.Count(), Likes: likes, Heat: heat}
	s.render(w, 200, "site.html", d)
}

// userPage lists what a person has published on the home page. Unreviewed directories stay link-only.
func (s *Server) userPage(w http.ResponseWriter, r *http.Request) {
	u, err := s.st.UserByName(r.PathValue("name"))
	if err != nil || u.Banned {
		s.missing(w)
		return
	}
	l, err := s.st.sites(`s.owner_id=? AND s.published=1 AND s.review='approved' AND s.banned=0 ORDER BY s.updated_at DESC`, u.ID)
	if err != nil || len(l) == 0 {
		s.missing(w)
		return
	}
	total := 0
	for _, v := range l {
		total += v.Count()
	}
	desc := u.Bio
	if desc == "" {
		desc = fmt.Sprintf("%s 编了 %d 本导航，收录 %d 条", u.Name, len(l), total)
	}
	s.render(w, 200, "user.html", view{Title: u.Name + " 编的导航 · " + projectName, Desc: desc, URL: s.cfg.BaseURL + "/u/" + u.Name, Index: true, User: u, Sites: l, Total: total})
}

// export returns the portable form another NavMuse can import.
func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	v, err := s.st.PublicSite(r.PathValue("slug"))
	if err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+v.Slug+`.json"`)
	icons, err := s.st.ReadyIcons(v)
	if err != nil {
		writeErr(w, err)
		return
	}
	// icon is extra: importers ignore it, the static template downloads it.
	type item struct {
		Item
		Icon string `json:"icon,omitempty"`
	}
	type group struct {
		Name  string `json:"name"`
		Items []item `json:"items"`
	}
	groups := []group{}
	for _, g := range v.Groups {
		out := group{g.Name, []item{}}
		for _, it := range g.Items {
			x := item{Item: it}
			if icons[it.IconID()] {
				x.Icon = s.cfg.BaseURL + "/icon/" + it.IconID()
			}
			out.Items = append(out.Items, x)
		}
		groups = append(groups, out)
	}
	writeJSON(w, 200, map[string]any{"slug": v.Slug, "title": v.Title, "desc": v.Desc, "theme": v.Theme, "owner": v.Owner, "updated_at": v.UpdatedAt, "groups": groups})
}

func (s *Server) icon(w http.ResponseWriter, r *http.Request) {
	var mime string
	var data []byte
	if s.st.db.QueryRow(`SELECT mime,data FROM icons WHERE id=? AND state=1`, r.PathValue("id")).Scan(&mime, &data) != nil || !iconTypes[mime] {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "public, max-age=604800")
	_, _ = w.Write(data)
}

func (s *Server) sitemap(w http.ResponseWriter, _ *http.Request) {
	type loc struct {
		Loc string `xml:"loc"`
		Mod string `xml:"lastmod,omitempty"`
	}
	set := struct {
		XMLName xml.Name `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
		URLs    []loc    `xml:"url"`
	}{URLs: []loc{{Loc: s.cfg.BaseURL + "/"}}}
	l, err := s.listed()
	if err != nil {
		log.Print(err)
	}
	for _, v := range l {
		set.URLs = append(set.URLs, loc{s.cfg.BaseURL + "/s/" + v.Slug, time.Unix(v.UpdatedAt, 0).UTC().Format("2006-01-02")})
	}
	seen := map[string]bool{}
	for _, v := range l {
		if !seen[v.Owner] {
			seen[v.Owner] = true
			set.URLs = append(set.URLs, loc{Loc: s.cfg.BaseURL + "/u/" + v.Owner})
		}
	}
	w.Header().Set("Content-Type", "application/xml")
	_, _ = w.Write([]byte(strings.TrimSpace(xml.Header)))
	_ = xml.NewEncoder(w).Encode(set)
}
