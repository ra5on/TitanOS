import { afterEach, expect, test } from 'vitest';
import { notesDisplayKey, readNotesDisplay, saveNotesDisplay } from '#lib/notes/display.ts';

afterEach(() => localStorage.removeItem(notesDisplayKey));

test('notes start in automatic mode with ten percent transparency', () => {
	expect(readNotesDisplay()).toEqual({ mode: 'auto', opacity: 90 });
	localStorage.setItem(notesDisplayKey, '{');
	expect(readNotesDisplay()).toEqual({ mode: 'auto', opacity: 90 });
});

test('both endpoints persist and invalid opacity preserves a valid mode', () => {
	for (const opacity of [0, 65, 100]) {
		saveNotesDisplay({ mode: 'light', opacity });
		expect(readNotesDisplay()).toEqual({ mode: 'light', opacity });
	}
	localStorage.setItem(notesDisplayKey, JSON.stringify({ mode: 'dark', opacity: 102 }));
	expect(readNotesDisplay()).toEqual({ mode: 'dark', opacity: 90 });
});
