package api

import (
	"unicode/utf8"
)

// 1.78 (owner 03.12.2026: "Die ganzen Rechte kommen in den Agent … Admin
// darf das NAS komplett steuern … die Benutzer nur ihre Daten … TitanOS
// selber will ich in den Benutzereinstellungen haben"): the person sets
// every right in the Agent; no ceiling per tool any more. What only an
// administrator decides per account is whether the Agent may work on
// TitanOS itself (personalNASCap) and whether it may use an external
// provider (chat.cloud). Limits of before stay in the file for older
// versions and are not read any more.

func personalLimitText(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
