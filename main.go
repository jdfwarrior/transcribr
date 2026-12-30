package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
)

const modelName = "cohere-transcribe-2.0-nano-Q8_0.gguf"

var version = "dev"

//go:embed bundle
var assets embed.FS

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "transcribr:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("transcribr", flag.ContinueOnError)
	censor := flags.Bool("censor", false, "replace profanity with **** in the subtitles")
	thorough := flags.Bool("thorough", false, "rescan with shifted boundaries and the front-center channel when available")
	path := flags.String("words", "", "censor using a custom word or phrase list instead of the defaults")
	overwrite := flags.Bool("overwrite", false, "replace an existing .en.srt file")
	audio := flags.Int("audio", -1, "zero-based audio track index (default prefers English)")
	show := flags.Bool("version", false, "print the version")
	licenses := flags.Bool("licenses", false, "show bundled third-party notices")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: transcribr [options] MOVIE\n\nTranscribe English audio locally and write MOVIE.en.srt beside the video.")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *show {
		fmt.Println(version)
		return nil
	}
	if *licenses {
		data, err := assets.ReadFile("bundle/NOTICES.txt")
		if err != nil {
			return errors.New("no bundled dependencies in this build")
		}
		_, err = os.Stdout.Write(data)
		return err
	}
	if flags.NArg() != 1 {
		flags.Usage()
		return errors.New("provide one movie path after the options")
	}
	if *audio < -1 {
		return errors.New("invalid audio index")
	}
	src, err := filepath.Abs(flags.Arg(0))
	if err != nil {
		return err
	}
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("expected a regular movie file")
	}
	dst := destination(src)
	if existing, err := os.Lstat(dst); err == nil {
		if !*overwrite || !existing.Mode().IsRegular() {
			return fmt.Errorf("output already exists: %s (use --overwrite to replace a regular file)", dst)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	var list lexicon
	if *censor || *path != "" {
		list, err = loadWords(*path)
		if err != nil {
			return err
		}
	}
	tmp, err := os.MkdirTemp("", "transcribr-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err = unpack(tmp); err != nil {
		return err
	}
	app := pipeline{filepath.Join(tmp, "ffmpeg"), filepath.Join(tmp, "ffprobe"), filepath.Join(tmp, "recognize"), filepath.Join(tmp, modelName)}
	track, err := app.probe(ctx, src, *audio)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Scanning audio track %d with Cohere Transcribe 2 Nano…\n", track.index)
	words, err := app.analyze(ctx, src, track, *thorough)
	if err != nil {
		return err
	}
	if len(words) == 0 {
		return errors.New("no speech recognized, no subtitles written")
	}
	if list != nil {
		list.mask(words)
	}
	data := subtitles(words)
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := save(dst, data, *overwrite); err != nil {
		return err
	}
	fmt.Println(dst)
	return nil
}

func timestamp(ms int64) string {
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

func destination(src string) string {
	ext := filepath.Ext(src)
	if ext == filepath.Base(src) {
		ext = ""
	}
	return strings.TrimSuffix(src, ext) + ".en.srt"
}

// Exclusive creation also protects against another run finishing during transcription.
// For an explicit replacement, keep the previous subtitles until the write succeeds.
func save(dst string, data []byte, overwrite bool) error {
	var f *os.File
	var err error
	if overwrite {
		f, err = os.CreateTemp(filepath.Dir(dst), ".transcribr-*.srt")
	} else {
		f, err = os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0666)
	}
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	err = errors.Join(err, f.Close())
	if err == nil && overwrite {
		err = os.Rename(f.Name(), dst)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

// Use a fresh private directory so concurrent invocations never share writable executables.
func unpack(dir string) error {
	for _, name := range []string{"ffmpeg", "ffprobe", "recognize", modelName} {
		src, err := assets.Open("bundle/" + name)
		if err != nil {
			return fmt.Errorf("%s missing from executable, run make build", name)
		}
		mode := os.FileMode(0700)
		if name == modelName {
			mode = 0600
		}
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err == nil {
			_, err = io.Copy(f, src)
			err = errors.Join(err, f.Close())
		}
		src.Close()
		if err != nil {
			return err
		}
	}
	return nil
}
