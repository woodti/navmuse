package main

import (
	"net/http"
	"regexp"
	"strings"
	"time"
)

var botRe = regexp.MustCompile(`(?i)bot|crawl|spider|slurp|preview|curl|wget|python|headless|monitor|scan`)

func china() *time.Location { return time.FixedZone("CST", 8*3600) }

func today() string { return time.Now().In(china()).Format("2006-01-02") }

// visitor identifies a reader for de-duplication without a cookie and without storing the address.
func (s *Server) visitor(r *http.Request) string {
	return sum(s.st.Secret() + "|" + clientIP(r) + "|" + r.UserAgent())[:24]
}

// countable leaves out robots and the owner's own visits.
func (s *Server) countable(r *http.Request, v *Site) bool {
	if ua := r.UserAgent(); ua == "" || botRe.MatchString(ua) {
		return false
	}
	u := s.user(r)
	return u == nil || u.ID != v.OwnerID
}

func (s *Server) countView(r *http.Request, v *Site) {
	if s.countable(r, v) && s.limit.allow("view:"+v.Slug+s.visitor(r), 1, 30*time.Minute) {
		_, _ = s.st.db.Exec(`UPDATE sites SET views=views+1 WHERE id=?`, v.ID)
		s.st.bump(v.ID, "")
	}
}

func (s *Store) bump(site int64, item string) {
	_, _ = s.db.Exec(`INSERT INTO stats(site_id,day,item,n) VALUES(?,?,?,1) ON CONFLICT DO UPDATE SET n=n+1`, site, today(), item)
}

func (v *Site) has(item string) bool {
	for _, g := range v.Groups {
		for _, it := range g.Items {
			if it.IconID() == item {
				return true
			}
		}
	}
	return false
}

func (s *Server) publicItem(r *http.Request, item string) (*Site, error) {
	v, err := s.st.PublicSite(r.PathValue("slug"))
	if err != nil {
		return nil, err
	}
	if !v.has(item) {
		return nil, &httpError{404, "没有这一条"}
	}
	return v, nil
}

func (s *Server) click(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct{ Item string }
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	v, err := s.publicItem(r, in.Item)
	if err != nil {
		return nil, err
	}
	if s.countable(r, v) && s.limit.allow("click:"+in.Item+s.visitor(r), 1, 30*time.Minute) {
		s.st.bump(v.ID, in.Item)
	}
	return okReply, nil
}

// like sets or clears this visitor's like and returns the new total.
func (s *Server) like(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Item string
		On   bool
	}
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	v, err := s.publicItem(r, in.Item)
	if err != nil {
		return nil, err
	}
	if !s.limit.allow("like:"+clientIP(r), 120, time.Hour) {
		return nil, errTooMany
	}
	q := `DELETE FROM likes WHERE site_id=? AND item=? AND voter=?`
	if in.On {
		q = `INSERT OR IGNORE INTO likes(site_id,item,voter) VALUES(?,?,?)`
	}
	if _, err := s.st.db.Exec(q, v.ID, in.Item, s.visitor(r)); err != nil {
		return nil, err
	}
	var n int
	err = s.st.db.QueryRow(`SELECT count(*) FROM likes WHERE site_id=? AND item=?`, v.ID, in.Item).Scan(&n)
	return map[string]int{"likes": n}, err
}

// tally reads one number per item.
func (s *Store) tally(q string, args ...any) (map[string]int, error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		out[k] = n
	}
	return out, rows.Err()
}

func (s *Store) Likes(site int64) (map[string]int, error) {
	return s.tally(`SELECT item,count(*) FROM likes WHERE site_id=? GROUP BY item`, site)
}

func (s *Store) Clicks(site int64, since string) (map[string]int, error) {
	return s.tally(`SELECT item,sum(n) FROM stats WHERE site_id=? AND item<>'' AND day>=? GROUP BY item`, site, since)
}

type dayStat struct {
	Day    string `json:"day"`
	Views  int    `json:"views"`
	Clicks int    `json:"clicks"`
}

type itemStat struct {
	Title  string `json:"title"`
	URL    string `json:"url"`
	Clicks int    `json:"clicks"`
	Likes  int    `json:"likes"`
}

// siteStats covers the last 30 days, empty days included.
func (s *Server) siteStats(u *User, r *http.Request) (any, error) {
	v, err := s.own(u, pathID(r))
	if err != nil {
		return nil, err
	}
	now := time.Now().In(china())
	since := now.AddDate(0, 0, -29).Format("2006-01-02")
	views, err := s.st.tally(`SELECT day,sum(n) FROM stats WHERE site_id=? AND item='' AND day>=? GROUP BY day`, v.ID, since)
	if err != nil {
		return nil, err
	}
	clicks, err := s.st.tally(`SELECT day,sum(n) FROM stats WHERE site_id=? AND item<>'' AND day>=? GROUP BY day`, v.ID, since)
	if err != nil {
		return nil, err
	}
	byItem, err := s.st.Clicks(v.ID, since)
	if err != nil {
		return nil, err
	}
	likes, err := s.st.Likes(v.ID)
	if err != nil {
		return nil, err
	}
	days, items := []dayStat{}, []itemStat{}
	for i := 29; i >= 0; i-- {
		d := now.AddDate(0, 0, -i).Format("2006-01-02")
		days = append(days, dayStat{d, views[d], clicks[d]})
	}
	for _, g := range v.Groups {
		for _, it := range g.Items {
			if id := it.IconID(); byItem[id]+likes[id] > 0 {
				items = append(items, itemStat{it.Title, it.URL, byItem[id], likes[id]})
			}
		}
	}
	return map[string]any{"days": days, "items": items}, nil
}

// ---- profile ----

func (s *Server) saveProfile(u *User, r *http.Request) (any, error) {
	var in struct{ Bio, Link string }
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	if in.Link = strings.TrimSpace(in.Link); in.Link != "" {
		it, err := parseLink(in.Link)
		if err != nil {
			return nil, err
		}
		in.Link = it.URL
	}
	u.Bio, u.Link = clip(in.Bio, 160), in.Link
	_, err := s.st.db.Exec(`UPDATE users SET bio=?,link=? WHERE id=?`, u.Bio, u.Link, u.ID)
	return u, err
}

// savePassword keeps this session and signs out all others.
func (s *Server) savePassword(u *User, r *http.Request) (any, error) {
	var in struct{ Old, New string }
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	if !s.limit.allow("login:"+clientIP(r), 10, 10*time.Minute) {
		return nil, errTooMany
	}
	if s.st.CheckLogin(u.Name, in.Old) == nil {
		return nil, bad("原密码不对")
	}
	h, err := hashPassword(u.Name, in.New)
	if err != nil {
		return nil, err
	}
	if _, err := s.st.db.Exec(`UPDATE users SET pass=? WHERE id=?`, h, u.ID); err != nil {
		return nil, err
	}
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return nil, err
	}
	_, err = s.st.db.Exec(`DELETE FROM sessions WHERE user_id=? AND token_hash<>?`, u.ID, sum(c.Value))
	return okReply, err
}
