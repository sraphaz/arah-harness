// Package report exports data.
package report

import (
	"encoding/csv"
	"strings"
)

// CSV renders rows as comma-separated values, one line per row.
func CSV(rows [][]string) string {
	var b strings.Builder
	w := csv.NewWriter(&b)
	for _, r := range rows {
		row := make([]string, len(r))
		for i, f := range r {
			if f != "" && strings.ContainsRune("=+-@", rune(f[0])) {
				f = "'" + f
			}
			row[i] = f
		}
		_ = w.Write(row)
	}
	w.Flush()
	return b.String()
}
