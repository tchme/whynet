package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"time"

	"whynet/internal/live"
	"whynet/internal/probe"
	"whynet/internal/report"
	"whynet/internal/rulepack"
	"whynet/locales"
	"whynet/rules"
)

// runApp is the app check from the console: pick the program by name or PID, record its TCP
// connections (and with withUDP its UDP, admin rights) for dur (Ctrl+C ends early), check its
// servers, print the verdict.
func runApp(target string, dur time.Duration, withUDP, asJSON, save, hide bool) error {
	store, markers, err := rulepack.Open()
	if err != nil {
		return err
	}
	rs := store.Load(time.Now()).App
	t, err := locales.Load(*language)
	if err != nil {
		return err
	}
	list, err := probe.ListPrograms(markers.Browsers)
	if err != nil {
		return err
	}
	var prog *probe.Program
	if target != "" {
		if prog, err = probe.FindProgram(target, markers.Browsers); err != nil {
			return err
		}
	}
	if prog == nil {
		if target != "" {
			fmt.Println(locales.Fill(t.App["not_running"], map[string]string{"name": target}))
		}
		fmt.Println(t.App["running"])
		for _, p := range list {
			fmt.Printf("  %-28s %d\n", p.Exe, p.Conns)
		}
		if target != "" {
			os.Exit(1)
		}
		return nil
	}
	if prog.Browser {
		return errors.New(locales.Fill(t.App["browser"], map[string]string{"name": prog.Name}))
	}

	stop, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	udp := probe.UDPRecording{State: "off"}
	var udpRec *probe.UDPRecorder
	stopUDP := func() probe.UDPRecording { return udp }
	if withUDP {
		udpRec, stopUDP = probe.StartUDP()
	}
	ctx, cancelRec := context.WithTimeout(stop, dur)
	defer cancelRec()
	if !asJSON {
		fmt.Println(locales.Fill(t.App["recording"], map[string]string{"name": prog.Name, "seconds": strconv.Itoa(int(dur.Seconds()))}))
	}
	start := time.Now()
	progress := func(s []probe.AppServer) {
		if asJSON {
			return
		}
		conns, cut, stuck := 0, 0, 0
		for _, x := range s {
			conns, cut, stuck = conns+x.Conns, cut+x.Cut, stuck+x.Stuck
		}
		secs := int(time.Since(start).Seconds())
		fmt.Println(locales.Fill(t.App["progress"], map[string]string{"time": fmt.Sprintf("%d:%02d", secs/60, secs%60),
			"servers": strconv.Itoa(len(s)), "conns": strconv.Itoa(conns), "cut": strconv.Itoa(cut), "stuck": strconv.Itoa(stuck)}))
	}
	marks := probe.NewAppMarks()
	hot := live.ListenAppHotkey(func() {
		if n := marks.Mark(); n > 0 && !asJSON {
			fmt.Println(locales.Fill(t.App["mark_count"], map[string]string{"n": strconv.Itoa(n)}))
		}
	})
	recording, err := probe.RecordApp(ctx, prog.Exe, markers.Browsers, udpRec, marks, nil, progress)
	hot.Close()
	udp = stopUDP()
	if err == probe.ErrTCPTable {
		return fmt.Errorf("%s", t.App["tcp_unavailable"])
	}
	if err != nil {
		return err
	}
	if withUDP && udp.State != "recorded" && !asJSON {
		fmt.Println("UDP:", udp.State, udp.Error)
	}
	env := probe.DefaultEnv(markers)
	env.Echo = live.Ping

	checkCtx, cancelCheck := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancelCheck()
	onStep := func(s probe.Step) {
		if !asJSON {
			fmt.Printf("%s %s%s\n", t.Status[s.Status], t.Steps[s.ID].Name, report.StepTime(t, s))
		}
	}
	res := recording.Check(checkCtx, env, prog.Exe, udp, probe.DNSCacheNames(), onStep)
	v := rules.Match(rs, res.Facts())

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(map[string]any{"verdict": v, "check": res}); err != nil {
			return err
		}
	} else {
		d := t.AppDiagnoses[v.ID]
		facts := res.Facts()
		fmt.Printf("\n%s (%s)\n%s\n→ %s\n", d.Title, t.Confidence[v.Confidence], locales.Fill(d.Explain, facts), locales.Fill(d.Advice, facts))
		if v := report.AppActivity(t, res); v != nil {
			fmt.Println("\n" + t.App["activity_title"])
			if v.Modules != "" {
				fmt.Println(v.Modules)
			}
			for _, line := range v.Details {
				fmt.Println(line)
			}
			if len(v.Marks) > 0 {
				fmt.Println(t.App["delay_range"])
			}
			for _, mark := range v.Marks {
				fmt.Println(mark.Time, mark.Events, mark.Load)
			}
			if len(v.Processes) > 0 {
				fmt.Println(t.App["process_note"])
				fmt.Println(t.App["process_cols"])
			}
			for _, p := range v.Processes {
				fmt.Printf("| %s | %s | %s | %s | %s |\n", p.Name, p.CPU, p.Thread, p.Read, p.Write)
			}
		}
	}
	if save {
		return saveReport(report.AppFileName(res), report.AppMarkdown(res, v, t, hide))
	}
	return nil
}
