package gcal

import (
	"testing"
	"time"
)

func ownEvent(title, desc string) Event {
	e := Event{ID: "e1", Summary: title, Description: desc}
	e.Creator.Self, e.Organizer.Self, e.Start.DateTime = true, true, time.Now()
	return e
}

func TestMarkedAndText(t *testing.T) {
	for title, want := range map[string]bool{"#claude check": true, "Check #Claude": true, "x #claude: y": true,
		"claude check": false, "#claudette": false, "a#claude": false, "": false} {
		if got := ownEvent(title, "").Marked(); got != want {
			t.Errorf("%q marked %v", title, got)
		}
	}
	for _, tc := range []struct{ title, desc, wantTitle, want string }{
		{"#claude  Check the build", "", "Check the build", "Check the build"},
		{"x #claude", "<p>One &amp; two</p><ul><li>a</li><li>b</li></ul>", "x", "One & two\na\nb"},
		{"x #claude", `see <a href="https://e.test/x">https://e.test/x</a><br>if a &lt; b &amp;&amp; c > d`, "x", "see https://e.test/x\nif a < b && c > d"},
		{"x #claude", "plain\r\ntext\x1b[31m if a < b", "x", "plain\ntext[31m if a < b"},
		{"x #claude", "<p>&nbsp;</p>", "x", "x"},
	} {
		e := ownEvent(tc.title, tc.desc)
		if e.Title() != tc.wantTitle || e.Prompt() != tc.want {
			t.Errorf("%q %q: title %q prompt %q, want %q %q", tc.title, tc.desc, e.Title(), e.Prompt(), tc.wantTitle, tc.want)
		}
	}
}

func TestRefusal(t *testing.T) {
	if why := ownEvent("#claude x", "").Refusal("me@x.test"); why != "" {
		t.Fatalf("own event refused: %s", why)
	}
	for name, edit := range map[string]func(*Event){
		"invitation":           func(e *Event) { e.Creator.Self, e.Organizer.Self = false, false },
		"created by me, moved": func(e *Event) { e.Organizer.Self = false },
		"delegate":             func(e *Event) { e.Creator.Self = false },
		"guests edit":          func(e *Event) { e.GuestsCanModify = true },
		"from Gmail":           func(e *Event) { e.Type = "fromGmail" },
		"all day":              func(e *Event) { e.Start.DateTime = time.Time{} },
	} {
		e := ownEvent("#claude x", "")
		if edit(&e); e.Refusal("me@x.test") == "" {
			t.Errorf("%s was accepted", name)
		}
	}
}
