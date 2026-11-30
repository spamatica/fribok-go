package ledger

import (
	"context"
	"path/filepath"
	"testing"
)

func TestBackup(t *testing.T) {
	ctx := context.Background()
	s, cid, fy := neBooks(t)
	path := filepath.Join(t.TempDir(), "copy.db")
	if err := s.Backup(ctx, path); err != nil {
		t.Fatal(err)
	}
	if err := s.Backup(ctx, path); err == nil {
		t.Errorf("backup over an existing file succeeded")
	}
	b, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	c, err := b.Company(ctx, cid)
	if err != nil || c.Type != "E" {
		t.Fatalf("company in the copy: %+v, %v", c, err)
	}
	r, err := b.NEReport(ctx, cid, fy.ID)
	if err != nil || r.Result != 1005_00 {
		t.Errorf("result in the copy: %v, %v", r.Result, err)
	}
}
