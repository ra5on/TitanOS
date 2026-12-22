// 1.80: the enter page's "not answering yet" keeps the window of an app with
// its own stream waiting instead of the remote view. What Nod (up to 2.05, an
// app of its own per account) left on the desktop stays harmless.
import { afterEach, expect, test } from 'vitest';
import { directAnswer, hasOwnStream } from '#lib/desktop/direct.ts';
import { phoneLayout, sanitizePhone } from '#lib/desktop/phone-home.ts';
import { arrangeIcons, dockPinned, sanitizeDesktop } from '#lib/desktop/prefs.ts';
import { loadDesktop, wm } from '#lib/desktop/wm.svelte.ts';

test('the enter page says reached or not answering yet', () => {
	expect(directAnswer({ type: 'titanos-direct', ok: true })).toBe('ok');
	// NAS before 1.80 send no ok at all: reached.
	expect(directAnswer({ type: 'titanos-direct' })).toBe('ok');
	expect(directAnswer({ type: 'titanos-direct', ok: false, reason: 'no_answer' })).toBe('waiting');
	expect(directAnswer({ type: 'other', ok: true })).toBe(null);
	expect(directAnswer('titanos-direct')).toBe(null);
});

const NOD = 'docker:nod-ab12cd34ef';
const WINDOWS = 'titanos.desktop.windows.';

afterEach(() => {
	localStorage.removeItem(WINDOWS);
	wm.windows = [];
});

test('a stored window of Nod does not come back, other Docker apps do', () => {
	const stored = [NOD, 'docker:immich', 'docker:nodered', 'docker:nod-red'].map((app, i) => ({
		id: 'w' + i,
		app,
		href: 'https://' + app.slice(7) + '.titan.local',
		title: app.slice(7),
		z: 40 - i,
	}));
	localStorage.setItem(WINDOWS, JSON.stringify(stored));
	loadDesktop();
	expect(wm.windows.map((w) => w.app).sort()).toEqual([
		'docker:immich',
		'docker:nod-red',
		'docker:nodered',
	]);
	// The window that stays in front has the focus, not the one left out.
	expect(wm.focused).toBe('w1');
});

test('Nod in the dock, on the desktop and on the phone shows nothing', () => {
	const available = [
		{ key: 'app:files', label: 'Dateien', kind: 'system' },
		{ key: 'docker:immich', label: 'immich', kind: 'docker' },
	];
	const known = new Set(available.map((a) => a.key));
	const prefs = sanitizeDesktop({
		icons: [NOD, 'app:files'],
		customIcons: true,
		sort: 'free',
		dock: { pinned: [NOD, 'docker:immich'], customPinned: true },
	});
	expect(dockPinned(prefs, known)).toEqual(['docker:immich']);
	expect(arrangeIcons(prefs, available)).toEqual(['app:files']);
	const phone = sanitizePhone({
		custom: true,
		pages: [[NOD, 'app:files', 'folder:f']],
		folders: [{ id: 'f', name: 'KI', apps: [NOD] }],
		dock: { apps: [NOD, 'docker:immich'], custom: true },
	});
	const shown = phoneLayout(phone, [...known], 40);
	expect(shown.dock).toEqual(['docker:immich']);
	expect(shown.folders).toEqual([]);
	expect(shown.pages.flat()).not.toContain(NOD);
	// An old list of apps from the NAS would open in the remote view.
	expect(hasOwnStream('nod')).toBe(false);
});
