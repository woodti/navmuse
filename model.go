package main

import (
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Item is one link. Kind picks the card style: web, x or telegram.
type Item struct {
	Kind  string   `json:"kind"`
	URL   string   `json:"url"`
	Title string   `json:"title"`
	Desc  string   `json:"desc"`
	Tags  []string `json:"tags"`
	Pick  bool     `json:"pick,omitempty"` // editor's pick, shown large
}

type Group struct {
	Name  string `json:"name"`
	Items []Item `json:"items"`
}

// Site is one directory. Its JSON form is also the export/import format.
type Site struct {
	ID         int64   `json:"id,omitempty"`
	OwnerID    int64   `json:"-"`
	Owner      string  `json:"owner,omitempty"`
	Slug       string  `json:"slug"`
	Title      string  `json:"title"`
	Desc       string  `json:"desc"`
	Theme      string  `json:"theme"`
	Groups     []Group `json:"groups"`
	Published  bool    `json:"published"`
	OpenSubmit bool    `json:"open_submit"`
	Review     string  `json:"review"` // "", pending, approved, rejected
	Banned     bool    `json:"banned"`
	FromSlug   string  `json:"from_slug"`
	Rev        int64   `json:"rev"`
	Views      int64   `json:"views"`
	Clones     int64   `json:"clones"`
	UpdatedAt  int64   `json:"updated_at"`
}

const maxItems = 1000

var (
	slugRe   = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,38}[a-z0-9])$`)
	xRe      = regexp.MustCompile(`^[A-Za-z0-9_]{1,15}$`)
	tgRe     = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{3,31}$`)
	xNotUser = map[string]bool{"home": true, "i": true, "search": true, "explore": true, "settings": true, "intent": true, "share": true, "hashtag": true, "messages": true, "notifications": true, "login": true, "tos": true, "privacy": true}
	themes   = map[string]bool{"clean": true, "night": true, "paper": true}
)

// Date is when the directory last changed, in China time.
func (s *Site) Date() string {
	return time.Unix(s.UpdatedAt, 0).In(time.FixedZone("CST", 8*3600)).Format("2006年1月2日")
}

// Faces picks up to n items whose icons are ready, for the cover.
func (s *Site) Faces(ready map[string]bool, n int) []Item {
	out := []Item{}
	for _, g := range s.Groups {
		for _, it := range g.Items {
			if len(out) < n && ready[it.IconID()] {
				out = append(out, it)
			}
		}
	}
	return out
}

func (s *Site) Count() (n int) {
	for _, g := range s.Groups {
		n += len(g.Items)
	}
	return
}

// clean validates and normalizes everything a client may send.
func (s *Site) clean() error {
	s.Slug = strings.ToLower(strings.TrimSpace(s.Slug))
	if !slugRe.MatchString(s.Slug) {
		return bad("网址后缀要 2 到 40 位，只能用小写字母、数字和中间的短横线")
	}
	if s.Title = clip(s.Title, 60); s.Title == "" {
		return bad("给导航起个名字")
	}
	s.Desc = clip(s.Desc, 300)
	if !themes[s.Theme] {
		s.Theme = "clean"
	}
	if len(s.Groups) > 60 {
		return bad("分组最多 60 个")
	}
	if s.Count() > maxItems {
		return bad("一个导航最多 1000 条")
	}
	if s.Groups == nil {
		s.Groups = []Group{}
	}
	for i := range s.Groups {
		g := &s.Groups[i]
		if g.Name = clip(g.Name, 40); g.Name == "" {
			g.Name = "未命名分组"
		}
		if g.Items == nil {
			g.Items = []Item{}
		}
		for j := range g.Items {
			it, err := parseLink(g.Items[j].URL)
			if err != nil {
				return err
			}
			old := g.Items[j]
			if t := clip(old.Title, 80); t != "" {
				it.Title = t
			}
			it.Desc, it.Pick = clip(old.Desc, 200), old.Pick
			for _, t := range old.Tags {
				if t = clip(strings.TrimLeft(t, "#"), 16); t != "" && len(it.Tags) < 6 {
					it.Tags = append(it.Tags, t)
				}
			}
			g.Items[j] = it
		}
	}
	return nil
}

// clip collapses whitespace and cuts s to n characters.
func clip(s string, n int) string {
	s = strings.Join(strings.Fields(strings.ToValidUTF8(s, "")), " ")
	if utf8.RuneCountInString(s) > n {
		s = string([]rune(s)[:n])
	}
	return s
}

// parseLink turns "@name", "x.com/name", "t.me/name" or any web address into an Item.
func parseLink(raw string) (Item, error) {
	raw = strings.TrimSpace(raw)
	it := Item{Kind: "web", Tags: []string{}}
	if h, ok := strings.CutPrefix(raw, "@"); ok && xRe.MatchString(h) {
		raw = "https://x.com/" + h
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !strings.Contains(u.Hostname(), ".") || u.User != nil || len(raw) > 1000 || strings.ContainsAny(raw, " \t\r\n") {
		return it, bad("这不是有效的链接：" + clip(raw, 60))
	}
	u.Host = strings.ToLower(u.Host)
	host := strings.TrimPrefix(strings.TrimPrefix(u.Host, "www."), "mobile.")
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	switch host {
	case "x.com", "twitter.com":
		if len(parts) == 1 && xRe.MatchString(parts[0]) && !xNotUser[strings.ToLower(parts[0])] {
			it.Kind, it.URL, it.Title = "x", "https://x.com/"+parts[0], parts[0]
			return it, nil
		}
	case "t.me", "telegram.me":
		if len(parts) == 2 && parts[0] == "s" {
			parts = parts[1:]
		}
		if len(parts) == 1 && tgRe.MatchString(parts[0]) {
			it.Kind, it.URL, it.Title = "telegram", "https://t.me/"+parts[0], parts[0]
			return it, nil
		}
	}
	it.URL, it.Title = u.String(), host
	return it, nil
}

// Handle is what the card shows under the title.
func (it Item) Handle() string {
	u, err := url.Parse(it.URL)
	if err != nil {
		return ""
	}
	if it.Kind != "web" {
		return "@" + strings.Trim(u.Path, "/")
	}
	return strings.TrimPrefix(u.Host, "www.")
}

func (it Item) Initial() string {
	for _, r := range it.Title {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return strings.ToUpper(string(r))
		}
	}
	return "?"
}

func (it Item) IconID() string { return iconID(it.URL) }
