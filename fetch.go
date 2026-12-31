package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

// sync1 is sync.OnceValue under a short name.
func sync1[T any](f func() T) func() T { return sync.OnceValue(f) }

var errBlockedAddr = errors.New("不允许访问内网地址")

var blockedNets = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("2002::/16"),
}

func publicAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() {
		return false
	}
	for _, n := range blockedNets {
		if n.Contains(ip) {
			return false
		}
	}
	return true
}

// guardDial runs after DNS resolution, so a name that resolves to an internal address is refused too.
func guardDial(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil || !publicAddr(ap.Addr()) || (ap.Port() != 80 && ap.Port() != 443) {
		return errBlockedAddr
	}
	return nil
}

// newFetchClient is for addresses users type in: public hosts only, no proxy, few redirects.
func newFetchClient() *http.Client {
	return &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			DialContext:         (&net.Dialer{Timeout: 5 * time.Second, Control: guardDial}).DialContext,
			TLSHandshakeTimeout: 5 * time.Second, MaxIdleConns: 10, IdleConnTimeout: 30 * time.Second,
		},
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= 4 || (r.URL.Scheme != "http" && r.URL.Scheme != "https") {
				return errors.New("跳转太多")
			}
			return nil
		},
	}
}

type statusError int

func (e statusError) Error() string { return fmt.Sprintf("HTTP %d", int(e)) }

func (s *Server) get(ctx context.Context, u string, max int64) ([]byte, string, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, "", nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; navmuse/1.0)")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	res, err := s.client.Do(req)
	if err != nil {
		return nil, "", nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, "", nil, statusError(res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, max))
	return b, res.Header.Get("Content-Type"), res.Request.URL, err
}

type pageMeta struct{ title, desc, image, icon string }

func (s *Server) pageMeta(ctx context.Context, u string) (m pageMeta, err error) {
	b, ct, final, err := s.get(ctx, u, 1<<20)
	if err != nil {
		return m, err
	}
	rd, err := charset.NewReader(bytes.NewReader(b), ct)
	if err != nil {
		return m, err
	}
	m = parseMeta(rd)
	abs := func(ref string) string {
		if ref == "" {
			return ""
		}
		if r, err := final.Parse(ref); err == nil {
			return r.String()
		}
		return ""
	}
	m.image, m.icon = abs(m.image), abs(m.icon)
	if m.icon == "" {
		m.icon = abs("/favicon.ico")
	}
	return m, nil
}

func parseMeta(r io.Reader) (m pageMeta) {
	z := html.NewTokenizer(r)
	iconRank, ogTitle, ogDesc := 0, "", ""
	defer func() {
		if ogTitle != "" {
			m.title = ogTitle
		}
		if m.desc == "" {
			m.desc = ogDesc
		}
	}()
	for {
		switch z.Next() {
		case html.ErrorToken:
			return
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			a := map[string]string{}
			for _, x := range t.Attr {
				a[strings.ToLower(x.Key)] = x.Val
			}
			switch t.Data {
			case "title":
				if m.title == "" && z.Next() == html.TextToken {
					m.title = z.Token().Data
				}
			case "meta":
				switch strings.ToLower(a["name"] + a["property"]) {
				case "description":
					m.desc = a["content"]
				case "og:title":
					ogTitle = a["content"]
				case "og:description":
					ogDesc = a["content"]
				case "og:image":
					m.image = a["content"]
				}
			case "link":
				rel, rank := " "+strings.ToLower(a["rel"])+" ", 0
				if strings.Contains(a["href"], ".svg") || strings.Contains(a["type"], "svg") {
					continue // SVG can carry scripts, so it is never stored
				}
				if strings.Contains(rel, " apple-touch-icon ") {
					rank = 2
				} else if strings.Contains(rel, " icon ") {
					rank = 1
				}
				if rank > iconRank {
					iconRank, m.icon = rank, a["href"]
				}
			case "body":
				return
			}
		}
	}
}

// lookup fills in what can be learned about a pasted link. Not learning anything is not an error.
func (s *Server) lookup(ctx context.Context, raw string) (Item, error) {
	it, err := parseLink(raw)
	if err != nil || !s.cfg.Fetch {
		return it, err
	}
	if it.Kind == "x" {
		// X only tells us whether the account exists.
		_, _, _, err := s.get(ctx, "https://publish.twitter.com/oembed?url="+url.QueryEscape("https://twitter.com/"+it.Handle()[1:]), 1<<16)
		if err == statusError(404) {
			return it, bad("X 上没有找到 " + it.Handle())
		}
		return it, nil
	}
	m, err := s.pageMeta(ctx, it.URL)
	if errors.Is(err, errBlockedAddr) {
		return it, bad(errBlockedAddr.Error())
	}
	if err != nil {
		return it, nil
	}
	if it.Kind == "telegram" && strings.HasPrefix(m.title, "Telegram: Contact") {
		return it, nil
	}
	if t := clip(m.title, 80); t != "" {
		it.Title = t
	}
	it.Desc = clip(m.desc, 200)
	return it, nil
}

// ---- icons ----

var iconTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true, "image/x-icon": true}

func (s *Server) fetchIcon(ctx context.Context, page string) ([]byte, string, error) {
	it, err := parseLink(page)
	if err != nil {
		return nil, "", err
	}
	var src string
	if it.Kind == "x" {
		src = "https://unavatar.io/x/" + it.Handle()[1:] + "?fallback=false"
	} else {
		m, err := s.pageMeta(ctx, it.URL)
		if err != nil {
			return nil, "", err
		}
		if src = m.icon; it.Kind == "telegram" {
			src = m.image
		}
	}
	b, _, _, err := s.get(ctx, src, 512<<10)
	if err != nil {
		return nil, "", err
	}
	mime := http.DetectContentType(b)
	if !iconTypes[mime] || len(b) == 512<<10 {
		return nil, "", errors.New("不是可用的图标")
	}
	return b, mime, nil
}

// iconWorker fetches one icon at a time and backs off when a source says to slow down.
func (s *Server) iconWorker(ctx context.Context) {
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	var pauseX time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		now := time.Now()
		q := `SELECT id,url FROM icons WHERE (state=0 OR (state=2 AND tried_at<?))`
		if now.Before(pauseX) {
			q += ` AND url NOT LIKE 'https://x.com/%'`
		}
		var id, u string
		if s.st.db.QueryRow(q+` ORDER BY state,tried_at LIMIT 1`, now.Add(-7*24*time.Hour).Unix()).Scan(&id, &u) != nil {
			continue
		}
		c, cancel := context.WithTimeout(ctx, 20*time.Second)
		b, mime, err := s.fetchIcon(c, u)
		cancel()
		var code statusError
		if strings.HasPrefix(u, "https://x.com/") && errors.As(err, &code) && (code == 403 || code == 429) {
			log.Printf("头像来源限流（%v），一小时后再试", err)
			pauseX = now.Add(time.Hour)
			continue
		}
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			_, _ = s.st.db.Exec(`UPDATE icons SET state=2,tried_at=? WHERE id=?`, now.Unix(), id)
			continue
		}
		if _, err := s.st.db.Exec(`UPDATE icons SET state=1,mime=?,data=?,tried_at=? WHERE id=?`, mime, b, now.Unix(), id); err != nil {
			log.Print("保存图标失败：", err)
		}
	}
}
