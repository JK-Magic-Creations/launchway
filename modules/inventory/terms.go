package inventory

import (
	"regexp"
	"slices"
	"strings"
)

// The words by which a Project is found. A text is lower-cased and split into runs of the ASCII letters and digits; a run of two to
// forty characters is a word. Text in other scripts has no such runs and is not searchable yet.
const (
	// termMin and termMax bound a word: a search word and a word of a Project are of this length.
	termMin, termMax = 2, 40
	// prefixMax is the longest prefix of a word kept as a term: a word is found by its first two to twenty characters, and a word of
	// more than twenty is found by itself.
	prefixMax = 20
	// termsBound is the most term rows one Project has: whole words first, then prefixes from the shortest, so a Project with a long
	// description keeps every word it has, and loses only the longer prefixes of the later ones.
	termsBound = 300
	// searchWordsMost is how many words a search takes.
	searchWordsMost = 3
)

var notWord = regexp.MustCompile(`[^a-z0-9]+`)

// tokens are the runs of letters and digits of a text, in lower case, in order.
func tokens(text string) []string {
	out := []string{}
	for _, w := range notWord.Split(strings.ToLower(text), -1) {
		if w != "" {
			out = append(out, w)
		}
	}
	return out
}

// wordsOf are the words of the texts: tokens of two to forty characters, each once, in the order of the texts.
func wordsOf(texts ...string) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range texts {
		for _, w := range tokens(t) {
			if len(w) >= termMin && len(w) <= termMax && !seen[w] {
				seen[w] = true
				out = append(out, w)
			}
		}
	}
	return out
}

// termsOf are the term rows of a Project: every word of the texts, then the prefixes of two to twenty characters of each word,
// shortest first, at most termsBound of them, each once. A search names a word or the start of one, and finds the Projects that
// have that exact term.
func termsOf(texts ...string) []string {
	words := wordsOf(texts...)
	out := make([]string, 0, min(len(words)*2, termsBound))
	seen := map[string]bool{}
	add := func(t string) {
		if len(out) < termsBound && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	for _, w := range words {
		add(w)
	}
	for n := termMin; n <= prefixMax; n++ {
		for _, w := range words {
			if len(w) > n {
				add(w[:n])
			}
		}
	}
	return out
}

// searchWords are the words of a search text, at most three. A text that has a run of letters or digits of one character or of
// more than forty, or none at all, is refused rather than listed in part: a search never lists everything because a word was
// dropped. Words repeated are one.
func searchWords(text string) ([]string, error) {
	if len(text) > nameBound {
		return nil, refuse(ErrInvalid, "the text to find has at most %d characters", nameBound)
	}
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	var out []string
	for _, w := range tokens(text) {
		if len(w) < termMin || len(w) > termMax {
			return nil, refuse(ErrInvalid, "a word to find has %d to %d letters or digits", termMin, termMax)
		}
		if !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	switch {
	case len(out) == 0:
		return nil, refuse(ErrInvalid, "the text to find has no letter or digit")
	case len(out) > searchWordsMost:
		return nil, refuse(ErrInvalid, "a search takes at most %d words", searchWordsMost)
	}
	return out, nil
}
