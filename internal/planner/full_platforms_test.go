package planner

import (
	"errors"
	"strings"
	"testing"

	"github.com/keeldock-platform/ci-kit/internal/catalog"
)

func platformsOf(r Result) map[string]int {
	out := map[string]int{}
	for _, i := range r.Selected {
		out[i.Platform]++
	}
	return out
}

func TestFullFallbackKeepsRequestedPlatforms(t *testing.T) {
	units := []catalog.Unit{feature("plugin-alpha", "alpha"), feature("plugin-beta", "beta")}
	cases := []struct {
		name      string
		changed   []string
		opts      Options
		total     int
		platforms map[string]int
		fallback  bool
		limited   bool
	}{
		{"high risk, feedback, one platform", []string{"package-lock.json"},
			Options{Platforms: []string{"linux-debian"}}, 4,
			map[string]int{"linux-debian": 4}, true, true},
		{"high risk, feedback, two platforms", []string{"package-lock.json"},
			Options{Platforms: []string{"linux-debian", "windows-arm64"}}, 8,
			map[string]int{"linux-debian": 4, "windows-arm64": 4}, true, true},
		{"high risk, feedback, no filter", []string{"package-lock.json"},
			Options{}, 8, map[string]int{"linux-debian": 4, "windows-arm64": 4}, true, false},
		{"high risk, unqualified admission, no filter", []string{"package-lock.json"},
			Options{Admission: true}, 8,
			map[string]int{"linux-debian": 4, "windows-arm64": 4}, true, false},
		{"unowned path, feedback, one platform", []string{"unknown/source.ts"},
			Options{Platforms: []string{"windows-arm64"}}, 4,
			map[string]int{"windows-arm64": 4}, true, true},
		{"normal path unchanged", nil,
			Options{Units: []string{"plugin-alpha"}, Platforms: []string{"linux-debian"}}, 2,
			map[string]int{"linux-debian": 2}, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, err := Select("", units, c.changed, c.opts)
			if err != nil || r.FullFallback != c.fallback || len(r.Selected) != c.total {
				t.Fatalf("selection: %v fallback=%v selected=%v", err, r.FullFallback, ids(r))
			}
			for platform, want := range c.platforms {
				if got := platformsOf(r)[platform]; got != want {
					t.Fatalf("%s: got %d want %d (%v)", platform, got, want, ids(r))
				}
			}
			joined := strings.Join(r.Reasons, "|")
			if c.limited != strings.Contains(joined, "limited to platforms") {
				t.Fatalf("reason does not match platform limit: %q", joined)
			}
		})
	}
}

func TestFullFallbackRefusals(t *testing.T) {
	units := []catalog.Unit{feature("plugin-alpha", "alpha"), feature("plugin-beta", "beta")}
	cases := []struct {
		name    string
		changed []string
		opts    Options
	}{
		{"unknown platform on high risk change", []string{"package-lock.json"},
			Options{Platforms: []string{"plan9-mips"}}},
		{"unknown platform on normal path", nil,
			Options{Units: []string{"plugin-alpha"}, Platforms: []string{"plan9-mips"}}},
		{"admission with a platform filter", []string{"package-lock.json"},
			Options{Admission: true, Qualified: true, Platforms: []string{"linux-debian"}}},
		{"unqualified admission with a platform filter", []string{"package-lock.json"},
			Options{Admission: true, Platforms: []string{"linux-debian"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := Select("", units, c.changed, c.opts); !errors.Is(err, ErrInvalid) {
				t.Fatalf("expected refusal, got %v", err)
			}
		})
	}
}

func TestFullNeverNarrowsAnAdmittingRun(t *testing.T) {
	units := []catalog.Unit{feature("plugin-alpha", "alpha"), feature("plugin-beta", "beta")}
	r, err := full(units, Options{Admission: true, Platforms: []string{"linux-debian"}}, "reason")
	if err != nil || len(r.Selected) != 8 || strings.Contains(strings.Join(r.Reasons, ""), "limited") {
		t.Fatalf("admitting full run was narrowed: %v %v", err, ids(r))
	}
}
