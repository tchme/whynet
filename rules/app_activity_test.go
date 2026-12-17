package rules_test

import (
	"crypto/x509"
	"testing"
	"time"

	"whynet/internal/probe"
	"whynet/rules"
)

func TestAppActivityLab(t *testing.T) {
	good := serve(t, 200, "ok")
	pool := x509.NewCertPool()
	pool.AddCert(good.Certificate())
	l := &lab{pool: pool, routes: map[string]string{"203.0.113.1:443": good.Listener.Addr().String()}}
	env := l.env(nil, nil, nil, nil)
	rs, err := rules.LoadApp()
	if err != nil {
		t.Fatal(err)
	}
	marked := []probe.AppMark{{AtS: 18}}
	busy := probe.AppSample{AtS: 15, CPU: 245, Thread: 99, Window: "ok"}
	slow := []probe.AppSample{{AtS: 10, Window: "timeout"}, {AtS: 11, Window: "timeout", Repeated: true}}
	for _, tc := range []struct {
		label   string
		marks   []probe.AppMark
		samples []probe.AppSample
		errors  []float64
		want    string
	}{
		{"busy thread with overlay", nil, []probe.AppSample{busy}, []float64{15}, "app_ok"},
		{"CPU and overlay near delay", marked, []probe.AppSample{busy}, nil, "app_delay_unclear"},
		{"single timeout", marked, slow[:1], nil, "app_delay_unclear"},
		{"consecutive timeouts", marked, slow, nil, "app_window_slow"},
		{"unmarked timeouts", nil, slow, nil, "app_window_slow"},
		{"old timeout", []probe.AppMark{{AtS: 30}}, slow, nil, "app_delay_unclear"},
		{"web log", marked, []probe.AppSample{busy}, []float64{10}, "app_steam_web"},
		{"old web entry", marked, []probe.AppSample{busy}, []float64{1}, "app_delay_unclear"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			a := &probe.AppActivity{Profile: "steam", Samples: tc.samples, Modules: []string{"Millennium"},
				Marks: append([]probe.AppMark(nil), tc.marks...), Steam: &probe.SteamActivity{Logs: 2, NetworkAtS: tc.errors, Icons: 3, Heroes: 2, Before: 5}}
			rec := probe.AppRecording{Started: time.Unix(1234, 0), Duration: 35 * time.Second, Activity: a,
				Servers: []*probe.AppServer{{IP: "203.0.113.1", Port: 443, Conns: 2, Open: 2}}}
			res := rec.Check(t.Context(), env, "steam.exe", probe.UDPRecording{State: "off"}, nil, nil)
			if v := rules.Match(rs, res.Facts()); v.ID != tc.want || res.Started != rec.Started || res.Seconds != 35 {
				t.Fatalf("want %s, got %+v, facts %v", tc.want, v, res.Facts())
			}
		})
	}
}
