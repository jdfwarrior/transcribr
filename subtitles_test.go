package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSave(t *testing.T) {
	src := filepath.Join(t.TempDir(), "One.Two (2025).MP4")
	dst := destination(src)
	if dst != filepath.Join(filepath.Dir(src), "One.Two (2025).en.srt") {
		t.Fatal(dst)
	}
	if err := save(dst, []byte("old"), false); err != nil {
		t.Fatal(err)
	}
	if err := save(dst, []byte("new"), false); !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}
	if contents, err := os.ReadFile(dst); err != nil || string(contents) != "old" {
		t.Fatal(string(contents), err)
	}
	if err := save(dst, []byte("new"), true); err != nil {
		t.Fatal(err)
	}
	if contents, err := os.ReadFile(dst); err != nil || string(contents) != "new" {
		t.Fatal(string(contents), err)
	}
}

func TestNoSignal(t *testing.T) {
	got, err := (pipeline{}).infer(context.Background(), make([]byte, 5000*bytesPerMS))
	if err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}

func spoken(s string) []word {
	var words []word
	for i, text := range strings.Fields(s) {
		start := int64(i) * 300
		words = append(words, word{span{start, start + 280}, text})
	}
	return words
}

func textOf(words []word) string {
	var parts []string
	for _, w := range words {
		parts = append(parts, w.text)
	}
	return strings.Join(parts, " ")
}

func TestMask(t *testing.T) {
	list, err := loadWords("")
	if err != nil {
		t.Fatal(err)
	}
	words := spoken("He’ll pass class, shell. “HELL!” god-Damn. Son of a bitch! Well-shit!")
	list.mask(words)
	if got := textOf(words); got != "He’ll pass class, shell. “****!” ****-****. **** **** **** ****! Well-****!" {
		t.Fatal(got)
	}
	path := filepath.Join(t.TempDir(), "words")
	if err := os.WriteFile(path, []byte("# custom\ncan't wait # phrase\n"), 0600); err != nil {
		t.Fatal(err)
	}
	list, err = loadWords(path)
	if err != nil {
		t.Fatal(err)
	}
	words = spoken("damn can’t wait, can't wait.")
	words[4].start += 1200
	words[4].end += 1200
	list.mask(words)
	if got := textOf(words); got != "damn **** ****, can't wait." {
		t.Fatal(got)
	}
}

func TestReconcile(t *testing.T) {
	mix := spoken("We sea the bright son.")
	dialogue := spoken("we see a bright sun.")
	shifted := spoken("we saw the bright sun.")
	if got := textOf(reconcile(mix, dialogue, shifted)); got != "We see the bright sun." {
		t.Fatal(got)
	}
	complete := spoken("Go go now and go again.")
	mix = []word{complete[0], complete[1], complete[3], complete[4]}
	if got := textOf(reconcile(mix, nil, complete)); got != "Go go now and go again." {
		t.Fatal(got)
	}
	if got := textOf(reconcile(nil, complete, nil)); got != textOf(complete) {
		t.Fatal(got)
	}
	one := []word{{span{0, 600}, "Cannot."}}
	if got := textOf(reconcile(one, spoken("Can not."), nil)); got != "Can not." {
		t.Fatal(got)
	}
	if got := textOf(reconcile(one, spoken("Can not."), one)); got != "Cannot." {
		t.Fatal(got)
	}
}

func TestSubtitles(t *testing.T) {
	words := []word{{span{50, 420}, "Hi!"}, {span{400, 650}, "Come"}, {span{650, 920}, "in."}, {span{3723004, 3724800}, "Hello"}}
	want := "1\n00:00:00,050 --> 00:00:00,400\nHi!\n\n2\n00:00:00,400 --> 00:00:01,400\nCome in.\n\n3\n01:02:03,004 --> 01:02:05,000\nHello\n\n"
	if got := string(subtitles(words)); got != want {
		t.Fatal(got)
	}
	for _, s := range []string{strings.Repeat("Éclair ", 45), strings.Repeat("a ", 45), strings.Repeat("verylongword", 8)} {
		words := spoken(s)
		for len(words) > 0 {
			n, lines := cue(words)
			if n < 1 || strings.Count(lines, "\n") > 1 || strings.ReplaceAll(lines, "\n", " ") != textOf(words[:n]) || words[n-1].end-words[0].start > maxDuration {
				t.Fatal(n, lines)
			}
			for _, line := range strings.Split(lines, "\n") {
				if utf8.RuneCountInString(line) > lineWidth && strings.Contains(line, " ") {
					t.Fatal(line)
				}
			}
			words = words[n:]
		}
	}
}
