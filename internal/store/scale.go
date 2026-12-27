package store

import (
	"context"
	"strings"
)

const scaleSource = "scale:"

// Scale is a scale in Xiaomi Home. Its source tells where to ask for data.
type Scale struct{ Region, ID, Model string }

// Source returns the ID of the source, which is also the name of the stream.
func (s Scale) Source() string { return scaleSource + s.Region + ":" + s.ID }

// IsScale reports whether the source belongs to a scale.
func IsScale(source string) bool {
	return strings.HasPrefix(source, AccountPrefix(AccountOf(source))+scaleSource)
}

// Scales returns the known scales of an account.
func (s *Store) Scales(ctx context.Context, account string) ([]Scale, error) {
	prefix := AccountPrefix(account) + scaleSource
	rows, err := s.reader.QueryContext(ctx, "SELECT substr(sid, ?), model FROM source WHERE substr(sid, 1, ?)=? ORDER BY sid",
		len(prefix)+1, len(prefix), prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var scales []Scale
	for rows.Next() {
		var name, model string
		if err := rows.Scan(&name, &model); err != nil {
			return nil, err
		}
		region, id, _ := strings.Cut(name, ":")
		scales = append(scales, Scale{Region: region, ID: id, Model: model})
	}
	return scales, rows.Err()
}
