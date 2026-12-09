package routes

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/config"
)

func blockGroup(t *testing.T, shared *config.SharedConfig) *config.RouteGroupSpec {
	t.Helper()
	for i := range shared.RouteGroups {
		if shared.RouteGroups[i].ID == config.GroupBlock {
			return &shared.RouteGroups[i]
		}
	}
	t.Fatal("no block group")
	return nil
}

func targetsOf(lines []ruleLine) map[string][]string {
	out := map[string][]string{}
	for _, l := range lines {
		out[l.Source] = append(out[l.Source], l.Target)
	}
	return out
}

func TestRejectDropTargets(t *testing.T) {
	cases := []struct {
		name       string
		groupDrop  bool
		ruleDrop   bool
		wantRule   string
		wantSvcTgt string
	}{
		{"neither", false, false, "REJECT", "REJECT"},
		{"rule only", false, true, "REJECT-DROP", "REJECT"},
		{"group", true, false, "REJECT-DROP", "REJECT-DROP"},
		{"group and rule", true, true, "REJECT-DROP", "REJECT-DROP"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			shared := config.DefaultShared()
			g := blockGroup(t, &shared)
			g.RejectDrop = tc.groupDrop
			g.Rules = []config.UserRule{{ID: "r1", Text: "tracker.example", Type: "DOMAIN-SUFFIX", Value: "tracker.example", Drop: tc.ruleDrop}}
			if err := shared.Validate(); err != nil {
				t.Fatal(err)
			}
			lines, _, _ := ruleLinesFor(shared, config.NewLocal(), nil, nil, nil)
			got := targetsOf(lines)
			if len(got["user"]) != 1 || got["user"][0] != tc.wantRule {
				t.Fatalf("user rule target = %v, want %s", got["user"], tc.wantRule)
			}
			svc := got["广告与追踪"]
			if len(svc) != 1 || svc[0] != tc.wantSvcTgt {
				t.Fatalf("service target = %v, want %s", svc, tc.wantSvcTgt)
			}
		})
	}
}

func TestRejectDropClearedOutsideRejectGroup(t *testing.T) {
	shared := config.DefaultShared()
	for i := range shared.RouteGroups {
		g := &shared.RouteGroups[i]
		if g.ID == config.GroupDev {
			g.RejectDrop = true
			g.Rules = []config.UserRule{{ID: "r1", Text: "a.example", Type: "DOMAIN-SUFFIX", Value: "a.example", Drop: true}}
		}
	}
	if err := shared.Validate(); err != nil {
		t.Fatal(err)
	}
	dev, _ := shared.GroupByID(config.GroupDev)
	if dev.RejectDrop || dev.Rules[0].Drop {
		t.Fatalf("drop flags survived on a proxy group: %+v", dev)
	}
}

func TestExplainHostReportsRejectDrop(t *testing.T) {
	shared := config.DefaultShared()
	g := blockGroup(t, &shared)
	g.RejectDrop = true
	g.Rules = []config.UserRule{{ID: "r1", Text: "tracker.example", Type: "DOMAIN-SUFFIX", Value: "tracker.example"}}
	if err := shared.Validate(); err != nil {
		t.Fatal(err)
	}
	res := ExplainHost(shared, config.NewLocal(), "x.tracker.example")
	if res.Action != config.ActionReject || res.Outbound != "REJECT-DROP" {
		t.Fatalf("got action=%q outbound=%q", res.Action, res.Outbound)
	}
}

func TestAssetOverrideWinsAndFallsBack(t *testing.T) {
	bundled := t.TempDir()
	override := t.TempDir()
	write := func(dir, name, body string) {
		sub := "rules"
		if strings.HasSuffix(name, ".metadb") {
			sub = "geo"
		}
		p := filepath.Join(dir, sub, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(bundled, "geoip.metadb", "bundled-db")
	for _, svc := range Catalog() {
		for _, a := range svc.Assets {
			write(bundled, a.File, "bundled")
		}
	}
	write(override, "geoip.metadb", "override-db")
	write(override, "geosite-openai.mrs", "override")

	in := CompileInput{
		Shared:            config.DefaultShared(),
		Local:             config.NewLocal(),
		AssetsDir:         bundled,
		AssetsOverrideDir: override,
		WorkDir:           t.TempDir(),
		ControllerAddr:    "127.0.0.1:51321",
		ControllerSecret:  "s",
	}
	if _, err := Compile(in); err != nil {
		t.Fatalf("Compile: %v", err)
	}
	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(in.WorkDir, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := read("geoip.metadb"); got != "override-db" {
		t.Fatalf("metadb = %q, want override", got)
	}
	if got := read("rules/geosite-openai.mrs"); got != "override" {
		t.Fatalf("openai = %q, want override", got)
	}
	if got := read("rules/geosite-github.mrs"); got != "bundled" {
		t.Fatalf("github = %q, want bundled fallback", got)
	}
}
