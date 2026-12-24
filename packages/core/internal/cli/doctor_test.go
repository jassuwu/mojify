package cli

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jass/mojify/packages/core/internal/doctor"
)

func TestRunDoctorSucceedsWithOptionalWarnings(t *testing.T) {
	var stdout bytes.Buffer
	err := runDoctorWithOptions(context.Background(), &stdout, doctor.Options{
		Runner: func(ctx context.Context, name string, args ...string) ([]byte, []byte, error) {
			switch name {
			case "ffmpeg":
				return []byte("ffmpeg version 8.0.1 Copyright\n"), nil, nil
			case "ffprobe":
				return []byte("ffprobe version 8.0.1 Copyright\n"), nil, nil
			default:
				return nil, nil, &exec.Error{Name: name, Err: exec.ErrNotFound}
			}
		},
		Timeout: time.Second,
	})

	if err != nil {
		t.Fatalf("runDoctorWithOptions returned error: %v", err)
	}
	got := stdout.String()
	for _, want := range []string{
		"ok       ffmpeg",
		"ok       ffprobe",
		"missing  ffplay",
		"missing  yt-dlp",
		"films play, without sound. links don't.",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("doctor output missing %q in:\n%s", want, got)
		}
	}
}

func TestRunDoctorFailsForRequiredErrors(t *testing.T) {
	var stdout bytes.Buffer
	err := runDoctorWithOptions(context.Background(), &stdout, doctor.Options{
		Runner: func(ctx context.Context, name string, args ...string) ([]byte, []byte, error) {
			return nil, nil, &exec.Error{Name: name, Err: exec.ErrNotFound}
		},
		Timeout: time.Second,
	})

	if !errors.Is(err, ErrSaid) { // the report is on the screen, there is nothing to add
		t.Fatalf("error = %v", err)
	}
	got := stdout.String()
	for _, want := range []string{
		"missing  ffmpeg",
		"missing  ffprobe",
		"nothing plays until ffmpeg and ffprobe work.",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("doctor output missing %q in:\n%s", want, got)
		}
	}
}

func TestRunDoctorReturnsCanceledForInterruptedReport(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var stdout bytes.Buffer
	err := runDoctorWithOptions(ctx, &stdout, doctor.Options{
		Runner: func(ctx context.Context, name string, args ...string) ([]byte, []byte, error) {
			cancel()
			<-ctx.Done()
			return nil, nil, ctx.Err()
		},
		Timeout: time.Second,
	})

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("runDoctorWithOptions error = %v, want context.Canceled", err)
	}
	if got := stdout.String(); got != "" {
		t.Fatalf("an interrupted doctor still has something to say:\n%s", got)
	}
}
