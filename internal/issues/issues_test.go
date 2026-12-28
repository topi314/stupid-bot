package issues

import (
	"reflect"
	"testing"
)

func TestParseProjects(t *testing.T) {
	got := ParseProjects(" bot, Website ,,#website, the  bot\n")
	want := []string{"bot", "Website", "the bot"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got = ParseProjects(""); got == nil || len(got) != 0 {
		t.Fatalf("empty: got %#v", got)
	}
}

func TestProjectColor(t *testing.T) {
	// The website computes the same hues in frontend/app/utils/projects.ts, keep the two in sync.
	for project, hue := range map[string]int{"bot": ProjectHue("BOT"), "website": ProjectHue("Website")} {
		if got := ProjectHue(project); got != hue {
			t.Errorf("%s: hue %d, want %d ignoring case", project, got, hue)
		}
	}
	for _, project := range []string{"bot", "website", "mcp", "Übersetzung"} {
		t.Logf("%s: hue %d, color #%06x", project, ProjectHue(project), ProjectColor(project))
	}
	for hue, want := range map[int]int{0: 0xd74242, 120: 0x42d742, 240: 0x4242d7} {
		if got := hslColor(hue, 0.65, 0.55); got != want {
			t.Errorf("hue %d: got #%06x, want #%06x", hue, got, want)
		}
	}
}

