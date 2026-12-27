package phone

import (
	"errors"
	"time"

	"github.com/arthurforster/pulsarium/internal/health"
)

// ParseAll runs every parser on a record. Only unreadable records may fail.
func ParseAll(raw []byte) error {
	r, err := parseRecord(raw)
	if err != nil {
		return nil //nolint:nilerr // Not an object.
	}
	_, err1 := r.sleep(time.UTC)
	_, err2 := r.workout(time.UTC)
	errs := []error{err1, err2}
	for kind := range metrics {
		_, err := r.samples(kind, time.UTC)
		errs = append(errs, err)
	}
	for _, err := range errs {
		if err != nil && !errors.Is(err, health.ErrUnreadable) {
			return err
		}
	}
	return nil
}
