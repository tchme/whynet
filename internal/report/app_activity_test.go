package report

import (
	"strings"
	"testing"
	"time"

	"whynet/internal/probe"
	"whynet/locales"
	"whynet/rules"
)

func TestAppActivityReport(t *testing.T) {
	res := &probe.AppResult{
		Result: probe.Result{Host: "Steam", Started: time.Unix(7000, 0), Mask: map[string]string{"203.0.113.8": "203.0.x.x"}},
		Exe:    "steam.exe", Seconds: 80, UDP: probe.UDPRecording{State: "off"},
		Servers: []*probe.AppServer{{IP: "203.0.113.8", Port: 443, Name: "cdn.steamstatic.com", Content: true, Checked: true, Result: "ok", Conns: 1}},
		Activity: &probe.AppActivity{Profile: "steam", Modules: []string{"Millennium"}, Scanned: 3,
			Steam:     &probe.SteamActivity{Logs: 2, Icons: 3, Heroes: 4, Folders: 8, Before: 7, TLSAtS: []float64{64}},
			Samples:   []probe.AppSample{{AtS: 63, CPU: 126, Thread: 92, Window: "ok", Disk: &probe.DiskRate{Read: 1 << 20}}},
			Marks:     []probe.AppMark{{AtS: 65.7, Samples: 1, CPU: 126, Thread: 92, ThreadProcess: 1, WindowChecks: 1, WebErrors: 1}},
			Processes: []probe.AppProcess{{Number: 1, Exe: "steamwebhelper.exe", PeakCPU: 126, PeakThread: 92, ReadBytes: 1024, WriteBytes: 3 << 20}},
		},
	}
	for _, lang := range []string{"ru", "en"} {
		tx, err := locales.Load(lang)
		if err != nil {
			t.Fatal(err)
		}
		v := rules.Verdict{ID: "app_steam_web", Confidence: "likely"}
		md := AppMarkdown(res, v, tx, true)
		view := AppActivity(tx, res)
		for _, s := range []string{tx.App["activity_title"], tx.App["delay_range"], tx.App["process_cols"], tx.App["steam_scope"],
			tx.AppDiagnoses[v.ID].Title, "203.0.x.x", "cdn.steamstatic.com (" + tx.App["content"] + ")", "Millennium", "steamwebhelper.exe #1",
			tx.Decimal("01:05.7"), "126%", "92%", tx.Decimal("1.0") + " " + tx.App["kib"], view.Marks[0].Events,
			view.Marks[0].Load, view.Modules, `"peak_thread_pct": 92`} {
			if s == "" || !strings.Contains(md, s) {
				t.Errorf("%s missing %q", lang, s)
			}
		}
		for _, bad := range []string{"203.0.113.8", "{host}", "{app.", "{read}", "{total}", "{n}", tx.App["content_missing"]} {
			if strings.Contains(md, bad) {
				t.Errorf("%s report contains %q", lang, bad)
			}
		}
		if len(view.Processes) != 1 || view.Marks[0].Time != tx.Decimal("01:05.7") {
			t.Errorf("%s view %+v", lang, view)
		}
		resWithoutData := &probe.AppResult{Activity: &probe.AppActivity{Partial: true, Profile: "steam", Marks: []probe.AppMark{{AtS: 0.1}}}}
		sparse := AppActivity(tx, resWithoutData)
		text := strings.Join(sparse.Details, " ")
		for _, k := range []string{"steam_unknown", "steam_no_logs", "window_unknown", "modules_unknown", "disk_unknown", "partial", "content_missing"} {
			if !strings.Contains(text, tx.App[k]) {
				t.Errorf("missing %s: %s", k, text)
			}
		}
		if sparse.Marks[0].Load != tx.App["delay_empty"] || strings.Contains(sparse.Marks[0].Events, "TCP") {
			t.Errorf("invented coverage %+v", sparse)
		}
	}
	if AppActivity(nil, &probe.AppResult{}) != nil {
		t.Error("legacy check should have no activity section")
	}
}
