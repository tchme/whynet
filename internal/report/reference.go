package report

import (
	"strconv"
	"strings"
	"whynet/internal/health"
	"whynet/locales"
)

func ReferenceTable(t *locales.Texts, d *health.Comparison, local bool) *AppTable {
	if d == nil {
		return nil
	}
	h := t.Health
	v := &AppTable{Title: h["ref_title"], Note: h["ref_note"], Columns: []string{h["ref_field"], h["ref_before"], h["ref_after"], h["ref_detail"]}}
	v.Summary = []string{locales.Fill(h["ref_date"], map[string]string{"at": d.At.Format("02.01.2006 15:04:05"), "n": strconv.Itoa(len(d.Changes))})}
	for _, x := range d.Changes {
		format := func(value, detail string) string {
			if local && detail != "" {
				return detail
			}
			if label := h["ref_value_"+value]; label != "" {
				return label
			}
			return orDash(value)
		}
		desc := h["ref_changed"]
		if x.Added+x.Removed > 0 && (x.Key == "hosts" || x.Key == "routes" || x.Key == "vpn" || x.Key == "gateways" || x.Key == "dns") {
			desc = locales.Fill(h["ref_counts"], map[string]string{"plus": strconv.Itoa(x.Added), "minus": strconv.Itoa(x.Removed)})
		} else if x.Before == x.After {
			desc = h["ref_other"]
		}
		v.Rows = append(v.Rows, []string{h["ref_"+x.Key], format(x.Before, x.OldLabel), format(x.After, x.NewLabel), desc})
	}
	var missing []string
	for _, k := range d.Unavailable {
		missing = append(missing, h["ref_"+k])
	}
	if len(missing) > 0 {
		v.Summary = append(v.Summary, locales.Fill(h["ref_missing"], map[string]string{"list": strings.Join(missing, ", ")}))
	}
	return v
}
