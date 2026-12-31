// Command navmuse hosts link directories that people build, share and copy.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

var version = "dev"

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve()
	case "set-admin":
		err = setAdmin(os.Args[2:])
	case "import":
		err = importFile(os.Args[2:])
	case "backup":
		err = backup(os.Args[2:])
	case "version":
		fmt.Println("navmuse", version)
	default:
		err = errors.New("用法：navmuse [serve | set-admin --username NAME | import --owner NAME FILE.json | backup FILE | version]")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "错误：", err)
		os.Exit(1)
	}
}

// sourceURL is the footer's source link. Set NAVMUSE_SOURCE to your fork, or to "none" to hide it.
func sourceURL() string {
	if v := env("NAVMUSE_SOURCE", "https://github.com/woodti/navmuse"); v != "none" {
		return v
	}
	return ""
}

func openDB() (*Store, error) {
	p := env("NAVMUSE_DB", "data/navmuse.db")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return nil, err
	}
	return OpenStore(p)
}

// setAdmin reads the password from stdin so it stays out of process lists.
func setAdmin(args []string) error {
	fs := flag.NewFlagSet("set-admin", flag.ExitOnError)
	user := fs.String("username", "admin", "管理员账号")
	_ = fs.Parse(args)
	fmt.Fprint(os.Stderr, "密码（至少 10 位）：")
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	st, err := openDB()
	if err != nil {
		return err
	}
	if err := st.SetAdmin(*user, strings.TrimRight(line, "\r\n")); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "管理员已设置")
	return nil
}

// importFile publishes a directory from an exported JSON file.
func importFile(args []string) error {
	fs := flag.NewFlagSet("import", flag.ExitOnError)
	owner := fs.String("owner", "admin", "归属账号")
	_ = fs.Parse(args)
	b, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		return err
	}
	var in Site
	if err := json.Unmarshal(b, &in); err != nil {
		return err
	}
	st, err := openDB()
	if err != nil {
		return err
	}
	u, err := st.UserByName(*owner)
	if err != nil {
		return fmt.Errorf("没有账号 %s，先运行 set-admin", *owner)
	}
	in.OwnerID, in.Published = u.ID, true
	if u.Admin {
		in.Review = "approved"
	}
	if err := in.clean(); err != nil {
		return err
	}
	if err := st.CreateSite(&in); err != nil {
		return err
	}
	fmt.Printf("已导入 /s/%s，共 %d 条\n", in.Slug, in.Count())
	return nil
}

// backup copies the database to a new file, safely while the server runs.
func backup(args []string) error {
	if len(args) != 1 {
		return errors.New("用法：navmuse backup FILE")
	}
	st, err := openDB()
	if err != nil {
		return err
	}
	return st.Backup(args[0])
}

func serve() error {
	st, err := openDB()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	s := NewServer(st, Config{
		BaseURL:        strings.TrimRight(env("NAVMUSE_URL", "http://127.0.0.1:8798"), "/"),
		Signup:         os.Getenv("NAVMUSE_SIGNUP") == "open",
		InsecureCookie: os.Getenv("NAVMUSE_INSECURE_COOKIE") == "1",
		Source:         sourceURL(),
		Fetch:          env("NAVMUSE_FETCH", "1") == "1",
	})
	if s.cfg.Fetch {
		go s.iconWorker(ctx)
	}
	srv := &http.Server{Addr: env("NAVMUSE_ADDR", "127.0.0.1:8798"), Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 2 * time.Minute}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
	}()
	log.Printf("navmuse %s listening on %s", version, srv.Addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
