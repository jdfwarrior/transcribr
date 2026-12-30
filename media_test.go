package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestChunks(t *testing.T) {
	calls := 0
	got, err := chunks(bytes.NewReader(make([]byte, 220*bytesPerMS)), 100, 20, false, func(audio []byte) ([]word, error) {
		calls++
		if len(audio) != 120*bytesPerMS {
			t.Fatal(len(audio))
		}
		return []word{{span{1, 5}, "one"}, {span{13, 18}, "two"}, {span{101, 105}, "one"}, {span{113, 118}, "two"}}, nil
	})
	if err != nil || calls != 2 || len(got) != 6 || got[3].start != 113 || got[5].end != 218 {
		t.Fatal(got, calls, err)
	}
	failure := errors.New("failed")
	_, err = chunks(bytes.NewReader(make([]byte, 150*bytesPerMS)), 100, 20, false, func([]byte) ([]word, error) { return nil, failure })
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
}

func TestTrack(t *testing.T) {
	tracks := make([]audioTrack, 3)
	tracks[0].Tags.Language = "fra"
	tracks[0].Disposition.Default = 1
	tracks[2].Tags.Language = "eng"
	for _, tc := range []struct{ n, index, want int }{{3, -1, 2}, {2, -1, 1}, {3, 0, 0}, {1, -1, -1}, {0, -1, -1}, {3, 3, -1}} {
		track, err := chooseTrack(tracks[:tc.n], tc.index)
		if tc.want < 0 && err == nil || tc.want >= 0 && (err != nil || track != tc.want) {
			t.Fatal(tc, track, err)
		}
	}
}

func ff(t *testing.T, args ...string) []byte {
	t.Helper()
	cmd := exec.Command("ffmpeg", append([]string{"-nostdin", "-v", "error"}, args...)...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(args, err)
	}
	return out
}

func TestMovie(t *testing.T) {
	for _, tool := range []string{"ffprobe", "ffmpeg"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	ctx := context.Background()
	dir := t.TempDir()
	src := filepath.Join(dir, "A movie's test.mp4")
	dst := destination(src)
	sub := filepath.Join(dir, "caption.srt")
	if err := os.WriteFile(sub, []byte("1\n00:00:00,000 --> 00:00:01,500\nTest\n"), 0600); err != nil {
		t.Fatal(err)
	}
	ff(t, "-f", "lavfi", "-i", "color=s=96x64:d=3", "-f", "lavfi", "-i", "sine=duration=3",
		"-itsoffset", "0.5", "-f", "lavfi", "-i", "sine=frequency=900:duration=2.5", "-i", sub,
		"-map", "0:v", "-map", "1:a", "-map", "2:a", "-map", "3:s", "-c:v", "mpeg4", "-c:a", "aac", "-c:s", "mov_text",
		"-metadata:s:a:0", "language=fra", "-metadata:s:a:1", "language=eng", src)
	orig, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	// Test only the model boundary with a controlled timed response.
	helper := filepath.Join(dir, "recognize")
	if err := os.WriteFile(helper, []byte(`#!/bin/sh
cat > "$1"
printf '1050\t1450\tHell!\n'
`), 0700); err != nil {
		t.Fatal(err)
	}
	p := pipeline{"ffmpeg", "ffprobe", helper, filepath.Join(dir, "pcm")}
	track, err := p.probe(ctx, src, -1)
	idx := track.index
	if err != nil || idx != 1 {
		t.Fatal(idx, err)
	}
	words, err := p.scan(ctx, src, idx, downmix)
	if err != nil {
		t.Fatal(err)
	}
	pcm, err := os.ReadFile(p.model)
	if err != nil || len(pcm) < 2900*bytesPerMS || len(pcm) > 3100*bytesPerMS {
		t.Fatal("wrong audio duration", len(pcm), err)
	}
	checkSound(t, pcm, 100, false)
	checkSound(t, pcm, 800, true)
	if len(words) != 1 || words[0].text != "Hell!" {
		t.Fatal(words)
	}
	if err := save(dst, subtitles(words), false); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(src); err != nil || !bytes.Equal(data, orig) {
		t.Fatal("movie changed", err)
	}
	if err := run(ctx, []string{src}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatal(err)
	}
}

func checkSound(t *testing.T, pcm []byte, ms int, want bool) {
	t.Helper()
	peak := 0.0
	for off := ms * bytesPerMS; off < (ms+100)*bytesPerMS; off += 4 {
		v := math.Float32frombits(binary.LittleEndian.Uint32(pcm[off:]))
		peak = max(peak, math.Abs(float64(v)))
	}
	if want && peak < 0.01 || !want && peak > 0.0001 {
		t.Errorf("at %d ms, peak %g, want audible = %v", ms, peak, want)
	}
}

func TestShiftedChunks(t *testing.T) {
	// Each millisecond has a unique marker. Verify both audio alignment and
	// ownership of a word exactly at the midpoint of each overlap.
	input := make([]byte, 230*bytesPerMS)
	for i := range input {
		input[i] = byte(i / bytesPerMS)
	}
	var starts, lengths []int
	got, err := chunks(bytes.NewReader(input), 100, 20, true, func(audio []byte) ([]word, error) {
		start := int(audio[0])
		starts = append(starts, start)
		lengths = append(lengths, len(audio)/bytesPerMS)
		if !bytes.Equal(audio, input[start*bytesPerMS:start*bytesPerMS+len(audio)]) {
			t.Fatal("audio changed")
		}
		var result []word
		for _, pos := range []int{5, 60, 160, 225} {
			if local := pos - start; local >= 1 && local < len(audio)/bytesPerMS {
				result = append(result, word{span{int64(local - 1), int64(local + 1)}, "test"})
			}
		}
		return result, nil
	})
	if err != nil || !reflect.DeepEqual(starts, []int{0, 50, 150}) || !reflect.DeepEqual(lengths, []int{70, 120, 80}) {
		t.Fatal(starts, lengths, err)
	}
	want := []word{{span{4, 6}, "test"}, {span{59, 61}, "test"}, {span{159, 161}, "test"}, {span{224, 226}, "test"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
}

func TestThorough(t *testing.T) {
	for _, tool := range []string{"ffprobe", "ffmpeg"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	ctx := context.Background()
	dir := t.TempDir()
	src := filepath.Join(dir, "surround.wav")
	// Different amplitudes let us verify which pass isolated the center.
	ff(t, "-f", "lavfi", "-i", "sine=sample_rate=16000:duration=6", "-af", "pan=5.1|FL=c0|FC=0.01*c0", src)
	helper := filepath.Join(dir, "recognize")
	if err := os.WriteFile(helper, []byte(`#!/bin/sh
n=1
while test -f "$1.$n"; do n=$((n+1)); done
cat > "$1.$n"
case "$n" in
  1) printf '100\t250\tHell\n400\t500\tstay\n' ;;
  2) printf '550\t620\tcalm\n1200\t1500\tDamn!\n' ;;
  3) printf '90\t240\thell\n' ;;
  4) printf '2000\t2200\tdamn\n' ;;
  *) exit 1 ;;
esac
`), 0700); err != nil {
		t.Fatal(err)
	}
	p := pipeline{"ffmpeg", "ffprobe", helper, filepath.Join(dir, "pcm")}
	track, err := p.probe(ctx, src, -1)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		layout   string
		channels int
		want     bool
	}{
		{"mono", 1, false}, {"stereo", 2, false}, {"2.1", 3, false},
		{"3.0(back)", 3, false}, {"quad", 4, false}, {"5.1(side)", 6, true},
		{"7.1", 8, true}, {"", 6, false}, {"3.0", 3, true},
	} {
		testTrack := selectedTrack{audioTrack: audioTrack{Layout: tc.layout, Channels: tc.channels}}
		if got, err := p.hasCenter(ctx, testTrack); err != nil || got != tc.want {
			t.Error(tc.layout, got, err)
		}
	}
	got, err := p.analyze(ctx, src, track, true)
	want := []word{{span{100, 250}, "Hell"}, {span{400, 500}, "stay"}, {span{550, 620}, "calm"}, {span{1200, 1500}, "Damn!"}, {span{4000, 4200}, "damn"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, err)
	}
	for i, part := range []string{".1", ".2", ".3", ".4"} {
		pcm, err := os.ReadFile(p.model + part)
		if err != nil {
			t.Fatal(err)
		}
		length := 6000
		if i >= 2 {
			length = 4000
		}
		if len(pcm) != length*bytesPerMS {
			t.Fatalf("window %d has %d bytes", i, len(pcm))
		}
		if !hasSignal(pcm) {
			t.Fatal("missing audio")
		}
		sample := math.Float32frombits(binary.LittleEndian.Uint32(pcm[8:]))
		if quiet := math.Abs(float64(sample)) < 0.002; quiet != (i == 1) {
			t.Fatalf("pass %d: unexpected sample %v", i, sample)
		}
	}
	p.model = filepath.Join(dir, "single")
	got, err = p.analyze(ctx, src, track, false)
	if err != nil || !reflect.DeepEqual(got, want[:2]) {
		t.Fatal(got, err)
	}
	if _, err := os.Stat(p.model + ".2"); !os.IsNotExist(err) {
		t.Fatal("default ran additional pass")
	}
}

func TestSilenceOffsets(t *testing.T) {
	helper := filepath.Join(t.TempDir(), "recognize")
	if err := os.WriteFile(helper, []byte(`#!/bin/sh
cat > /dev/null
printf '500\t600\tword\n'
`), 0700); err != nil {
		t.Fatal(err)
	}
	// Two brief signals separated by enough silence to require separate calls.
	pcm := make([]byte, 12000*bytesPerMS)
	for _, ms := range []int{2000, 11000} {
		binary.LittleEndian.PutUint32(pcm[ms*bytesPerMS:], math.Float32bits(0.5))
	}
	got, err := (pipeline{recognize: helper}).infer(t.Context(), pcm)
	want := []word{{span{2000, 2100}, "word"}, {span{11000, 11100}, "word"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, err)
	}
}
