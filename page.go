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

// coverFaces fills the cover's 6 by 4 grid.
const coverFaces = 24

const projectName = "缪斯导航"

type view struct {
	Title, Desc, URL string
	Index            bool // let search engines list the page
	Theme            string
	Site             *Site
	Icons            map[string]bool
	Faces            []Item
	Cover            *Site // the home page's lead story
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
	mux.HandleFunc("GET /s/{slug}/export.json", s.export)
	mux.HandleFunc("GET /icon/{id}", s.icon)
	mux.HandleFunc("GET /robots.txt", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "User-agent: *\nDisallow: /app/\nDisallow: /api/\nSitemap: %s/sitemap.xml\n", s.cfg.BaseURL)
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
		faces = cover.Faces(icons, coverFaces)
	}
	s.render(w, 200, "home.html", view{Cover: cover, Faces: faces, Title: projectName + " · 做一个值得收藏的导航", Desc: "把你筛选过的链接、X 账号、Telegram 频道，做成一个好看、好分享的导航页。", URL: s.cfg.BaseURL + "/", Index: true, Sites: l})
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
	icons, err := s.st.ReadyIcons(v)
	if err != nil {
		log.Print(err)
	}
	_, _ = s.st.db.Exec(`UPDATE sites SET views=views+1 WHERE id=?`, v.ID)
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
	s.render(w, 200, "site.html", view{Title: v.Title, Desc: desc, URL: s.cfg.BaseURL + "/s/" + v.Slug, Index: v.Review == "approved",
		Theme: v.Theme, Site: v, Icons: icons, Faces: v.Faces(icons, coverFaces), Tags: tags, Total: v.Count()})
}

// export returns the portable form another NavMuse can import.
func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	v, err := s.st.PublicSite(r.PathValue("slug"))
	if err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+v.Slug+`.json"`)
	writeJSON(w, 200, map[string]any{"slug": v.Slug, "title": v.Title, "desc": v.Desc, "theme": v.Theme, "groups": v.Groups})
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
	w.Header().Set("Content-Type", "application/xml")
	_, _ = w.Write([]byte(strings.TrimSpace(xml.Header)))
	_ = xml.NewEncoder(w).Encode(set)
}
