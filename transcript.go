package main

import (
	"strings"
	"unicode"
)

// Milliseconds from the start of the video.
type span struct{ start, end int64 }
type word struct {
	span
	text string
}

func (w word) mid() int64 { return (w.start + w.end) / 2 }

func key(w word) string {
	return normalize(strings.TrimFunc(w.text, unicode.IsPunct))
}

// Pair occurrences in order. Only search close to the same time, so repeated
// lines minutes apart never match and long movies need no alignment matrix.
func align(a, b []word) map[int]int {
	const tolerance = 500
	pairs := make(map[int]int)
	next := 0
	for i, w := range a {
		for next < len(b) && b[next].mid() < w.mid()-tolerance {
			next++
		}
		best, distance := -1, int64(tolerance+1)
		for j := next; j < len(b) && b[j].mid() <= w.mid()+tolerance; j++ {
			d := max(b[j].mid()-w.mid(), w.mid()-b[j].mid())
			if d < distance && key(w) == key(b[j]) {
				best, distance = j, d
			}
		}
		if best >= 0 {
			pairs[i] = best
			next = best + 1
		}
	}
	return pairs
}

// Prefer the center channel on disputed dialogue, except where both full
// mixes agree. Then recover speech heard only in the shifted windows.
func reconcile(mix, dialogue, shifted []word) []word {
	if len(dialogue) > 0 {
		mix = combine(mix, dialogue, align(mix, shifted))
	}
	return combine(mix, shifted, nil)
}

// Matching words anchor the texts. For unmatched speech, keep one reading
// of each overlapping passage (e.g. "cannot" vs "can not"), and retain
// words in gaps. A nil confirmation map gives the first transcript priority.
func combine(a, b []word, confirmed map[int]int) []word {
	if len(b) == 0 {
		return a
	}
	pairs := align(a, b)
	out := make([]word, 0, len(a))
	i, j := 0, 0
	for ai := range a {
		if bj, matched := pairs[ai]; matched {
			out = appendUnmatched(out, a[i:ai], b[j:bj], i, confirmed)
			out = append(out, a[ai])
			i, j = ai+1, bj+1
		}
	}
	return appendUnmatched(out, a[i:], b[j:], i, confirmed)
}

func appendUnmatched(out, a, b []word, offset int, confirmed map[int]int) []word {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		if a[i].end <= b[j].start {
			out = append(out, a[i])
			i++
			continue
		}
		if b[j].end <= a[i].start {
			out = append(out, b[j])
			j++
			continue
		}

		// Consume both versions of this passage, including any further
		// words that overlap its growing time range.
		left, right := i, j
		end := max(a[i].end, b[j].end)
		preferA := confirmed == nil
		for (i < len(a) && a[i].start < end) || (j < len(b) && b[j].start < end) {
			if i < len(a) && a[i].start < end {
				_, agreed := confirmed[offset+i]
				preferA = preferA || agreed
				end = max(end, a[i].end)
				i++
			} else {
				end = max(end, b[j].end)
				j++
			}
		}
		if preferA {
			out = append(out, a[left:i]...)
		} else {
			out = append(out, b[right:j]...)
		}
	}
	out = append(out, a[i:]...)
	return append(out, b[j:]...)
}
