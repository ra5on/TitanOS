// PLAN 61: the desktop's stored settings, its programs and their pages.
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { kyceVisible } from '#lib/kyce/visible.ts';
import { expect, test } from 'vitest';
import {
	appAllowed,
	appForPath,
	launchAppForPath,
	sideActive,
	SYSTEM_APPS,
} from '#lib/desktop/apps.ts';
import {
	arrangeIcons,
	defaultDesktop,
	dockPinned,
	dropIcon,
	placeIcons,
	placeWidget,
	sanitizeDesktop,
	GPU_VALUES,
	isGpuWidget,
	menuMove,
	menuSorted,
} from '#lib/desktop/prefs.ts';
import { widgetDims } from '#lib/desktop/desk-ops.ts';
import de from '#lib/i18n/features/desktop.de.json';
import en from '#lib/i18n/features/desktop.en.json';

test('broken or foreign settings fall back to the standard', () => {
	expect(sanitizeDesktop(null)).toEqual(defaultDesktop());
	const v = sanitizeDesktop({
		icons: ['app:docker', '../x', 42, 'app:docker'],
		widgets: [
			{ id: 'a', kind: 'clock', x: 3, y: 2, w: 999, h: 1 },
			{ id: 'b', kind: 'evil', x: 0, y: 0, w: 5, h: 5 },
		],
		wallpaper: { source: 'builtin', id: 'nope' },
		lockMinutes: -5,
		layouts: [
			{
				id: 'l1',
				name: 'x',
				windows: [{ app: 'app:docker', href: '//evil.example', x: 0, y: 0, w: 1, h: 1 }],
			},
		],
	});
	expect(v.icons).toEqual(['app:docker']);
	expect(v.widgets).toEqual([{ id: 'a', kind: 'clock', x: 3, y: 2, w: 60, h: 3 }]);
	expect(v.wallpaper).toEqual({ source: 'builtin', id: 'wave', live: true });
	expect(v.lockMinutes).toBe(0);
	expect(v.layouts[0].windows).toEqual([]);
});

test('icons: the standard set, folders take their programs, own order wins', () => {
	const available = [
		{ key: 'app:files', label: 'Dateien', kind: 'system' },
		{ key: 'docker:immich', label: 'immich', kind: 'docker' },
		{ key: 'app:docker', label: 'Docker', kind: 'system' },
	];
	const prefs = defaultDesktop();
	expect(arrangeIcons(prefs, available)).toEqual(['app:files', 'app:docker', 'docker:immich']);
	prefs.folders = [{ id: 'f', name: 'Medien', apps: ['docker:immich'] }];
	expect(arrangeIcons(prefs, available)).toEqual(['app:files', 'app:docker', 'folder:f']);
	prefs.sort = 'free';
	prefs.customIcons = true;
	prefs.icons = ['docker:immich', 'app:gone', 'app:files'];
	expect(arrangeIcons(prefs, available)).toEqual(['docker:immich', 'app:files']);
});

test('widgets are placed where nothing else is, beside the icons', () => {
	const at = placeWidget([{ id: 'a', kind: 'clock', x: 10, y: 0, w: 10, h: 5 }], 10, 5, 40, 10);
	expect(at).toEqual({ x: 20, y: 0 });
});

test('every page of TitanOS belongs to a program', () => {
	const routes: string[] = [];
	const walk = (dir: string, base: string) => {
		for (const name of readdirSync(dir)) {
			const path = join(dir, name);
			if (statSync(path).isDirectory()) walk(path, `${base}/${name}`);
			else if (name === '+page.svelte') routes.push(base || '/');
		}
	};
	walk('src/routes', '');
	const unowned = routes
		// /welcome and /share (PLAN 70, files shared to the phone app) stand alone,
		// so does /nod (1.80: the account's own Nod as a page of its own).
		.filter((r) => !r.includes('[') && !['/welcome', '/share', '/nod', '/'].includes(r))
		.filter((r) => !appForPath(r));
	expect(unowned).toEqual([]);
	expect(appForPath('/docker/networks')?.id).toBe('docker');
	expect(appForPath('/settings/backups/data')?.id).toBe('backup');
	expect(appForPath('/settings/updates')?.id).toBe('settings');
});

test('side bar marks the most specific page', () => {
	const docker = SYSTEM_APPS.find((a) => a.id === 'docker')!;
	const active = docker.side.filter((i) => sideActive(i, '/docker/networks', docker.side));
	expect(active.map((i) => ('href' in i ? i.href : ''))).toEqual(['/docker/networks']);
});

test('roles and services decide which programs an account sees', () => {
	const docker = SYSTEM_APPS.find((a) => a.id === 'docker')!;
	expect(appAllowed(docker, 'user', {})).toBe(false);
	expect(appAllowed(docker, 'admin', { docker: false })).toBe(false);
	// 1.94: the program "agent" is the built-in Kyce, shown once a model is
	// chosen (kyceApp) – also while stopped or switched off for the account
	// (kyce false), so its page can say why.
	const kyce = SYSTEM_APPS.find((a) => a.id === 'agent')!;
	expect(kyce.href).toBe('/kyce');
	expect(appAllowed(kyce, 'user', { kyceApp: false })).toBe(false);
	// 1.98 (owner 10.12.2026): hidden in TitanOS while kyceVisible is false.
	expect(appAllowed(kyce, 'user', { kyceApp: true, kyce: false })).toBe(kyceVisible);
});

test('German and English texts have the same keys', () => {
	expect(Object.keys(en).sort()).toEqual(Object.keys(de).sort());
	void readFileSync;
});

test('PLAN 62: icons keep their places in free mode and fill gaps otherwise', () => {
	const keys = ['a', 'b', 'c', 'd'];
	const sorted = placeIcons(keys, { sort: 'kind', iconPos: { a: { c: 5, r: 5 } } }, 3, 10);
	expect([...sorted.values()]).toEqual([
		{ c: 0, r: 0 },
		{ c: 0, r: 1 },
		{ c: 0, r: 2 },
		{ c: 1, r: 0 },
	]);
	const free = placeIcons(
		keys,
		{ sort: 'free', iconPos: { a: { c: 4, r: 1 }, b: { c: 4, r: 1 }, c: { c: 99, r: 99 } } },
		3,
		6,
	);
	expect(free.get('a')).toEqual({ c: 4, r: 1 });
	// The same cell twice: the second icon moves to the first free one.
	expect(free.get('b')).toEqual({ c: 0, r: 0 });
	// Off a smaller screen: pulled back inside.
	expect(free.get('c')).toEqual({ c: 5, r: 2 });
	expect(free.get('d')).toEqual({ c: 0, r: 1 });
});

test('PLAN 62: dock and bar settings are checked', () => {
	const v = sanitizeDesktop({
		dock: {
			show: false,
			pinned: ['app:files', '../x'],
			size: 500,
			opacity: 1,
			magnify: 9,
			position: 'top',
		},
		iconPos: { 'app:files': { c: 2, r: 3 }, '../x': { c: 1, r: 1 }, bad: 5 },
		widgetsHidden: true,
		barSize: 'xl',
	});
	expect(v.dock).toEqual({
		show: false,
		pinned: ['app:files'],
		customPinned: false,
		size: 80,
		opacity: 30,
		magnify: 2,
		position: 'bottom',
		// PLAN 73: with the frame unless switched off.
		border: true,
	});
	expect(v.iconPos).toEqual({ 'app:files': { c: 2, r: 3 } });
	expect(v.widgetsHidden).toBe(true);
	expect(v.barSize).toBe('m');
	const prefs = defaultDesktop();
	expect(dockPinned(prefs, new Set(['app:files', 'app:docker']))).toEqual([
		'app:files',
		'app:docker',
	]);
	prefs.dock.customPinned = true;
	prefs.dock.pinned = ['docker:immich', 'app:gone'];
	expect(dockPinned(prefs, new Set(['docker:immich']))).toEqual(['docker:immich']);
});

test('PLAN 65-10: icons keep their stored places when the window shrinks and grows', () => {
	const keys = ['a', 'b', 'c', 'd'];
	const prefs = {
		sort: 'free' as const,
		iconPos: { a: { c: 0, r: 0 }, b: { c: 9, r: 0 }, c: { c: 9, r: 4 }, d: { c: 3, r: 1 } },
	};
	const big = placeIcons(keys, prefs, 6, 12);
	expect(Object.fromEntries(big)).toEqual(prefs.iconPos);
	// Smaller: b and c are shown inside, near their place; a and d stay put.
	const small = placeIcons(keys, prefs, 3, 5);
	expect(small.get('a')).toEqual({ c: 0, r: 0 });
	expect(small.get('d')).toEqual({ c: 3, r: 1 });
	expect(small.get('b')).toEqual({ c: 4, r: 0 });
	expect(small.get('c')).toEqual({ c: 4, r: 2 });
	// A stand-in never takes the cell of an icon whose own place fits.
	const crowded = placeIcons(
		['x', 'y'],
		{ sort: 'free', iconPos: { x: { c: 20, r: 0 }, y: { c: 4, r: 0 } } },
		3,
		5,
	);
	expect(crowded.get('y')).toEqual({ c: 4, r: 0 });
	expect(crowded.get('x')).toEqual({ c: 4, r: 1 });

	// Dragging d in the small window writes only d; b and c keep their places.
	const stored = dropIcon(prefs, small, 'd', { c: 1, r: 2 });
	expect(stored).toEqual({ ...prefs.iconPos, d: { c: 1, r: 2 } });
	// Grown again: everything else is back where it was.
	const back = placeIcons(keys, { sort: 'free', iconPos: stored }, 6, 12);
	expect(back.get('b')).toEqual({ c: 9, r: 0 });
	expect(back.get('c')).toEqual({ c: 9, r: 4 });
	expect(back.get('d')).toEqual({ c: 1, r: 2 });

	// Onto another icon: the two swap, nothing else changes.
	const swapped = dropIcon(prefs, small, 'a', { c: 3, r: 1 }, 'd');
	expect(swapped).toEqual({ ...prefs.iconPos, a: { c: 3, r: 1 }, d: { c: 0, r: 0 } });

	// From a sorted desktop: the shown places become the stored ones, then the move.
	const sorted = placeIcons(keys, { sort: 'kind', iconPos: {} }, 3, 5);
	const first = dropIcon({ sort: 'kind', iconPos: {} }, sorted, 'a', { c: 4, r: 2 });
	expect(first).toEqual({
		a: { c: 4, r: 2 },
		b: { c: 0, r: 1 },
		c: { c: 0, r: 2 },
		d: { c: 1, r: 0 },
	});

	// A new icon fills a free cell and moves nobody.
	const added = placeIcons([...keys, 'e'], prefs, 6, 12);
	for (const k of keys)
		expect(added.get(k)).toEqual(prefs.iconPos[k as keyof typeof prefs.iconPos]);
	expect(added.get('e')).toEqual({ c: 0, r: 1 });
});

test('PLAN 79-10/79-11: bar load and the order of the menu are checked', () => {
	expect(sanitizeDesktop({}).barLoad).toBe(true);
	expect(sanitizeDesktop({ barLoad: false }).barLoad).toBe(false);
	expect(sanitizeDesktop({ barLoad: 'no' }).barLoad).toBe(true);
	expect(sanitizeDesktop({}).menuOrder).toEqual([]);
	expect(
		sanitizeDesktop({ menuOrder: ['app:files', 7, 'bad key', 'docker:immich', 'app:files'] })
			.menuOrder,
	).toEqual(['app:files', 'docker:immich']);
});

test('PLAN 79-11: the menu is sorted A–Z until the account orders it', () => {
	const programs = [
		{ key: 'app:vms', label: 'Virtuelle Maschinen' },
		{ key: 'docker:immich', label: 'immich' },
		{ key: 'app:files', label: 'Dateien' },
		{ key: 'app:appcenter', label: 'App-Center' },
	];
	const keys = (order: string[]) => menuSorted(programs, order, 'de').map((p) => p.key);
	// Capital and small letters sort together.
	expect(keys([])).toEqual(['app:appcenter', 'app:files', 'docker:immich', 'app:vms']);
	// An own order counts; a program it does not know follows A–Z, a vanished one is skipped.
	expect(keys(['app:vms', 'docker:gone', 'app:files'])).toEqual([
		'app:vms',
		'app:files',
		'app:appcenter',
		'docker:immich',
	]);
	// Moving: in front of another program, or to the end; nothing else changes place.
	const az = keys([]);
	expect(menuMove(az, 'app:vms', 'app:files')).toEqual([
		'app:appcenter',
		'app:vms',
		'app:files',
		'docker:immich',
	]);
	expect(menuMove(az, 'app:appcenter', null)).toEqual([
		'app:files',
		'docker:immich',
		'app:vms',
		'app:appcenter',
	]);
	expect(menuMove(az, 'app:files', 'app:files')).toEqual(az);
	expect(menuMove(az, 'app:nothing', 'app:files')).toEqual(az);
});

test('PLAN 79-5: graphics widgets keep their hidden values and device', () => {
	const widget = (extra: Record<string, unknown>) =>
		sanitizeDesktop({
			widgets: [{ id: 'w1', kind: 'gpu', x: 0, y: 0, w: 17, h: 16, ...extra }],
		}).widgets[0];
	expect(widget({})).toEqual({ id: 'w1', kind: 'gpu', x: 0, y: 0, w: 17, h: 16 });
	expect(widget({ hide: ['power', 'nonsense', 'clock'], device: '0000:01:00.0' })).toEqual({
		id: 'w1',
		kind: 'gpu',
		x: 0,
		y: 0,
		w: 17,
		h: 16,
		hide: ['power', 'clock'],
		device: '0000:01:00.0',
	});
	expect(widget({ device: '<script>' }).device).toBeUndefined();
	// Other widgets carry neither.
	const clock = sanitizeDesktop({
		widgets: [{ id: 'w2', kind: 'clock', x: 0, y: 0, w: 12, h: 5, hide: ['usage'], device: '0' }],
	}).widgets[0];
	expect(clock.hide).toBeUndefined();
	expect(clock.device).toBeUndefined();
	expect(isGpuWidget('igpu') && isGpuWidget('npu') && !isGpuWidget('cpuram')).toBe(true);
	expect(GPU_VALUES).toEqual(['usage', 'history', 'temperature', 'memory', 'power', 'clock']);
	expect(widgetDims('gpu', 'm')[1]).toBeGreaterThan(widgetDims('clock', 'm')[1]);
});

// Unabhängige Durchsicht 1.13, A-5: only paths of this UI open in a window
// or page; what the URL parser reads as another host never counts.
test('ownPath refuses what the URL parser takes for another host', async () => {
	const { ownPath } = await import('#lib/desktop/frame.ts');
	for (const ok of ['/', '/mail', '/contacts?list=a:b', '/calendar#x', '/files/a%5Cb'])
		expect(ownPath(ok), ok).toBe(true);
	for (const bad of [
		'//evil.example',
		'/\\evil.example',
		'/\\/evil.example',
		'\\\\evil.example',
		'/\t/evil.example',
		'/\n/evil.example',
		'/\r/evil.example',
		'/x\u0000y',
		'/x\u007fy',
		'/api/v1/system',
		'https://evil.example/',
		'javascript:alert(1)',
		'mail',
		'',
	])
		expect(ownPath(bad), JSON.stringify(bad)).toBe(false);
});

test('a disabled service still has a settings window for its authorized administrator', () => {
	expect(launchAppForPath('/settings/viewer', 'owner', { docker: false })?.id).toBe('settings');
	expect(launchAppForPath('/settings/viewer', 'user', { docker: false })).toBeUndefined();
	expect(launchAppForPath('/settings/viewer', 'admin', { docker: true })?.id).toBe('docker');
	expect(launchAppForPath('/agent', 'owner', { agent: true })).toBeUndefined();
	expect(launchAppForPath('/mail', 'owner', { mail: false })).toBeUndefined();
});

test('widget cells are skipped while saved icon positions survive', () => {
	const prefs = { sort: 'free' as const, iconPos: { a: { c: 1, r: 0 }, b: { c: 0, r: 0 } } };
	const keys = ['a', 'b', 'c'];
	const blocked = new Set(['1:0', '1:1']);
	const compact = placeIcons(keys, prefs, 2, 3, blocked);
	expect(compact.size).toBe(3);
	expect(compact.get('b')).toEqual(prefs.iconPos.b);
	for (const { c, r } of compact.values()) expect(blocked.has(c + ':' + r)).toBe(false);
	expect(placeIcons(keys, prefs, 2, 3).get('a')).toEqual({ c: 1, r: 0 });
});
