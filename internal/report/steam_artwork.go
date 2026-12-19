package report

import (
	"fmt"
	"strconv"

	"whynet/internal/probe"
	"whynet/locales"
)

type SteamImageRow struct {
	Label  string `json:"label"`
	Local  string `json:"local"`
	Timing string `json:"timing"`
	Online string `json:"online"`
}

func artworkRows(t *locales.Texts, art *probe.SteamArtwork) []SteamImageRow {
	if art == nil {
		return nil
	}
	w := t.App
	duration := func(us int64) string {
		if us <= 0 {
			return "—"
		}
		if us < 10 {
			return t.Decimal("<0.01")
		}
		return t.Decimal(fmt.Sprintf("%.2f", float64(us)/1000))
	}
	row := func(label string, im probe.SteamImage) SteamImageRow {
		r := SteamImageRow{Label: w[label], Local: w["image_"+im.Before] + " → " + w["image_"+im.State]}
		if im.Changed {
			r.Local += " · " + w["image_changed"]
		}
		if im.Width != 0 {
			r.Local += fmt.Sprintf(" · %d × %d", im.Width, im.Height)
		}
		if im.ReadUS > 0 {
			r.Timing = locales.Fill(w["image_timing"], map[string]string{"read": duration(im.ReadUS), "decode": duration(im.DecodeUS)})
		}
		if im.Remote != "" {
			r.Online = w["image_remote"] + " · " + w["image_"+im.Remote]
			if im.Status > 0 {
				r.Online += " · HTTP " + strconv.Itoa(im.Status)
			}
			if im.RemoteMs > 0 {
				r.Online += " · " + strconv.FormatInt(im.RemoteMs, 10) + " " + t.Report["ms"]
			}
		}
		return r
	}
	return []SteamImageRow{row("image_icon", art.Icon), row("image_hero", art.Hero)}
}
