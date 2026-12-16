package report

import (
	"strconv"

	"whynet/internal/second"
	"whynet/locales"
)

// SecondText is evidence about one root request, independent of the local verdict.
func SecondText(o second.Observation, t *locales.Texts) string {
	return locales.Fill(t.UI["second_"+o.Outcome], map[string]string{
		"host": o.Host, "at": o.At.UTC().Format("2006-01-02 15:04:05 UTC"),
		"code": strconv.Itoa(o.Code), "ms": strconv.FormatInt(o.Ms, 10),
	}) + " " + t.UI["second_limit"]
}
