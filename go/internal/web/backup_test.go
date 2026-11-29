package web

import (
	"net/http"
	"strings"
	"testing"
)

func TestBackupDownload(t *testing.T) {
	c := newClient(t)
	c.importSmall()
	req, _ := http.NewRequest("GET", c.base+"/backup", nil)
	code, body, hdr := c.do(req)
	if code != 200 || !strings.HasPrefix(body, "SQLite format 3\x00") {
		t.Fatalf("status %d, body starts %q", code, body[:min(len(body), 16)])
	}
	if cd := hdr.Get("Content-Disposition"); !strings.Contains(cd, `filename="fribok-`) {
		t.Errorf("Content-Disposition %q", cd)
	}
	if _, page := c.get("/"); !strings.Contains(page, `href="/backup"`) {
		t.Errorf("no backup link on the start page")
	}
}
