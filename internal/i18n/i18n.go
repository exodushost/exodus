// Package i18n picks the language of the CLI and keeps both texts side by
// side where they are used: i18n.T("русский", "English").
//
// The language comes from EXODUS_LANG, then LC_ALL, LC_MESSAGES and LANG:
// Russian when the first one that is set starts with "ru", English otherwise.
// Windows has none of these by default, so there the display language of the
// user's account decides.
package i18n

import (
	"os"
	"strings"
)

var english = detect(os.Getenv, systemLanguage)

func detect(env func(string) string, system func() string) bool {
	for _, key := range []string{"EXODUS_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := env(key); v != "" {
			return !isRussian(v)
		}
	}
	return !isRussian(system())
}

func isRussian(tag string) bool { return strings.HasPrefix(strings.ToLower(tag), "ru") }

// Use forces the language: "ru" or anything else for English.
func Use(tag string) { english = tag != "ru" }

// En reports whether the CLI speaks English.
func En() bool { return english }

// Tag is "en" or "ru": what the API gets as Accept-Language.
func Tag() string {
	if english {
		return "en"
	}
	return "ru"
}

// T returns the text in the current language.
func T(ru, en string) string {
	if english {
		return en
	}
	return ru
}

// Error is an error whose text follows the current language. Unlike
// errors.New(T(…)) it can be a package-level value: the language is read
// when the message is printed, not when the package is initialised.
func Error(ru, en string) error { return &message{ru, en} }

type message struct{ ru, en string }

func (m *message) Error() string { return T(m.ru, m.en) }

// Plural picks the word for n: the three Russian forms (1 файл, 2 файла,
// 5 файлов) or the two English ones.
func Plural(n int64, one, few, many, enOne, enMany string) string {
	if n < 0 {
		n = -n
	}
	if english {
		if n == 1 {
			return enOne
		}
		return enMany
	}
	m10, m100 := n%10, n%100
	switch {
	case m10 == 1 && m100 != 11:
		return one
	case m10 >= 2 && m10 <= 4 && (m100 < 12 || m100 > 14):
		return few
	}
	return many
}
