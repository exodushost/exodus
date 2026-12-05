//go:build !windows

package i18n

// systemLanguage: outside Windows the locale variables are the only source.
func systemLanguage() string { return "" }
