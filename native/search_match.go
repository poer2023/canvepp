package main

import (
	"strings"
	"sync"
	"unicode"

	"github.com/mozillazg/go-pinyin"
	"golang.org/x/text/unicode/norm"
)

// Compile the input once per filter pass. Normalization is for comparison only.
type libraryQuery []string

func parseLibraryQuery(raw string) libraryQuery {
	raw = strings.ToLower(norm.NFKC.String(raw))
	var terms libraryQuery
	for _, word := range strings.Fields(raw) {
		start := 0
		var last rune
		for i, r := range word {
			if i > 0 && unicode.IsLetter(last) && unicode.IsLetter(r) && unicode.Is(unicode.Han, last) != unicode.Is(unicode.Han, r) {
				terms = append(terms, word[start:i])
				start = i
			}
			last = r
		}
		terms = append(terms, word[start:])
	}
	return terms
}
func (q libraryQuery) matches(raw string) bool {
	if len(q) == 0 {
		return true
	}
	return q.matchesNormalized(normalizeSearchText(raw), nil)
}

func normalizeSearchText(raw string) string { return strings.ToLower(norm.NFKC.String(raw)) }

func (q libraryQuery) matchesNormalized(text string, prefixes *readingPrefixes) bool {
	for _, term := range q {
		if strings.Contains(text, term) || reversedWords(text, term) {
			continue
		}
		// A single Latin key should only match a literal character.
		if len(term) < 2 || strings.IndexFunc(term, func(r rune) bool { return r < 'a' || r > 'z' }) >= 0 || !matchesReading(text, term, prefixes) {
			return false
		}
	}
	return true
}

// Adjacent Han words often appear in the opposite order in filenames.
func reversedWords(text, term string) bool {
	if len(term) > 192 || strings.IndexFunc(term, func(r rune) bool { return !unicode.Is(unicode.Han, r) }) >= 0 {
		return false
	}
	chars := []rune(term)
	for i := 2; i <= len(chars)-2; i++ {
		first, second := string(chars[:i]), string(chars[i:])
		at := strings.Index(text, second)
		if at >= 0 && strings.Contains(text[at+len(second):], first) {
			return true
		}
	}
	return false
}

var readings sync.Map // Only Han codepoints from the finite dictionary are cached.
var readingOptions = pinyin.NewArgs()

func reading(r rune) string {
	if v, ok := readings.Load(r); ok {
		return v.(string)
	}
	if syllables := pinyin.SinglePinyin(r, readingOptions); len(syllables) > 0 {
		readings.Store(r, syllables[0])
		return syllables[0]
	}
	return ""
}

// A pinyin match starts either with two letters of one syllable or
// with the initials of two adjacent syllables. Cache those possibilities
// for repeated queries on the same normalized canvas text.
type readingPrefixes struct {
	seconds  [26]uint32
	complete bool
}

func (p *readingPrefixes) add(first, second byte) {
	if first >= 'a' && first <= 'z' && second >= 'a' && second <= 'z' {
		p.seconds[first-'a'] |= 1 << (second - 'a')
	}
}

// A reachable offset is a prefix of the query ending on a syllable boundary.
// Full syllables and initials can be mixed, without generating all spellings.
func matchesReading(text, term string, prefixes *readingPrefixes) bool {
	// The caller has already checked that term has at least two ASCII letters.
	if prefixes != nil && prefixes.complete {
		if prefixes.seconds[term[0]-'a']&(1<<(term[1]-'a')) == 0 {
			return false
		}
		prefixes = nil // A possible prefix still needs the exact matcher.
	}
	var previous byte
	var active, next []int
	for _, r := range text {
		var syllable string
		if unicode.Is(unicode.Han, r) {
			syllable = reading(r)
		}
		if syllable == "" {
			previous = 0
			active = active[:0]
			continue
		}
		if prefixes != nil {
			prefixes.add(previous, syllable[0])
			if len(syllable) > 1 {
				prefixes.add(syllable[0], syllable[1])
			}
			previous = syllable[0]
		}
		active = append(active, 0)
		next = next[:0]
		for _, at := range active {
			if term[at] != syllable[0] {
				continue
			}
			if at+1 == len(term) {
				return true
			}
			next = appendOffset(next, at+1)
			if len(syllable) > 1 && strings.HasPrefix(term[at:], syllable) {
				if at+len(syllable) == len(term) {
					return true
				}
				next = appendOffset(next, at+len(syllable))
			}
		}
		active, next = next, active[:0]
	}
	// A successful search can return early. Only a full scan is safe to reuse.
	if prefixes != nil {
		prefixes.complete = true
	}
	return false
}
func appendOffset(offsets []int, n int) []int {
	for _, v := range offsets {
		if v == n {
			return offsets
		}
	}
	return append(offsets, n)
}
