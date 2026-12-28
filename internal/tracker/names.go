package tracker

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	combiningDotAbove = '\u0307'
	byteOrderMark     = '\uFEFF'
)

var nameFolds = map[rune]rune{
	'ç': 'c', 'ğ': 'g', 'ı': 'i', 'ö': 'o', 'ş': 's', 'ü': 'u', 'â': 'a', 'î': 'i', 'û': 'u',
}

// trimName trims a name and collapses spaces inside it.
func trimName(input string) string {
	return strings.Join(strings.FieldsFunc(input, func(char rune) bool {
		return unicode.Is(unicode.White_Space, char) || char == byteOrderMark
	}), " ")
}

// normalizeName is Family Tab's comparison key for names, so that tags and
// people mean the same in both apps.
func normalizeName(input string) string {
	lower := strings.ToLowerSpecial(unicode.TurkishCase, trimName(norm.NFC.String(input)))

	return strings.Map(func(char rune) rune {
		if char == combiningDotAbove {
			return -1
		}

		if folded, ok := nameFolds[char]; ok {
			return folded
		}

		return char
	}, lower)
}

// normalizeTitle is Basket's comparison key for titles.
func normalizeTitle(title string) string {
	lower := strings.ToLowerSpecial(unicode.TurkishCase, norm.NFC.String(title))
	folded := strings.Map(func(char rune) rune {
		switch {
		case char == 'ı':
			return 'i'
		case unicode.IsMark(char) || unicode.IsPunct(char):
			return -1
		default:
			return char
		}
	}, norm.NFD.String(lower))

	return strings.Join(strings.Fields(folded), " ")
}

func similarTitles(first, second string) bool {
	const longToken = 3

	if first == second {
		return true
	}

	left, right := strings.Fields(first), strings.Fields(second)

	return slices.ContainsFunc(left, func(token string) bool {
		return utf8.RuneCountInString(token) >= longToken && slices.Contains(right, token)
	}) && (containsTokens(left, right) || containsTokens(right, left))
}

func containsTokens(haystack, needles []string) bool {
	return !slices.ContainsFunc(needles, func(token string) bool {
		return !slices.Contains(haystack, token)
	})
}

func matchesQuery(title string, tokens []string) bool {
	words := strings.Fields(normalizeTitle(title))

	return !slices.ContainsFunc(tokens, func(token string) bool {
		return !slices.ContainsFunc(words, func(word string) bool {
			return strings.HasPrefix(word, token)
		})
	})
}

func containsName(names []string, name string) bool {
	key := normalizeName(name)

	return slices.ContainsFunc(
		names,
		func(other string) bool { return normalizeName(other) == key },
	)
}
