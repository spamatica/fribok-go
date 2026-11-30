package ledger

import "context"

// Backup writes a consistent copy of the whole database to path, which must
// not exist yet. The copy is an ordinary database file: open it with Open (or
// start the server with -db pointing at it) to restore.
func (s *Store) Backup(ctx context.Context, path string) error {
	_, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, path)
	return err
}
