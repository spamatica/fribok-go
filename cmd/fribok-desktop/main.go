//go:build desktop && linux

// Command fribok-desktop is a prototype that wraps the web UI in a native
// window (WebKitGTK through webview_go). It serves the same handler as
// cmd/fribok, on a random localhost port protected by a per-launch token.
//
// Build (needs libwebkit2gtk-4.1-dev, libgtk-3-dev, gcc, pkg-config):
//
//	go build -tags desktop -o fribok-desktop ./cmd/fribok-desktop
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	webview "github.com/webview/webview_go"

	"fribok/internal/ledger"
	"fribok/internal/web"
)

const cookieName = "fribok_desktop"

func main() {
	runtime.LockOSThread() // GTK must run on the main thread

	dbPath := flag.String("db", "", "SQLite database file (default: per-user data directory)")
	debug := flag.Bool("debug", false, "enable the webview's developer tools")
	flag.Parse()

	dir, err := dataDir()
	if err != nil {
		log.Fatal(err)
	}
	if *dbPath == "" {
		*dbPath = filepath.Join(dir, "fribok.db")
	}

	// One instance per database: two writers on one SQLite file is asking
	// for trouble, and a second window would only confuse.
	lock, err := os.OpenFile(*dbPath+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		log.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		log.Fatalf("Fribok körs redan med databasen %s", *dbPath)
	}

	store, err := ledger.Open(*dbPath)
	if err != nil {
		log.Fatal(err)
	}
	defer store.Close()

	token := randomToken()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{
		Handler:           guard(token, web.New(store).Handler()),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		if err := srv.Serve(ln); err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()

	w := webview.New(*debug)
	defer w.Destroy()
	installNative(w)
	w.SetTitle("Fribok")
	w.SetSize(1280, 860, webview.HintNone)
	w.Navigate(fmt.Sprintf("http://%s/?%s=%s", ln.Addr(), cookieName, token))
	w.Run() // returns when the window is closed

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	srv.Shutdown(ctx)
}

// guard lets only the embedded window through: the first request carries the
// token in the query string and gets a cookie, later requests need the cookie.
// Other local processes and web pages do not know the token.
func guard(token string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get(cookieName) == token {
			http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		if c, err := r.Cookie(cookieName); err != nil || c.Value != token {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func randomToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		log.Fatal(err)
	}
	return hex.EncodeToString(b)
}

// dataDir is $XDG_DATA_HOME/fribok, or ~/.local/share/fribok.
func dataDir() (string, error) {
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".local", "share")
	}
	dir := filepath.Join(base, "fribok")
	return dir, os.MkdirAll(dir, 0o700)
}
