package main

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS users(id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL UNIQUE COLLATE NOCASE, pass TEXT NOT NULL,
  admin INTEGER NOT NULL DEFAULT 0, banned INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS sessions(token_hash TEXT PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, expires_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS sites(id INTEGER PRIMARY KEY AUTOINCREMENT, owner_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  slug TEXT NOT NULL UNIQUE, title TEXT NOT NULL, descr TEXT NOT NULL, theme TEXT NOT NULL, doc TEXT NOT NULL,
  published INTEGER NOT NULL DEFAULT 0, open_submit INTEGER NOT NULL DEFAULT 0, review TEXT NOT NULL DEFAULT '', banned INTEGER NOT NULL DEFAULT 0,
  from_slug TEXT NOT NULL DEFAULT '', rev INTEGER NOT NULL DEFAULT 1, views INTEGER NOT NULL DEFAULT 0, clones INTEGER NOT NULL DEFAULT 0, updated_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS sites_owner ON sites(owner_id);
CREATE TABLE IF NOT EXISTS submissions(id INTEGER PRIMARY KEY AUTOINCREMENT, site_id INTEGER NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
  url TEXT NOT NULL, title TEXT NOT NULL, descr TEXT NOT NULL, created_at INTEGER NOT NULL, UNIQUE(site_id, url));
CREATE TABLE IF NOT EXISTS reports(id INTEGER PRIMARY KEY AUTOINCREMENT, site_id INTEGER NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
  reason TEXT NOT NULL, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS icons(id TEXT PRIMARY KEY, url TEXT NOT NULL, state INTEGER NOT NULL DEFAULT 0, mime TEXT NOT NULL DEFAULT '', data BLOB, tried_at INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS settings(k TEXT PRIMARY KEY, v TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS likes(site_id INTEGER NOT NULL REFERENCES sites(id) ON DELETE CASCADE, item TEXT NOT NULL, voter TEXT NOT NULL, PRIMARY KEY(site_id,item,voter)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS stats(site_id INTEGER NOT NULL REFERENCES sites(id) ON DELETE CASCADE, day TEXT NOT NULL, item TEXT NOT NULL, n INTEGER NOT NULL, PRIMARY KEY(site_id,day,item)) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS icons_state ON icons(state, tried_at);
`

type Store struct {
	db     *sql.DB
	secret string
}

// Secret keys the anonymous visitor hashes.
func (s *Store) Secret() string { return s.secret }

// addColumn upgrades databases made by older versions.
func addColumn(db *sql.DB, table, col, def string) error {
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM pragma_table_info(?) WHERE name=?`, table, col).Scan(&n); err != nil || n > 0 {
		return err
	}
	_, err := db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + col + ` ` + def)
	return err
}

// Backup writes a consistent copy while the server keeps running.
func (s *Store) Backup(path string) error {
	_, err := s.db.Exec(`VACUUM INTO ?`, path)
	return err
}

func OpenStore(path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(6)
	if _, err := db.Exec(schema); err != nil {
		return nil, err
	}
	for _, c := range []string{"bio", "link"} {
		if err := addColumn(db, "users", c, `TEXT NOT NULL DEFAULT ''`); err != nil {
			return nil, err
		}
	}
	if _, err := db.Exec(`INSERT OR IGNORE INTO settings VALUES('secret',?)`, rand.Text()); err != nil {
		return nil, err
	}
	s := &Store{db: db}
	return s, db.QueryRow(`SELECT v FROM settings WHERE k='secret'`).Scan(&s.secret)
}

func sum(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

func iconID(url string) string { return sum(url)[:20] }

func isUnique(err error) bool { return err != nil && strings.Contains(err.Error(), "UNIQUE") }

// ---- users ----

type User struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Admin  bool   `json:"admin"`
	Banned bool   `json:"-"`
	Bio    string `json:"bio"`
	Link   string `json:"link"`
}

var (
	nameRe    = regexp.MustCompile(`^[A-Za-z0-9_-]{3,24}$`)
	dummyHash = sync1(func() []byte { h, _ := bcrypt.GenerateFromPassword([]byte("no such user"), 12); return h })
)

func hashPassword(name, pass string) (string, error) {
	if !nameRe.MatchString(name) {
		return "", bad("用户名要 3 到 24 位，只能用字母、数字、_ 和 -")
	}
	if len(pass) < 10 || len(pass) > 72 {
		return "", bad("密码长度要在 10 到 72 位之间")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(pass), 12)
	return string(h), err
}

func (s *Store) CreateUser(name, pass string) (*User, error) {
	h, err := hashPassword(name, pass)
	if err != nil {
		return nil, err
	}
	r, err := s.db.Exec(`INSERT INTO users(name,pass,created_at) VALUES(?,?,?)`, name, h, time.Now().Unix())
	if isUnique(err) {
		return nil, bad("这个用户名已经有人用了")
	} else if err != nil {
		return nil, err
	}
	id, _ := r.LastInsertId()
	return &User{ID: id, Name: name}, nil
}

// SetAdmin creates or promotes an account, resets its password and signs it out everywhere.
func (s *Store) SetAdmin(name, pass string) error {
	h, err := hashPassword(name, pass)
	if err != nil {
		return err
	}
	if _, err = s.db.Exec(`INSERT INTO users(name,pass,admin,created_at) VALUES(?,?,1,?) ON CONFLICT(name) DO UPDATE SET pass=excluded.pass, admin=1, banned=0`, name, h, time.Now().Unix()); err != nil {
		return err
	}
	_, err = s.db.Exec(`DELETE FROM sessions WHERE user_id=(SELECT id FROM users WHERE name=?)`, name)
	return err
}

func (s *Store) UserByName(name string) (*User, error) {
	var u User
	return &u, s.db.QueryRow(`SELECT id,name,admin,banned,bio,link FROM users WHERE name=?`, name).Scan(&u.ID, &u.Name, &u.Admin, &u.Banned, &u.Bio, &u.Link)
}

func (s *Store) CheckLogin(name, pass string) *User {
	var u User
	var h string
	if s.db.QueryRow(`SELECT id,name,admin,banned,bio,link,pass FROM users WHERE name=?`, name).Scan(&u.ID, &u.Name, &u.Admin, &u.Banned, &u.Bio, &u.Link, &h) != nil {
		// Spend the same time so the reply does not reveal which names exist.
		_ = bcrypt.CompareHashAndPassword(dummyHash(), []byte(pass))
		return nil
	}
	if bcrypt.CompareHashAndPassword([]byte(h), []byte(pass)) != nil || u.Banned {
		return nil
	}
	return &u
}

const sessionTTL = 30 * 24 * time.Hour

func (s *Store) CreateSession(uid int64) (string, error) {
	tok, now := rand.Text(), time.Now()
	_, _ = s.db.Exec(`DELETE FROM sessions WHERE expires_at<?`, now.Unix())
	_, err := s.db.Exec(`INSERT INTO sessions VALUES(?,?,?)`, sum(tok), uid, now.Add(sessionTTL).Unix())
	return tok, err
}

func (s *Store) SessionUser(tok string) *User {
	var u User
	if s.db.QueryRow(`SELECT u.id,u.name,u.admin,u.bio,u.link FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.token_hash=? AND s.expires_at>? AND u.banned=0`, sum(tok), time.Now().Unix()).Scan(&u.ID, &u.Name, &u.Admin, &u.Bio, &u.Link) != nil {
		return nil
	}
	return &u
}

// ---- sites ----

const siteCols = `s.id,s.owner_id,u.name,s.slug,s.title,s.descr,s.theme,s.doc,s.published,s.open_submit,s.review,s.banned OR u.banned,s.from_slug,s.rev,s.views,s.clones,s.updated_at`

func (s *Store) sites(where string, args ...any) ([]*Site, error) {
	rows, err := s.db.Query(`SELECT `+siteCols+` FROM sites s JOIN users u ON u.id=s.owner_id WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Site{}
	for rows.Next() {
		var v Site
		var doc string
		if err := rows.Scan(&v.ID, &v.OwnerID, &v.Owner, &v.Slug, &v.Title, &v.Desc, &v.Theme, &doc, &v.Published, &v.OpenSubmit, &v.Review, &v.Banned, &v.FromSlug, &v.Rev, &v.Views, &v.Clones, &v.UpdatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(doc), &v.Groups); err != nil {
			return nil, err
		}
		out = append(out, &v)
	}
	return out, rows.Err()
}

func (s *Store) site(where string, args ...any) (*Site, error) {
	l, err := s.sites(where, args...)
	if err != nil {
		return nil, err
	}
	if len(l) == 0 {
		return nil, &httpError{404, "没有找到这个导航"}
	}
	return l[0], nil
}

// PublicSite is a directory anyone with the link may open.
func (s *Store) PublicSite(slug string) (*Site, error) {
	return s.site(`s.slug=? AND s.published=1 AND s.banned=0 AND u.banned=0`, slug)
}

func (s *Store) queueIcons(v *Site) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, g := range v.Groups {
		for _, it := range g.Items {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO icons(id,url) VALUES(?,?)`, it.IconID(), it.URL); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func (s *Store) CreateSite(v *Site) error {
	doc, _ := json.Marshal(v.Groups)
	r, err := s.db.Exec(`INSERT INTO sites(owner_id,slug,title,descr,theme,doc,published,open_submit,review,from_slug,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		v.OwnerID, v.Slug, v.Title, v.Desc, v.Theme, string(doc), v.Published, v.OpenSubmit, v.Review, v.FromSlug, time.Now().Unix())
	if isUnique(err) {
		return bad("这个网址后缀已经被用了，换一个")
	} else if err != nil {
		return err
	}
	v.ID, _ = r.LastInsertId()
	v.Rev = 1
	return s.queueIcons(v)
}

var errStale = &httpError{409, "这个导航在别处改过了，刷新后再改"}

// SaveSite writes v if nobody saved a newer revision since it was loaded.
func (s *Store) SaveSite(v *Site) error {
	doc, _ := json.Marshal(v.Groups)
	r, err := s.db.Exec(`UPDATE sites SET slug=?,title=?,descr=?,theme=?,doc=?,published=?,open_submit=?,rev=rev+1,updated_at=? WHERE id=? AND rev=?`,
		v.Slug, v.Title, v.Desc, v.Theme, string(doc), v.Published, v.OpenSubmit, time.Now().Unix(), v.ID, v.Rev)
	if isUnique(err) {
		return bad("这个网址后缀已经被用了，换一个")
	} else if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return errStale
	}
	v.Rev++
	return s.queueIcons(v)
}

// ReadyIcons reports which of the site's icons can be shown.
func (s *Store) ReadyIcons(v *Site) (map[string]bool, error) {
	ids := []string{}
	for _, g := range v.Groups {
		for _, it := range g.Items {
			ids = append(ids, it.IconID())
		}
	}
	b, _ := json.Marshal(ids)
	rows, err := s.db.Query(`SELECT id FROM icons WHERE state=1 AND id IN (SELECT value FROM json_each(?))`, string(b))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

func notFound(err error) bool {
	var h *httpError
	return errors.Is(err, sql.ErrNoRows) || errors.As(err, &h) && h.code == 404
}
