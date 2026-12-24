package cli

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestDownloadProgress(t *testing.T) {
	for name, c := range map[string]struct {
		total int64
		lines []string
		want  string
	}{
		"one file":                  {0, []string{"mojify 1024 4000000 NA", "mojify 1000000 4000000 NA"}, ": 25% of 4.0 MB"},
		"an estimate":               {0, []string{"mojify 1000000 NA 4000000.5"}, ": 25% of 4.0 MB"},
		"nobody knows how large":    {0, []string{"mojify 1500000 NA NA"}, ": 1.5 MB"},
		"picture, then sound":       {10e6, []string{"mojify 8000000 8000000 NA", "mojify 1000000 2000000 NA"}, ": 90% of 10.0 MB"},
		"sound nobody announced":    {0, []string{"mojify 8000000 8000000 NA", "mojify 0 2000000 NA"}, ": 80% of 10.0 MB"},
		"more than there should be": {1e6, []string{"mojify 2000000 NA NA"}, ": 100% of 1.0 MB"},
	} {
		p := progress{total: c.total}
		for _, line := range c.lines {
			if !p.read(line) {
				t.Errorf("%s: %q isn't read as progress", name, line)
			}
		}
		if got := p.String(); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	if (&progress{}).read("/tmp/mojify-source-1/film.mp4") {
		t.Error("a path is read as progress")
	}
}

func TestWaitingLineFitsAndGoesAway(t *testing.T) {
	for _, width := range []int{1, 10, 30, 60, 200} {
		var out bytes.Buffer
		w := &waiting{w: &out, width: func() int { return width }}
		w.say("downloading ", "a very long 日本語のタイトル title that goes on and on", "")
		w.last = time.Now().Add(-time.Second)
		w.update("downloading ", "a very long 日本語のタイトル title that goes on and on", ": 34% of 12.0 MB")
		w.clear()
		w.clear()
		shown := strings.Split(out.String(), clearLine)
		if len(shown) != 4 || shown[0] != "" || shown[3] != "" {
			t.Fatalf("%d columns: %q, want two lines, each taken away", width, out.String())
		}
		for _, line := range shown[1:3] {
			if n := columns(line); n >= width && n > 0 {
				t.Errorf("%d columns: %q has %d", width, line, n)
			}
		}
		if width >= 60 && !strings.HasSuffix(shown[2], ": 34% of 12.0 MB") {
			t.Errorf("%d columns: %q doesn't say how far it is", width, shown[2])
		}
	}
}

func TestTitlesCantMoveTheCursor(t *testing.T) {
	if got := printable("a\x1b[2J film\r\nby\u202e me\a "); got != "a[2J film  by me" {
		t.Errorf("printable = %q", got)
	}
}

func TestWhatYTDLPSaysIsCutToWhatHelps(t *testing.T) {
	failed := errors.New("exit status 1")
	for stderr, want := range map[string]string{
		"WARNING: old\nERROR: [youtube] abc: Video unavailable. This video is private\n":                      "can't get that link. yt-dlp says: Video unavailable. This video is private",
		"ERROR: [generic] nothing: Unable to download webpage: HTTP Error 404: Not Found (caused by <x>)":     "can't get that link. yt-dlp says: Unable to download webpage: HTTP Error 404: Not Found",
		"ERROR: [youtube] abc: Sign in to confirm you're not a bot. Use --cookies-from-browser or --cookies.": "can't get that link. yt-dlp says: Sign in to confirm you're not a bot.",
		"ERROR: broken; please report this issue on  https://example.com":                                     "can't get that link. yt-dlp says: broken",
		"ERROR: Unsupported URL: https://example.com/":                                                        "there is no video behind that link, or yt-dlp can't find it",
		"": "can't get that link. yt-dlp didn't work: exit status 1",
	} {
		if got := explainYTDLP(failed, stderr).Error(); got != want {
			t.Errorf("%q:\n got %q\nwant %q", stderr, got, want)
		}
	}
}
