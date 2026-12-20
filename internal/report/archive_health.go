package report

import (
	"strconv"

	"whynet/locales"
)

// Reports may come from other computers. Only read fixed numeric fields.
// Missing samples, an unconfigured family and older versions stay blank.
func (v *ArchiveCard) windowsMetrics(t *locales.Texts, s archiveStep) {
	w, h := t.Tools, t.Health
	num := func(key string, limit int) (int, bool) {
		value, err := strconv.ParseUint(s.Facts["health."+key], 10, 32)
		return int(value), err == nil && value <= uint64(limit)
	}
	add := func(id, label string, value any) {
		v.metric("windows."+id, t.Steps[s.ID].Name+" · "+label, value)
	}
	fraction := func(key, denominator, label string, limit int) {
		n, ok := num(key, limit)
		total, known := num(denominator, limit)
		if ok && known && total != 0 && n <= total {
			add(key, label, ratio(n, total))
		}
	}
	switch s.ID {
	case "health_loss":
		for _, id := range []string{"gateway", "ru", "world"} {
			fraction(id+"_missed", id+"_sent", w[id]+" · "+w["archive_lost"], 12)
		}
	case "health_ping":
		for _, id := range []string{"gateway", "ru", "world"} {
			if n, ok := num(id+"_median_ms", 5000); ok {
				add(id+"_median_ms", w[id]+" · "+h["n_typical"], strconv.Itoa(n)+" "+t.Report["ms"])
				if n, ok := num(id+"_spikes", 12); ok {
					add(id+"_spikes", w[id], n)
				}
			}
		}
	case "health_dns_series":
		fraction("dns_series_ok", "dns_series_requests", h["n_replies"], 20)
	case "health_traffic":
		for _, pair := range [][2]string{{"peak_down_kbps", "receive"}, {"peak_up_kbps", "send"}} {
			if speed, ok := num(pair[0], 1_000_000_000); ok {
				add(pair[0], w[pair[1]], megabits(t, int64(speed)*125))
			}
		}
	case "health_events":
		if n, ok := num("journal_entries", 100000); ok {
			add("journal_entries", w["archive_events"], n)
		}
	case "health_path_mtu":
		for _, id := range []string{"ru", "world"} {
			if n, ok := num("df_"+id, 1500); ok && n > 28 {
				add("df_"+id, w[id]+" · "+h["n_packet"], n)
			}
		}
	case "health_families":
		fraction("tcp4_ok", "tcp_pairs", "IPv4", 3)
		fraction("tcp6_ok", "tcp_pairs", "IPv6", 3)
	case "health_cdn":
		fraction("cdn_ok", "cdn_total", w["stage_ok"], 5)
		if n, ok := num("cdn_steam", 3); ok {
			add("cdn_steam", "Steam", ratio(n, 3))
		}
	}
}
