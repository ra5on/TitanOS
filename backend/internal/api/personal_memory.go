package api

// 1.59 (PLAN §145, owner 30.11.2026: "dass der Agent sich eigenständig
// Sachen merken kann, die wichtig sind … eine IP von einer virtuellen
// Maschine … die IP und den Namen", "einzelne Gedächtniseinträge"): the
// memory of an account is a list of entries with who wrote them ("du" or
// "der Agent") and when. The Agent adds and updates entries by itself
// (memory_save, no card: decision "Merkt selbst"), never secrets; under
// the answer stands "Gemerkt: …" with "Rückgängig". Memory []string keeps
// the texts for 1.58 and before; a list changed by an older version is
// taken back on the next read (personalMemoryEntries).

// ---------- memory from foreign content (1.83, AP H.4, K.2 (f)) ----------
