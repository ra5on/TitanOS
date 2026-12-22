// "Automatisch speichern" when the NAS did not take the text: leaving asks,
// and Notizen tries again by itself, slower each time – never on a conflict.
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { i18n } from '#lib/i18n/index.svelte.ts';
import NotesApp from '#lib/notes/NotesApp.svelte';
import { forgetGuards, tryNavigate } from './stubs/app-navigation.ts';
import { notesNas } from './notes-nas.ts';

i18n.locale = 'de';

beforeEach(() => {
	vi.stubGlobal(
		'ResizeObserver',
		class {
			observe() {}
			unobserve() {}
			disconnect() {}
		},
	);
});
afterEach(() => {
	vi.useRealTimers();
	vi.unstubAllGlobals();
	forgetGuards();
	localStorage.clear();
	sessionStorage.clear();
});

const el = <T extends Element>(selector: string) => document.querySelector<T>(selector);
const state = () => el('[data-save-state]')?.getAttribute('data-save-state');
const saves = (nas: ReturnType<typeof notesNas>) => nas.sent('PUT').length;

/** Opens "Reise" for writing; from here on only the test moves the clock. */
async function writing(auto = true) {
	if (auto) localStorage.setItem('titanos.notes.autosave', '1');
	const nas = notesNas([
		{ id: 'a', text: 'Reise' },
		{ id: 'b', text: 'Einkauf' },
	]);
	const shown = render(NotesApp, {
		props: { display: { mode: 'auto', opacity: 90 }, changeDisplay: () => {} },
	});
	await waitFor(() => expect(el('[data-note="Reise"]')).not.toBeNull());
	await fireEvent.click(el('[data-note="Reise"]')!);
	await waitFor(() => expect(el('[data-note-view]')).not.toBeNull());
	await fireEvent.click(el('[data-edit]')!);
	await waitFor(() => expect(el('[data-editor]')).not.toBeNull());
	vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
	return { nas, shown };
}
const type = (value: string) => fireEvent.input(el('[data-editor]')!, { target: { value } });
const pass = (ms: number) => vi.advanceTimersByTimeAsync(ms);

test('a failed save keeps the page from being left without a question', async () => {
	const { nas } = await writing();
	const back = nas.refuse(/^PUT /, 503, 'internal');
	await type('Reise\nTickets');
	await pass(700);
	expect(state()).toBe('error');
	expect(tryNavigate('/docker')).toBe(true);
	// Typing on does not make the text any safer.
	await type('Reise\nTickets\nHotel');
	expect(state()).toBe('dirty');
	expect(tryNavigate('/docker')).toBe(true);
	back();
	await pass(700);
	expect(state()).toBe('saved');
	expect(tryNavigate('/docker')).toBe(false);
	expect(nas.notes.get('a')!.text).toBe('Reise\nTickets\nHotel');
});

test('it tries again by itself, slower each time, until the text is saved', async () => {
	const { nas } = await writing();
	const back = nas.refuse(/^PUT /, 503, 'internal');
	await type('Reise\nTickets');
	await pass(700);
	expect(saves(nas)).toBe(1);
	await pass(4900);
	expect(saves(nas)).toBe(1);
	await pass(100);
	expect(saves(nas)).toBe(2);
	await pass(9900);
	expect(saves(nas)).toBe(2);
	await pass(100);
	expect(saves(nas)).toBe(3);
	// An hour without the NAS: about every five minutes, no steady fire.
	await pass(60 * 60_000);
	expect(saves(nas)).toBeGreaterThan(12);
	expect(saves(nas)).toBeLessThan(20);
	// Showing the note instead of writing does not end it.
	await fireEvent.click(el('[data-edit]')!);
	back();
	await pass(5 * 60_000);
	expect(state()).toBe('saved');
	expect(nas.notes.get('a')!.text).toBe('Reise\nTickets');
	const done = saves(nas);
	await pass(60 * 60_000);
	expect(saves(nas)).toBe(done);
});

test('after a success the next failure starts with the short pause again', async () => {
	const { nas } = await writing();
	const back = nas.refuse(/^PUT /, 503, 'internal');
	await type('Reise\n\n- [ ] Tickets');
	await pass(60 * 60_000);
	back();
	await pass(5 * 60_000);
	expect(state()).toBe('saved');
	// A ticked box saves at once, without typing.
	await fireEvent.click(el('[data-edit]')!);
	await pass(0);
	nas.refuse(/^PUT /, 503, 'internal');
	const before = saves(nas);
	await fireEvent.click(el('[data-note-view] input[type="checkbox"]')!);
	await pass(0);
	expect(state()).toBe('error');
	expect(saves(nas)).toBe(before + 1);
	await pass(5000);
	expect(saves(nas)).toBe(before + 2);
});

test('a conflict asks before leaving and is never sent again', async () => {
	const { nas } = await writing();
	nas.notes.get('a')!.rev = 7;
	await type('Reise\nTickets');
	await pass(700);
	expect(state()).toBe('conflict');
	expect(tryNavigate('/docker')).toBe(true);
	await pass(60 * 60_000);
	expect(saves(nas)).toBe(1);
});

test('a save whose answer was lost is no conflict', async () => {
	const { nas } = await writing();
	const back = nas.lose(/^PUT /);
	await type('Reise\nTickets');
	await pass(700);
	expect(state()).toBe('error');
	expect(nas.notes.get('a')!.rev).toBe(2);
	back();
	await pass(5000);
	expect(state()).toBe('saved');
	expect(nas.notes.get('a')!.rev).toBe(2);
	// The next change builds on it.
	await type('Reise\nTickets\nHotel');
	await pass(700);
	expect(state()).toBe('saved');
	expect(nas.notes.get('a')!.text).toBe('Reise\nTickets\nHotel');
});

test('when the note cannot be read after a lost answer it tries again', async () => {
	const { nas } = await writing();
	const back = nas.lose(/^PUT /);
	await type('Reise\nTickets');
	await pass(700);
	back();
	const read = nas.refuse(/^GET \/notes\/notes\/a$/, 503, 'internal');
	await pass(5000);
	expect(state()).toBe('error');
	read();
	await pass(10_000);
	expect(state()).toBe('saved');
	expect(nas.notes.get('a')!.rev).toBe(2);
});

test('text typed after the lost answer is saved on top of it', async () => {
	const { nas } = await writing();
	const back = nas.lose(/^PUT /);
	await type('Reise\nTickets');
	await pass(700);
	back();
	await type('Reise\nTickets\nHotel');
	await pass(700);
	expect(state()).toBe('saved');
	expect(nas.notes.get('a')!.text).toBe('Reise\nTickets\nHotel');
	expect(nas.notes.get('a')!.rev).toBe(3);
});

test('a change from elsewhere after a lost answer stays a conflict', async () => {
	const { nas } = await writing();
	const back = nas.lose(/^PUT /);
	await type('Reise\nTickets');
	await pass(700);
	back();
	Object.assign(nas.notes.get('a')!, { text: 'Reise\nvon Bea', rev: 3 });
	await pass(5000);
	expect(state()).toBe('conflict');
	await pass(60 * 60_000);
	expect(state()).toBe('conflict');
	expect(nas.notes.get('a')!.text).toBe('Reise\nvon Bea');
	expect(el<HTMLTextAreaElement>('[data-editor]')?.value).toBe('Reise\nTickets');
});

test('while it asks what to do with the text nothing is saved', async () => {
	const { nas } = await writing();
	const back = nas.refuse(/^PUT /, 503, 'internal');
	await type('Reise\nTickets');
	await pass(700);
	await fireEvent.click(el('[data-note="Einkauf"]')!);
	await pass(0);
	expect(el('[data-ask-drop]')).not.toBeNull();
	back();
	await pass(60_000);
	expect(saves(nas)).toBe(1);
	await fireEvent.click(el('[data-ask-drop]')!);
	await pass(60 * 60_000);
	expect(saves(nas)).toBe(1);
	expect(nas.notes.get('a')!.text).toBe('Reise');
	expect(tryNavigate('/docker')).toBe(false);
});

test('text discarded on leaving is not saved on the way out', async () => {
	const { nas, shown } = await writing();
	const back = nas.refuse(/^PUT /, 503, 'internal');
	await type('Reise\nTickets');
	await pass(700);
	await type('Reise\nTickets\nHotel');
	expect(tryNavigate('/docker')).toBe(true);
	back();
	shown.unmount();
	await pass(60 * 60_000);
	expect(nas.notes.get('a')!.text).toBe('Reise');
});

test('after leaving the page nothing is sent any more', async () => {
	const { nas, shown } = await writing();
	nas.refuse(/^PUT /, 503, 'internal');
	const go = nas.hold(/^PUT /);
	await type('Reise\nTickets');
	await pass(700);
	expect(saves(nas)).toBe(1);
	shown.unmount();
	go();
	await pass(60 * 60_000);
	expect(saves(nas)).toBe(1);
});

test('saving by hand asks as before and does not try again', async () => {
	const { nas } = await writing(false);
	nas.refuse(/^PUT /, 503, 'internal');
	await type('Reise\nTickets');
	expect(tryNavigate('/docker')).toBe(true);
	await fireEvent.click(el('[data-save]')!);
	await pass(60 * 60_000);
	expect(state()).toBe('error');
	expect(saves(nas)).toBe(1);
	// Switched on now, the setting takes care of the text at once.
	await fireEvent.click(screen.getByRole('button', { name: 'Einstellungen' }));
	await fireEvent.click(el('[data-autosave]')!);
	await pass(0);
	expect(saves(nas)).toBe(2);
	await pass(5000);
	expect(saves(nas)).toBe(3);
});
