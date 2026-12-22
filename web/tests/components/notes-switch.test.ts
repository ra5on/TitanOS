// Notizen: what waits for the NAS or the browser belongs to the note it was
// started in. Another note opened meanwhile gets neither files nor text.
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { i18n } from '#lib/i18n/index.svelte.ts';
import NotesApp from '#lib/notes/NotesApp.svelte';
import {
	decryptText,
	encryptText,
	keyID,
	newNoteKey,
	newRecoveryKey,
	wrapKey,
} from '#lib/notes/lock.ts';
import { notesNas } from './notes-nas.ts';

i18n.locale = 'de';

let clipboard = '';
let readClipboard = async () => clipboard;
beforeEach(() => {
	vi.stubGlobal(
		'ResizeObserver',
		class {
			observe() {}
			unobserve() {}
			disconnect() {}
		},
	);
	vi.stubGlobal('isSecureContext', true);
	// jsdom has no popovers (the menu "…").
	Object.assign(HTMLElement.prototype, { showPopover() {}, hidePopover() {} });
	Object.defineProperty(navigator, 'clipboard', {
		configurable: true,
		value: { readText: () => readClipboard(), writeText: async () => {} },
	});
});
afterEach(() => {
	vi.useRealTimers();
	vi.unstubAllGlobals();
	localStorage.clear();
	sessionStorage.clear();
});

const show = () =>
	render(NotesApp, {
		props: { display: { mode: 'auto', opacity: 90 }, changeDisplay: () => {} },
	});
const el = <T extends Element>(selector: string) => document.querySelector<T>(selector);
async function open(title: string, text = title) {
	await waitFor(() => expect(el(`[data-note="${title}"]`)).not.toBeNull());
	await fireEvent.click(el(`[data-note="${title}"]`)!);
	await waitFor(() => expect(el('[data-note-view]')?.textContent).toContain(text));
}
async function edit() {
	await fireEvent.click(el('[data-edit]')!);
	await waitFor(() => expect(el('[data-editor]')).not.toBeNull());
	return el<HTMLTextAreaElement>('[data-editor]')!;
}
const pickFiles = (...names: string[]) =>
	fireEvent.change(el('.tb input[type="file"]')!, {
		target: { files: names.map((n) => new File(['abc'], n, { type: 'text/plain' })) },
	});
const state = () => el('[data-save-state]')?.getAttribute('data-save-state');
const attached = () => [...document.querySelectorAll('.att .aname')].map((a) => a.textContent);
const uploads = (nas: ReturnType<typeof notesNas>) => nas.sent('POST').map((a) => a.path);

/** A keyring whose recovery key opens it, and the note key inside. */
async function lockOn(nas: ReturnType<typeof notesNas>, key = newNoteKey()) {
	const recovery = newRecoveryKey();
	nas.give('GET /notes/lock', {
		keyring: { v: 1, kid: await keyID(key), wraps: [await wrapKey(key, 'recovery', recovery, '')] },
		pepper: '',
	});
	return async () => {
		await waitFor(() => expect(el('[data-show-recovery]')).not.toBeNull());
		await fireEvent.click(el('[data-show-recovery]')!);
		await fireEvent.input(el('[data-unlock-recovery]')!, { target: { value: recovery } });
		await fireEvent.submit(el('[data-unlock-recovery]')!.closest('form')!);
	};
}

test('files go on to their note after another one was opened', async () => {
	const nas = notesNas([
		{ id: 'a', text: 'Reise' },
		{ id: 'b', text: 'Einkauf' },
	]);
	show();
	await open('Reise');
	const go = nas.hold(/^POST .*attachments/);
	await pickFiles('eins.txt', 'zwei.txt');
	await waitFor(() => expect(uploads(nas)).toHaveLength(1));
	await open('Einkauf');
	go();
	await waitFor(() => expect(uploads(nas)).toHaveLength(2));
	expect(uploads(nas).every((p) => p.startsWith('/notes/notes/a/attachments'))).toBe(true);
	// Said where they are; the open note is as it was.
	await screen.findByText(/liegen in „Reise“ unter „Anhänge“/);
	expect(el('[data-note-view]')?.textContent?.trim()).toBe('Einkauf');
	expect(attached()).toEqual([]);
	expect(el('[data-save-state]')?.getAttribute('data-save-state')).toBe('saved');
	await open('Reise');
	expect(attached()).toEqual(['eins.txt', 'zwei.txt']);
});

test('coming back during the upload shows every file once', async () => {
	const nas = notesNas([
		{ id: 'a', text: 'Reise' },
		{ id: 'b', text: 'Einkauf' },
	]);
	show();
	await open('Reise');
	const go = nas.hold(/^POST .*attachments/);
	await pickFiles('eins.txt', 'zwei.txt');
	await waitFor(() => expect(uploads(nas)).toHaveLength(1));
	await open('Einkauf');
	// The answer of the first upload comes while the note is being read again.
	const read = nas.hold(/^GET \/notes\/notes\/a$/);
	await fireEvent.click(el('[data-note="Reise"]')!);
	await waitFor(() => expect(el('[data-note-view]')).toBeNull());
	go();
	await waitFor(() => expect(uploads(nas)).toHaveLength(2));
	read();
	await waitFor(() => expect(attached()).toEqual(['eins.txt', 'zwei.txt']));
	expect(uploads(nas).every((p) => p.startsWith('/notes/notes/a/'))).toBe(true);
});

/** Tagebuch, locked and just opened with the recovery key, and Einkauf. */
async function openLocked() {
	const key = newNoteKey();
	const nas = notesNas([
		{ id: 'a', locked: 'Tagebuch', text: await encryptText(key, 'a', 'Tagebuch\n\ngeheim') },
		{ id: 'b', text: 'Einkauf' },
	]);
	const secret = await lockOn(nas, key);
	const unlock = async () => {
		await waitFor(() => expect(el('[data-unlock]')).not.toBeNull());
		await fireEvent.click(el('[data-unlock]')!);
		await secret();
		await waitFor(() => expect(el('[data-note-view]')?.textContent).toContain('geheim'));
	};
	show();
	await waitFor(() => expect(el('[data-note="Tagebuch"]')).not.toBeNull());
	await fireEvent.click(el('[data-note="Tagebuch"]')!);
	await unlock();
	return { nas, unlock };
}
function encryptedOnly(nas: ReturnType<typeof notesNas>) {
	for (const p of uploads(nas)) expect(p).toMatch(/^\/notes\/notes\/a\/attachments.*encrypted=1/);
	for (const a of nas.sent('POST')) expect((a.body as Blob).size).toBeGreaterThan(3);
}

test('a file for a locked note never goes plain into another one', async () => {
	const { nas } = await openLocked();
	const go = nas.hold(/^POST .*attachments/);
	await pickFiles('eins.txt', 'zwei.txt');
	await waitFor(() => expect(uploads(nas)).toHaveLength(1));
	await open('Einkauf');
	go();
	await waitFor(() => expect(uploads(nas)).toHaveLength(2));
	encryptedOnly(nas);
	expect(nas.notes.get('b')!.attachments).toEqual([]);
	expect(el('[data-note-view]')?.textContent?.trim()).toBe('Einkauf');
});

test('a note locked again during the upload stays locked and whole', async () => {
	const { nas, unlock } = await openLocked();
	const go = nas.hold(/^POST .*attachments/);
	// Five minutes without input.
	vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
	const area = await edit();
	await fireEvent.input(area, { target: { value: 'Tagebuch\n\ngeheim!' } });
	await pickFiles('eins.txt', 'zwei.txt');
	vi.advanceTimersByTime(5 * 60_000);
	vi.useRealTimers();
	await waitFor(() => expect(el('[data-sealed]')).not.toBeNull());
	go();
	await waitFor(() => expect(uploads(nas)).toHaveLength(2));
	encryptedOnly(nas);
	await screen.findByText(/liegen in „Tagebuch“/);
	expect(el('[data-sealed]')).not.toBeNull();
	await unlock();
	expect(el('[data-note-view]')?.textContent?.trim()).toMatch(/geheim!$/);
	expect(attached()).toEqual(['eins.txt', 'zwei.txt']);
});

test('removing the lock leaves the note opened meanwhile alone', async () => {
	const { nas } = await openLocked();
	const go = nas.hold(/^PUT \/notes\/notes\/a$/);
	await fireEvent.click(el('[data-more]')!);
	await fireEvent.click(el('[data-remove-lock]')!);
	await waitFor(() => expect(nas.sent('PUT')).toHaveLength(1));
	await open('Einkauf');
	go();
	await new Promise((r) => setTimeout(r, 50));
	expect(el('[data-note-view]')?.textContent?.trim()).toBe('Einkauf');
});

test('a failed upload names the files that are missing', async () => {
	const nas = notesNas([{ id: 'a', text: 'Reise' }]);
	show();
	await open('Reise');
	nas.refuse(/^POST .*attachments/, 507, 'notes_full');
	await pickFiles('eins.txt', 'zwei.txt');
	const said = await screen.findByText(/Nicht zu „Reise“ hinzugefügt: eins\.txt, zwei\.txt/);
	expect(said.textContent).toContain('Die Grenze');
});

test('text from the clipboard stays out of a note opened meanwhile', async () => {
	const nas = notesNas([
		{ id: 'a', text: 'Reise' },
		{ id: 'b', text: 'Einkauf' },
	]);
	let allow = (_: string) => {};
	readClipboard = () => new Promise<string>((done) => (allow = done));
	show();
	await open('Reise');
	const area = await edit();
	await fireEvent.contextMenu(area);
	await fireEvent.click(await screen.findByRole('menuitem', { name: 'Einfügen' }));
	await open('Einkauf');
	const other = await edit();
	allow('Passwort 123');
	await new Promise((r) => setTimeout(r, 20));
	expect(other.value).toBe('Einkauf');
	expect(nas.sent('PUT')).toEqual([]);
});

test('locking a note leaves the one opened meanwhile alone', async () => {
	const nas = notesNas([
		{ id: 'a', text: 'Tagebuch' },
		{ id: 'b', text: 'Einkauf' },
	]);
	const unlock = await lockOn(nas);
	show();
	await open('Tagebuch');
	const go = nas.hold(/^PUT \/notes\/notes\/a$/);
	await fireEvent.click(el('[data-lock]')!);
	await unlock();
	await waitFor(() => expect(nas.sent('PUT')).toHaveLength(1));
	await open('Einkauf');
	const area = await edit();
	await fireEvent.input(area, { target: { value: 'Einkauf\nMilch' } });
	go();
	await waitFor(() => expect(nas.notes.get('a')!.locked).toBe(true));
	await new Promise((r) => setTimeout(r, 20));
	expect(el<HTMLTextAreaElement>('[data-editor]')?.value).toBe('Einkauf\nMilch');
	expect(el('[data-save-state]')?.getAttribute('data-save-state')).toBe('dirty');
});

test.each([false, true])(
	'text typed while a note is being locked stays (auto: %s)',
	async (auto) => {
		if (auto) localStorage.setItem('titanos.notes.autosave', '1');
		const nas = notesNas([{ id: 'a', text: 'Tagebuch' }]);
		const key = newNoteKey();
		const unlock = await lockOn(nas, key);
		show();
		await open('Tagebuch');
		const area = await edit();
		const go = nas.hold(/^PUT /);
		await fireEvent.click(el('[data-lock]')!);
		await unlock();
		await waitFor(() => expect(nas.sent('PUT')).toHaveLength(1));
		await fireEvent.input(area, { target: { value: 'Tagebuch\ngeheim' } });
		// Longer than "Automatisch speichern" waits: nothing goes out plain meanwhile.
		await new Promise((r) => setTimeout(r, 800));
		expect(nas.sent('PUT')).toHaveLength(1);
		go();
		await waitFor(() => expect(nas.notes.get('a')!.locked).toBe(true));
		if (!auto) {
			await waitFor(() => expect(state()).toBe('dirty'));
			await fireEvent.click(el('[data-save]')!);
		}
		await waitFor(() => expect(nas.sent('PUT')).toHaveLength(2));
		await waitFor(() => expect(state()).toBe('saved'));
		expect(el<HTMLTextAreaElement>('[data-editor]')?.value).toBe('Tagebuch\ngeheim');
		for (const p of nas.sent('PUT')) expect(JSON.stringify(p.body)).not.toContain('geheim');
		expect(await decryptText(key, 'a', nas.notes.get('a')!.text)).toBe('Tagebuch\ngeheim');
	},
);

test('text typed while the lock is being removed stays', async () => {
	const { nas } = await openLocked();
	const area = await edit();
	const go = nas.hold(/^PUT /);
	await fireEvent.click(el('[data-more]')!);
	await fireEvent.click(el('[data-remove-lock]')!);
	await waitFor(() => expect(nas.sent('PUT')).toHaveLength(1));
	await fireEvent.input(area, { target: { value: 'Tagebuch\n\ngeheim, neu' } });
	go();
	await waitFor(() => expect(nas.notes.get('a')!.locked).toBe(false));
	await waitFor(() => expect(state()).toBe('dirty'));
	expect(el<HTMLTextAreaElement>('[data-editor]')?.value).toBe('Tagebuch\n\ngeheim, neu');
	await fireEvent.click(el('[data-save]')!);
	await waitFor(() => expect(nas.notes.get('a')!.text).toBe('Tagebuch\n\ngeheim, neu'));
});

test('removing the lock keeps "Rückgängig"', async () => {
	const { nas } = await openLocked();
	const area = await edit();
	await fireEvent.input(area, { target: { value: 'Tagebuch\n\ngeheim, neu' } });
	await fireEvent.click(el('[data-more]')!);
	await fireEvent.click(el('[data-remove-lock]')!);
	await waitFor(() => expect(nas.notes.get('a')!.locked).toBe(false));
	await waitFor(() => expect(state()).toBe('saved'));
	await fireEvent.keyDown(area, { key: 'z', ctrlKey: true });
	expect(el<HTMLTextAreaElement>('[data-editor]')?.value).toBe('Tagebuch\n\ngeheim');
});

test('a locked note whose saving lost its answer is compared decrypted', async () => {
	const { nas } = await openLocked();
	const area = await edit();
	const back = nas.lose(/^PUT /);
	await fireEvent.input(area, { target: { value: 'Tagebuch\n\ngeheim, neu' } });
	await fireEvent.click(el('[data-save]')!);
	await waitFor(() => expect(state()).toBe('error'));
	back();
	await fireEvent.click(el('[data-save]')!);
	await waitFor(() => expect(state()).toBe('saved'));
	expect(nas.notes.get('a')!.rev).toBe(2);
	expect(el<HTMLTextAreaElement>('[data-editor]')?.value).toBe('Tagebuch\n\ngeheim, neu');
});

test('a cancelled unlocking locks nothing', async () => {
	const nas = notesNas([
		{ id: 'a', text: 'Tagebuch' },
		{ id: 'b', text: 'Einkauf' },
	]);
	const unlock = await lockOn(nas);
	show();
	await open('Tagebuch');
	await fireEvent.click(el('[data-lock]')!);
	await unlock();
	await fireEvent.click(screen.getByRole('button', { name: 'Abbrechen' }));
	await open('Einkauf');
	await new Promise((r) => setTimeout(r, 300));
	expect(nas.sent('PUT')).toEqual([]);
});

test('an earlier version arriving late is not offered for another note', async () => {
	const nas = notesNas([
		{ id: 'a', text: 'Reise' },
		{ id: 'b', text: 'Einkauf' },
	]);
	const version = (title: string) => ({ rev: 1, saved: '2026-12-01T09:00:00Z', title, size: 3 });
	nas.give('GET /notes/notes/a/versions', { versions: [version('Reise alt')] });
	nas.give('GET /notes/notes/a/versions/1', { ...version('Reise alt'), text: 'Reise alt' });
	nas.give('GET /notes/notes/b/versions', { versions: [version('Einkauf alt')] });
	show();
	const versions = async () => {
		await fireEvent.click(el('[data-more]')!);
		await fireEvent.click(el('[data-versions]')!);
		await waitFor(() => expect(el('[data-version]')).not.toBeNull());
	};
	await open('Reise');
	await versions();
	const go = nas.hold(/versions\/1$/);
	await fireEvent.click(el('[data-version]')!);
	await fireEvent.click(screen.getAllByRole('button', { name: 'Schließen' }).at(-1)!);
	await open('Einkauf');
	await versions();
	go();
	await new Promise((r) => setTimeout(r, 20));
	expect(el('[data-version-text]')).toBeNull();
	expect(el('[data-version]')?.textContent).toContain('Einkauf alt');
});
