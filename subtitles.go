package main

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	lineWidth   = 42
	maxDuration = 6000
	pause       = 650
)

// Find the most balanced two-line break that keeps both lines within
// the width limit. Never split a word, even one longer than a whole line.
func wrap(text string) (string, bool) {
	width := utf8.RuneCountInString(text)
	if width <= lineWidth || !strings.Contains(text, " ") {
		return text, true
	}
	cut, best := -1, lineWidth+1
	left := 0
	for i, r := range text {
		right := width - left - 1
		if r == ' ' && max(left, right) < best {
			cut, best = i, max(left, right)
		}
		left++
	}
	if cut < 0 {
		return "", false
	}
	return text[:cut] + "\n" + text[cut+1:], true
}

func cue(words []word) (int, string) {
	raw, lines := words[0].text, words[0].text
	for i := 1; i < len(words); i++ {
		prev, next := words[i-1], words[i]
		if next.start-prev.end >= pause || next.end-words[0].start > maxDuration {
			return i, lines
		}
		last := strings.TrimRight(prev.text, "\"'”’)")
		if strings.HasSuffix(last, ".") || strings.HasSuffix(last, "!") || strings.HasSuffix(last, "?") {
			return i, lines
		}
		raw += " " + next.text
		wrapped, ok := wrap(raw)
		if !ok {
			return i, lines
		}
		lines = wrapped
	}
	return len(words), lines
}

func subtitles(words []word) []byte {
	var buf bytes.Buffer
	var previousEnd int64
	for index := 1; len(words) > 0; index++ {
		n, lines := cue(words)
		start := max(previousEnd, words[0].start)
		// Add a little reading time after the last word, without covering
		// the next cue. Recognition can assign overlapping word times.
		end := min(start+maxDuration, max(start+1000, words[n-1].end+200))
		words = words[n:]
		if len(words) > 0 {
			end = max(start+1, min(end, words[0].start))
		}
		fmt.Fprintf(&buf, "%d\n%s --> %s\n%s\n\n", index, timestamp(start), timestamp(end), lines)
		previousEnd = end
	}
	return buf.Bytes()
}
