# Kyce als App je Konto (1.92–1.93, abgelöst)

Von 1.92 bis 1.93 lief Kyce auf dem NAS als Container je Konto mit eigener Schnittstelle `/api/v1/kyce-app/v1/`. Der Inhaber hat das am 08./09.12.2026 zurückgenommen: Seit 1.94 ist Kyce wieder in titand eingebaut, je Konto und mit den Rechten je Person. Aktuell gilt [`docs/KYCE.md`](KYCE.md).

Wie die App je Konto aufgebaut war (Abschottung, Token, App-Proxy, Netzregel, Messungen), steht in `docs/releases/v1.92.0.md` und im Git-Verlauf dieser Datei. Was beim Update auf 1.94 von ihr entfernt wird, steht in `docs/KYCE.md` unter „Abbau der App je Konto“.
