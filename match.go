package main

import (
	_ "embed"
	"errors"
	"os"
	"regexp"
	"strings"
)

//go:embed words.txt
var defaults string

type lexicon map[string][][]string

// Keep the byte offsets so a match in "well-damn!" becomes "well-****!".
var tokenRE = regexp.MustCompile(`[\pL\pN]+(['’][\pL\pN]+)*`)

func normalize(s string) string {
	s = strings.ReplaceAll(strings.ToLower(s), "’", "'")
	if s == "he'll" {
		return s
	}
	return strings.ReplaceAll(s, "'", "")
}

func loadWords(path string) (lexicon, error) {
	contents := defaults
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		contents = string(data)
	}
	list := lexicon{}
	for line := range strings.SplitSeq(contents, "\n") {
		line, _, _ = strings.Cut(line, "#")
		phrase := tokenRE.FindAllString(line, -1)
		for i, part := range phrase {
			phrase[i] = normalize(part)
		}
		if len(phrase) > 0 {
			list[phrase[0]] = append(list[phrase[0]], phrase)
		}
	}
	if len(list) == 0 {
		return nil, errors.New("empty word list")
	}
	return list, nil
}

// Match before breaking into cues, so a phrase can straddle two captions.
func (list lexicon) mask(words []word) {
	type token struct {
		index, from, to int
		key             string
		matched         bool
	}
	var parts []token
	for i, w := range words {
		for _, loc := range tokenRE.FindAllStringIndex(w.text, -1) {
			parts = append(parts, token{i, loc[0], loc[1], normalize(w.text[loc[0]:loc[1]]), false})
		}
	}
	for i, part := range parts {
	phrases:
		for _, phrase := range list[part.key] {
			if i+len(phrase) > len(parts) {
				continue
			}
			for j := 1; j < len(phrase); j++ {
				prev, next := parts[i+j-1], parts[i+j]
				if next.key != phrase[j] || words[next.index].start-words[prev.index].end > 1000 {
					continue phrases
				}
			}
			for j := range phrase {
				parts[i+j].matched = true
			}
		}
	}
	// Apply from the end to keep earlier offsets valid for hyphenated words.
	for i := len(parts) - 1; i >= 0; i-- {
		if part := parts[i]; part.matched {
			w := &words[part.index]
			w.text = w.text[:part.from] + "****" + w.text[part.to:]
		}
	}
}
