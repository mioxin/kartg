package gateway

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPeriodEndAdjacentDays(t *testing.T) {
	midnight := time.Date(2024, time.March, 1, 0, 0, 0, 0, time.UTC)
	export := newRefillsDayFixture(t, map[string]time.Time{
		"late": midnight.Add(-500 * time.Microsecond),
		"last": midnight.Add(-time.Nanosecond),
		"next": midnight,
	})
	for _, tc := range []struct {
		day string
		ids []string
	}{
		{"2024-02-29", []string{"late", "last"}},
		{"2024-03-01", []string{"next"}},
	} {
		t.Run(tc.day, func(t *testing.T) {
			rows := export(t, tc.day)
			require.GreaterOrEqual(t, len(rows), 2)
			var ids []string
			// Первая строка содержит заголовок, последняя — итог или сообщение о пустом периоде.
			for _, row := range rows[1 : len(rows)-1] {
				require.Len(t, row, 6)
				require.Equal(t, "1", row[3])
				ids = append(ids, row[1])
			}
			require.ElementsMatch(t, tc.ids, ids)
		})
	}
}
