// Package report exports data.
package report

import "strings"

// CSV renders rows as comma-separated values, one line per row.
func CSV(rows [][]string) string {
	var b strings.Builder
	for _, r := range rows {
		b.WriteString(strings.Join(r, ",") + "\n")
	}
	return b.String()
}
