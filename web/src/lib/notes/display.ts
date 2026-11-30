export type NotesDisplay = { mode: 'auto' | 'light' | 'dark'; opacity: number };

export const notesDisplayKey = 'titanos.notes.display';

export function readNotesDisplay(): NotesDisplay {
	const defaults: NotesDisplay = { mode: 'auto', opacity: 90 };
	try {
		const value = JSON.parse(localStorage.getItem(notesDisplayKey) ?? 'null');
		return {
			mode: value?.mode === 'light' || value?.mode === 'dark' ? value.mode : defaults.mode,
			opacity:
				Number.isInteger(value?.opacity) && value.opacity >= 0 && value.opacity <= 100
					? value.opacity
					: defaults.opacity,
		};
	} catch {
		return defaults;
	}
}

export function saveNotesDisplay(value: NotesDisplay) {
	try {
		localStorage.setItem(notesDisplayKey, JSON.stringify(value));
	} catch {
		// In private browsing the settings still apply for the current session.
	}
}
