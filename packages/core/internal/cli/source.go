package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/jass/mojify/packages/core/internal/install"
)

const (
	defaultYTDLPPath          = "yt-dlp"
	sourceFilenameTemplate    = "%(title).120B [%(id)s].%(ext)s"
	platformDownloadFormat    = "bv*[ext=mp4]+ba[ext=m4a]/b[ext=mp4]/b"
	platformMergeOutput       = "mp4"
	sourceTempDirectoryPrefix = "mojify-source-"

	// A terminal of 300 columns shows 600 dots across, so 720 lines are more than it can use, and the
	// largest there is can be seven times the wait.
	platformDownloadOrder = "res:720,channels:2"
)

type resolvedSourceMedia struct {
	Original    string
	Path        string
	DisplayName string
	Temporary   bool
	Cleanup     func() error
}

type sourceResolverOptions struct {
	Stderr    io.Writer
	YTDLPPath string
}

type sourceMetadata struct {
	Type       string            `json:"_type"`
	Title      string            `json:"title"`
	IsLive     bool              `json:"is_live"`
	LiveStatus string            `json:"live_status"`
	Entries    []json.RawMessage `json:"entries"`
	Formats    []struct {
		Size   int64 `json:"filesize"`
		Approx int64 `json:"filesize_approx"`
	} `json:"requested_formats"`
}

// size is how much there is to download, 0 if the site doesn't say.
func (m sourceMetadata) size() (total int64) {
	for _, f := range m.Formats {
		n := max(f.Size, f.Approx)
		if n == 0 {
			return 0
		}
		total += n
	}
	return total
}

func resolveSourceMedia(ctx context.Context, source string, stderr io.Writer) (resolvedSourceMedia, error) {
	return resolveSourceMediaWithOptions(ctx, source, sourceResolverOptions{Stderr: stderr})
}

// resolveSourceMediaWithOptions gives a file for what somebody wants to see. A link is downloaded, and
// whoever waits for that is told what is coming and how much of it is there.
func resolveSourceMediaWithOptions(ctx context.Context, source string, options sourceResolverOptions) (resolvedSourceMedia, error) {
	if !isHTTPSource(source) {
		return resolvedSourceMedia{
			Original:    source,
			Path:        source,
			DisplayName: filepath.Base(source),
			Cleanup:     func() error { return nil },
		}, nil
	}

	ytdlp := options.YTDLPPath
	if ytdlp == "" {
		ytdlp = defaultYTDLPPath
	}
	status := newWaiting(options.Stderr)
	defer status.clear()
	status.say("looking up ", source, "")

	metadata, found, err := lookUp(ctx, ytdlp, source)
	if err != nil {
		return resolvedSourceMedia{}, err
	}

	tempDir, err := os.MkdirTemp("", sourceTempDirectoryPrefix)
	if err != nil {
		return resolvedSourceMedia{}, fmt.Errorf("can't make a folder for the download: %w", err)
	}
	cleanup := func() error {
		return os.RemoveAll(tempDir)
	}
	cleanupPending := true
	defer func() {
		if cleanupPending {
			_ = cleanup()
		}
	}()
	// Looking a link up takes seconds. The download goes on from what was found instead of asking again.
	foundPath := filepath.Join(tempDir, "found.json")
	if err := os.WriteFile(foundPath, found, 0o600); err != nil {
		return resolvedSourceMedia{}, fmt.Errorf("can't keep the download: %w", err)
	}

	title := printable(metadata.Title)
	if title == "" {
		title = source
	}
	status.say("downloading ", title, "")
	so := progress{total: metadata.size()}
	finalPath, err := downloadPlatformSource(ctx, ytdlp, tempDir, foundPath, func(line string) {
		if so.read(line) {
			status.update("downloading ", title, so.String())
		}
	})
	if err != nil {
		return resolvedSourceMedia{}, err
	}
	if finalPath == "" {
		return resolvedSourceMedia{}, errors.New("can't find the download. yt-dlp didn't say where it put it")
	}

	cleanupPending = false
	return resolvedSourceMedia{
		Original:    source,
		Path:        finalPath,
		DisplayName: filepath.Base(finalPath),
		Temporary:   true,
		Cleanup:     cleanup,
	}, nil
}

// lookUp asks what is behind a link, and turns down what has no end.
func lookUp(ctx context.Context, ytdlp string, source string) (sourceMetadata, []byte, error) {
	var metadata sourceMetadata
	output, err := runYTDLP(ctx, ytdlp, lookUpArgs(source), nil)
	if err != nil {
		return metadata, nil, err
	}
	if err := json.Unmarshal(output, &metadata); err != nil {
		return metadata, nil, fmt.Errorf("can't make sense of what yt-dlp says about that link: %w", err)
	}
	if metadata.Type == "playlist" || len(metadata.Entries) > 0 {
		return metadata, nil, errors.New("that link is a playlist. pick one video in it")
	}
	if isLiveSourceMetadata(metadata) {
		return metadata, nil, errors.New("that link is live. mojify can play it once it's over")
	}
	return metadata, output, nil
}

func isLiveSourceMetadata(metadata sourceMetadata) bool {
	if metadata.IsLive {
		return true
	}
	switch strings.ToLower(metadata.LiveStatus) {
	case "is_live", "is_upcoming", "post_live":
		return true
	default:
		return false
	}
}

func downloadPlatformSource(ctx context.Context, ytdlp string, tempDir string, foundPath string, line func(string)) (string, error) {
	path := ""
	_, err := runYTDLP(ctx, ytdlp, platformDownloadArgs(tempDir, foundPath), func(s string) {
		if !strings.HasPrefix(s, progressMark) {
			path = strings.TrimSpace(s)
		}
		line(s)
	})
	return path, err
}

func lookUpArgs(source string) []string {
	return []string{
		"--ignore-config",
		"--no-playlist",
		"--no-progress",
		"--dump-single-json",
		"--skip-download",
		"-f", platformDownloadFormat,
		"-S", platformDownloadOrder,
		source,
	}
}

func platformDownloadArgs(tempDir string, foundPath string) []string {
	return []string{
		"--ignore-config",
		"--no-playlist",
		"--match-filters", "!is_live",
		"--progress",
		"--newline",
		"--progress-template", "download:" + progressMark + "%(progress.downloaded_bytes)s %(progress.total_bytes)s %(progress.total_bytes_estimate)s",
		"--paths", "home:" + tempDir,
		"--paths", "temp:" + tempDir,
		"--restrict-filenames",
		"--trim-filenames", "120",
		"--output", sourceFilenameTemplate,
		"--print", "after_move:filepath",
		"--merge-output-format", platformMergeOutput,
		"-f", platformDownloadFormat,
		"-S", platformDownloadOrder,
		"--load-info-json", foundPath,
	}
}

// runYTDLP gives back everything yt-dlp prints, or gives it to each line by line.
func runYTDLP(ctx context.Context, ytdlp string, args []string, each func(line string)) ([]byte, error) {
	cmd := exec.CommandContext(ctx, ytdlp, args...)
	cmd.WaitDelay = time.Second // it may leave an ffmpeg behind that holds on to our end of the pipe
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if each != nil {
		cmd.Stdout = &lines{each: each}
	}
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, explainYTDLP(err, stderr.String())
	}
	return stdout.Bytes(), nil
}

// lines calls each for every whole line that is written to it.
type lines struct {
	each func(string)
	rest []byte
}

func (l *lines) Write(p []byte) (int, error) {
	l.rest = append(l.rest, p...)
	for {
		line, rest, whole := bytes.Cut(l.rest, []byte("\n"))
		if !whole {
			return len(p), nil
		}
		l.rest = rest
		l.each(string(line))
	}
}

func explainYTDLP(err error, stderr string) error {
	var missing *exec.Error
	if errors.As(err, &missing) {
		return fmt.Errorf("links need yt-dlp: %s", install.How("yt-dlp"))
	}
	said := lastSaid(stderr)
	switch {
	case said == "":
		return fmt.Errorf("can't get that link. yt-dlp didn't work: %w", err)
	case strings.HasPrefix(said, "Unsupported URL"):
		return errors.New("there is no video behind that link, or yt-dlp can't find it")
	}
	return fmt.Errorf("can't get that link. yt-dlp says: %s", said)
}

// lastSaid is the last thing yt-dlp complained about, without what only its authors can use.
func lastSaid(stderr string) string {
	all := strings.Split(strings.TrimSpace(stderr), "\n")
	said := all[len(all)-1]
	for i := len(all) - 1; i >= 0; i-- {
		if e, ok := strings.CutPrefix(all[i], "ERROR: "); ok {
			said = e
			break
		}
	}
	if strings.HasPrefix(said, "[") { // [youtube] aqz-KE-bpKQ: Video unavailable
		if _, message, ok := strings.Cut(said, ": "); ok {
			said = message
		}
	}
	for _, noise := range []string{" (caused by ", "; please report this issue", " Use --"} {
		said, _, _ = strings.Cut(said, noise)
	}
	return printable(said)
}
