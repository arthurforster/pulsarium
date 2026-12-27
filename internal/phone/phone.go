package phone

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"sync/atomic"
	"time"

	"github.com/arthurforster/pulsarium/internal/auth"
	"github.com/arthurforster/pulsarium/internal/health"
	"github.com/arthurforster/pulsarium/internal/store"
)

const (
	maxUpload     = 16 << 20 // Twice of what the app usually sends at most. It splits larger ones.
	uploadTimeout = time.Minute
	uploadPurpose = "upload" // of the key that can add data but not read any
	// backupAge is a day more than the interval of the weekly sync, which writes
	// the backups if a Xiaomi account is configured.
	backupAge = 8 * 24 * time.Hour
)

// Service receives the uploads of one person and helps to connect phones.
type Service struct {
	store      *store.Store
	loc        *time.Location
	keys       auth.Keys
	backupKeep int
	now        func() time.Time

	contact atomic.Int64 // Unix time of the last upload since the start, tests included
}

// New returns a Service.
func New(st *store.Store, loc *time.Location, keys auth.Keys, backupKeep int, now func() time.Time) *Service {
	return &Service{store: st, loc: loc, keys: keys, backupKeep: backupKeep, now: now}
}

// LastContact returns the time of the last upload since the start of the service.
// Unlike the database it includes the test button of the app.
func (s *Service) LastContact() int64 { return s.contact.Load() }

// Accepts reports whether the request has the key for uploads.
func (s *Service) Accepts(r *http.Request) bool {
	return s.keys.MatchesKey(r.Header.Get(keyHeader), uploadPurpose)
}

// Upload stores the data of a request that Accepts allows. Uploads must not
// overlap, which limits the memory.
func (s *Service) Upload(w http.ResponseWriter, r *http.Request) {
	// Phones can be slow. A failure only means that the usual limits stay.
	control := http.NewResponseController(w)
	_ = control.SetReadDeadline(time.Now().Add(uploadTimeout))
	_ = control.SetWriteDeadline(time.Now().Add(2 * uploadTimeout))

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxUpload))
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		http.Error(w, "upload too large", http.StatusRequestEntityTooLarge)
		return
	}
	var records map[string]json.RawMessage
	if err != nil || json.Unmarshal(body, &records) != nil || records == nil {
		http.Error(w, "not a JSON object", http.StatusBadRequest)
		return
	}
	// The test button of the app sends invented values.
	if string(records["test"]) == "true" {
		s.contact.Store(s.now().Unix())
		w.WriteHeader(http.StatusNoContent)
		return
	}
	changed, err := s.save(r.Context(), records)
	if err != nil {
		slog.Error("cannot store an upload", "error", err)
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	s.contact.Store(s.now().Unix())
	slog.Info("upload stored", "bytes", len(body), "changed", changed)
	s.maintain(context.WithoutCancel(r.Context()))
	w.WriteHeader(http.StatusNoContent)
}

// save stores an upload completely or not at all, apart from very large ones.
func (s *Service) save(ctx context.Context, upload map[string]json.RawMessage) (changed int64, err error) {
	b := &batch{Batch: s.store.NewBatch(""), loc: s.loc, sources: map[source]bool{}}
	defer func() {
		if err != nil {
			err = errors.Join(err, b.Rollback())
		}
	}()
	known := kinds()
	for kind, raw := range upload {
		switch kind {
		case "timestamp", "app_version", "timezone", "test", "deleted":
			continue
		}
		if !slices.Contains(known, kind) {
			if err := b.PutUnmapped(ctx, "phone", kind); err != nil {
				return 0, err
			}
			continue
		}
		unreadable, err := b.put(ctx, kind, raw)
		if err != nil {
			return 0, err
		}
		if err := b.StreamDone(ctx, store.PhoneStream+kind, s.now(), s.now(), unreadable); err != nil {
			return 0, err
		}
	}
	return b.Changed(), b.Commit()
}

// maintain does what follows a sync with the Xiaomi cloud, too.
func (s *Service) maintain(ctx context.Context) {
	if last, err := s.store.LastBackup(s.loc); err != nil {
		slog.Error("cannot find the last backup", "error", err)
	} else if s.backupKeep > 0 && s.now().Sub(last) > backupAge {
		if _, err := s.store.Backup(ctx, s.backupKeep, s.now().In(s.loc)); err != nil {
			slog.Error("backup failed", "error", err)
		}
	}
	if err := s.store.Checkpoint(ctx); err != nil {
		slog.Warn("checkpoint failed", "error", err)
	}
}

type batch struct {
	*store.Batch
	loc     *time.Location
	sources map[source]bool // already stored
}

// put stores all records of a kind and counts the unreadable ones.
func (b *batch) put(ctx context.Context, kind string, raw json.RawMessage) (unreadable int, err error) {
	var records []json.RawMessage
	if json.Unmarshal(raw, &records) != nil {
		unreadable++ // There are no records then.
	}
	var nights []health.Sleep
	for _, raw := range records {
		r, err := parseRecord(raw)
		if err == nil {
			err = b.putRecord(ctx, kind, r, &nights)
		}
		if errors.Is(err, health.ErrUnreadable) {
			unreadable++
		} else if err != nil {
			return unreadable, err
		}
	}
	for _, night := range health.DropOlderVersions(nights) {
		if err := b.PutSleep(ctx, night); err != nil {
			return unreadable, err
		}
	}
	return unreadable, nil
}

func (b *batch) putRecord(ctx context.Context, kind string, r record, nights *[]health.Sleep) error {
	if src := r.source(); !b.sources[src] {
		if err := b.PutSource(ctx, src.id, src.name, src.model); err != nil {
			return err
		}
		b.sources[src] = true
	}
	switch kind {
	case "sleep":
		night, err := r.sleep(b.loc)
		if err == nil {
			*nights = append(*nights, night)
		}
		return err
	case "exercise":
		workout, err := r.workout(b.loc)
		if err != nil {
			return err
		}
		return b.PutWorkout(ctx, workout)
	}
	samples, err := r.samples(kind, b.loc)
	if err != nil {
		return err
	}
	for _, sample := range samples {
		if err := b.PutSample(ctx, sample); err != nil {
			return err
		}
	}
	return nil
}
