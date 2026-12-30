package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
)

type pipeline struct{ ffmpeg, ffprobe, recognize, model string }

type audioTrack struct {
	Channels    int
	Layout      string `json:"channel_layout"`
	Tags        struct{ Language string }
	Disposition struct{ Default int }
}

func chooseTrack(tracks []audioTrack, index int) (int, error) {
	if len(tracks) == 0 {
		return 0, errors.New("no audio tracks found")
	}
	if index >= len(tracks) {
		return 0, fmt.Errorf("audio track %d unavailable (%d tracks)", index, len(tracks))
	}
	if index >= 0 {
		return index, nil
	}
	best, score := -1, -1
	for i, t := range tracks {
		rank := t.Disposition.Default
		switch strings.ToLower(t.Tags.Language) {
		case "eng", "en", "english":
			rank += 2
		case "", "und":
		default:
			continue
		}
		if rank > score {
			best, score = i, rank
		}
	}
	if best < 0 {
		return 0, errors.New("no English or untagged audio, use --audio to select a track explicitly")
	}
	return best, nil
}

type selectedTrack struct {
	index int
	audioTrack
}

func (p pipeline) probe(ctx context.Context, src string, index int) (selectedTrack, error) {
	cmd := exec.CommandContext(ctx, p.ffprobe, "-v", "error", "-select_streams", "a", "-show_entries", "stream=channels,channel_layout:stream_tags=language:stream_disposition=default", "-of", "json", src)
	cmd.Stderr = os.Stderr
	data, err := cmd.Output()
	if err != nil {
		return selectedTrack{}, fmt.Errorf("probe movie: %w", err)
	}
	var probe struct{ Streams []audioTrack }
	if err = json.Unmarshal(data, &probe); err != nil {
		return selectedTrack{}, err
	}
	idx, err := chooseTrack(probe.Streams, index)
	if err != nil {
		return selectedTrack{}, err
	}
	return selectedTrack{idx, probe.Streams[idx]}, nil
}

// Channel count alone is ambiguous (e.g. 3.0 vs 2.1). Use the layout
// definitions from the same FFmpeg build that will extract the audio.
func (p pipeline) hasCenter(ctx context.Context, track selectedTrack) (bool, error) {
	if track.Channels < 3 || track.Layout == "" {
		return false, nil
	}
	layouts, err := exec.CommandContext(ctx, p.ffmpeg, "-hide_banner", "-layouts").Output()
	if err != nil {
		return false, fmt.Errorf("read audio layouts: %w", err)
	}
	channels := track.Layout
	for line := range strings.SplitSeq(string(layouts), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == track.Layout {
			channels = fields[1]
			break
		}
	}
	// Custom layouts can appear as "N channels (FL+FR+FC+...)".
	if _, names, ok := strings.Cut(channels, " channels ("); ok {
		channels = strings.TrimSuffix(names, ")")
	}
	return slices.Contains(strings.Split(channels, "+"), "FC"), nil
}

type scanPass string

const (
	downmix scanPass = "full mix"
	center  scanPass = "front center"
	shifted scanPass = "shifted full mix"
)

func (p pipeline) analyze(ctx context.Context, src string, track selectedTrack, thorough bool) ([]word, error) {
	passes := []scanPass{downmix}
	if thorough {
		hasCenter, err := p.hasCenter(ctx, track)
		if err != nil {
			return nil, err
		}
		if hasCenter {
			passes = append(passes, center)
		}
		passes = append(passes, shifted)
	}
	results := make(map[scanPass][]word)
	for i, pass := range passes {
		fmt.Fprintf(os.Stderr, "Pass %d/%d (%s)\n", i+1, len(passes), pass)
		words, err := p.scan(ctx, src, track.index, pass)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", pass, err)
		}
		fmt.Fprintf(os.Stderr, "%d timed words\n", len(words))
		results[pass] = words
	}
	if !thorough {
		return results[downmix], nil
	}
	return reconcile(results[downmix], results[center], results[shifted]), nil
}

// Stream mono float PCM. Fill initial delay and timestamp gaps so word times
// use the same zero point as the video, even with late-starting audio.
func (p pipeline) scan(ctx context.Context, src string, track int, pass scanPass) ([]word, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	filter := "aresample=16000:async=1:first_pts=0"
	if pass == center {
		filter = "pan=mono|c0=FC," + filter
	}
	cmd := exec.CommandContext(ctx, p.ffmpeg, "-nostdin", "-v", "error", "-xerror", "-i", src, "-map", fmt.Sprintf("0:a:%d", track),
		"-af", filter, "-ac", "1", "-f", "f32le", "pipe:1")
	cmd.Stderr = os.Stderr
	stream, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	step := 240000
	if pass == shifted {
		// Stay below the engine's 35-second internal split threshold.
		step = 30000
	}
	words, scanErr := chunks(stream, step, 2000, pass == shifted, func(audio []byte) ([]word, error) {
		return p.infer(ctx, audio)
	})
	if scanErr != nil {
		cancel()
	}
	err = cmd.Wait()
	if scanErr != nil {
		return nil, scanErr
	}
	if err != nil {
		return nil, fmt.Errorf("decode audio: %w", err)
	}
	return words, nil
}

const bytesPerMS = 16000 * 4 / 1000

// The engine splits long input internally. Bound memory for full-length movies
// and give adjacent windows context around each cut. Split ownership at the midpoint.
func chunks(r io.Reader, step, overlap int, shift bool, infer func([]byte) ([]word, error)) ([]word, error) {
	reader := bufio.NewReader(r)
	buf := make([]byte, (step+overlap)*bytesPerMS)
	var words []word
	var offset int64
	carry := 0
	for {
		n, err := io.ReadFull(reader, buf[carry:])
		if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
			return nil, err
		}

		size := carry + n
		if size < 20*bytesPerMS || size%4 != 0 {
			return nil, errors.New("empty, truncated or too short audio")
		}
		// Check for EOF even with a full buffer so the final second is kept.
		_, peekErr := reader.Peek(1)
		if peekErr != nil && peekErr != io.EOF {
			return nil, peekErr
		}
		final := peekErr == io.EOF
		// Start the shifted pass with a half-step. Keep the rest of the
		// first buffer for the next call, including both sides of the cut.
		advance, limit := step, size
		if shift && offset == 0 && size > 2*overlap*bytesPerMS {
			advance = (size/bytesPerMS - overlap) / 2
			limit = (advance + overlap) * bytesPerMS
			final = false
		}
		batch, err := infer(buf[:limit])
		if err != nil {
			return nil, fmt.Errorf("transcribe at %s: %w", timestamp(offset), err)
		}
		for _, w := range batch {
			midpoint := w.mid()
			if (offset > 0 && midpoint < int64(overlap/2)) || (!final && midpoint >= int64(advance+overlap/2)) {
				continue
			}
			w.start += offset
			w.end += offset
			words = append(words, w)
		}
		fmt.Fprintf(os.Stderr, "Analyzed through %s\n", timestamp(offset+int64(limit/bytesPerMS)))
		if final {
			break
		}
		carry = copy(buf, buf[advance*bytesPerMS:size])
		offset += int64(advance)
	}
	return words, nil
}

// Nano sometimes invents dialogue on silent channels. Only reject digital
// silence and very low-level codec noise (peaks below -80 dBFS).
func hasSignal(audio []byte) bool {
	for len(audio) >= 4 {
		sample := math.Float32frombits(binary.LittleEndian.Uint32(audio))
		if sample > 0.0001 || sample < -0.0001 {
			return true
		}
		audio = audio[4:]
	}
	return false
}

func (p pipeline) infer(ctx context.Context, audio []byte) ([]word, error) {
	// Long stretches of silence can throw off the model's word alignment
	// even for real speech that follows. Keep half a second of context.
	const block = 100 * bytesPerMS
	const margin = 5 * block
	const gap = 50 * block
	var words []word
	start, end := -1, 0
	for pos := 0; pos < len(audio); pos += block {
		limit := min(pos+block, len(audio))
		if hasSignal(audio[pos:limit]) {
			if start < 0 {
				start = max(0, pos-margin)
			}
			end = limit
		}
		if start < 0 || (limit < len(audio) && limit-end < gap) {
			continue
		}
		batch, err := p.recognizeSpeech(ctx, audio[start:min(end+margin, len(audio))])
		if err != nil {
			return nil, err
		}
		for _, w := range batch {
			w.start += int64(start / bytesPerMS)
			w.end += int64(start / bytesPerMS)
			words = append(words, w)
		}
		start = -1
	}
	return words, nil
}

func (p pipeline) recognizeSpeech(ctx context.Context, audio []byte) ([]word, error) {
	cmd := exec.CommandContext(ctx, p.recognize, p.model)
	cmd.Stdin = bytes.NewReader(audio)
	// Avoid repeating native initialization logs for every shifted window.
	data, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, err
	}
	var words []word
	for line := range strings.SplitSeq(strings.TrimSuffix(string(data), "\n"), "\n") {
		if line == "" {
			continue
		}
		cols := strings.SplitN(line, "\t", 3)
		if len(cols) != 3 {
			return nil, errors.New("invalid recognition output")
		}
		start, e1 := strconv.ParseInt(cols[0], 10, 64)
		end, e2 := strconv.ParseInt(cols[1], 10, 64)
		if e1 != nil || e2 != nil || start < 0 || end < start || end > int64(len(audio)/bytesPerMS)+100 || end == 0 {
			return nil, errors.New("invalid word timing")
		}
		// Allow for timing error at either edge of a spoken word.
		from := max(0, int(start)-150) * bytesPerMS
		to := min(len(audio), (int(end)+150)*bytesPerMS)
		if text := strings.TrimSpace(cols[2]); text != "" && hasSignal(audio[from:to]) {
			words = append(words, word{span{start, max(start+1, end)}, text})
		}
	}
	return words, nil
}
