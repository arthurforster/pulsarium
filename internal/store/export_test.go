package store

import "context"

// Exec changes the database directly.
func (s *Store) Exec(ctx context.Context, query string) error {
	_, err := s.writer.ExecContext(ctx, query)
	return err
}

// CloseIdle closes all connections, as happens after a while without use.
func (s *Store) CloseIdle() {
	s.writer.SetMaxIdleConns(0)
	s.reader.SetMaxIdleConns(0)
}
