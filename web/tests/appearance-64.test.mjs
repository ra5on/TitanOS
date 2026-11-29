// PLAN 64: the simple appearance page – new optional fields, the global
// sliders and the dock's list in the settings.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
	accountLook,
	cssVariables,
	dataAttributes,
	defaultAppearance,
	globalLook,
	resolveAccent,
	resolvePalette,
	sanitizeAppearance,
	ACCENTS,
} from '../src/lib/theme/themes.ts';
import { contrast, saturate } from '../src/lib/theme/color.ts';
import {
	defaultDock,
	dockPinned,
	moveItem,
	sanitizeDesktop,
	sanitizeDock,
} from '../src/lib/desktop/prefs.ts';

test('colour strength: optional, 100 without it, limited to 50–150 (still read, §132)', () => {
	assert.equal(defaultAppearance().saturation, 100);
	// Stored by an older version: no field.
	const { saturation: _gone, ...old } = defaultAppearance();
	assert.equal(sanitizeAppearance(old).saturation, 100);
	assert.equal(sanitizeAppearance({ saturation: 20 }).saturation, 50);
	assert.equal(sanitizeAppearance({ saturation: 400 }).saturation, 150);
	assert.equal(sanitizeAppearance({ saturation: 'x' }).saturation, 100);
	assert.equal(sanitizeAppearance({ saturation: 87 }).saturation, 87);
	// Old fields are still read.
	const kept = sanitizeAppearance({
		...old,
		rTile: 20,
		rCtl: 4,
		glass: 60,
		nav: { layout: 'side' },
	});
	assert.equal(kept.rTile, 20);
	assert.equal(kept.rCtl, 4);
	assert.equal(kept.nav.layout, 'side');
});

test('the accent stays visible on light themes (3:1)', () => {
	const dark = defaultAppearance();
	const p = resolvePalette(dark, false);
	assert.equal(resolveAccent(dark, p).toLowerCase(), ACCENTS.blau.hex.toLowerCase());
	for (const accent of Object.keys(ACCENTS)) {
		const light = { ...defaultAppearance(), theme: 'hell', accent };
		const lp = resolvePalette(light, true);
		assert.ok(contrast(resolveAccent(light, lp), lp.bg) >= 3, `contrast of ${accent}`);
	}
	// Grey stays grey; hue and lightness stay.
	assert.equal(saturate('#808080', 1.5), '#808080');
	assert.equal(saturate('#6CB6FF', 1), '#6CB6FF');
});

test('the CSS variables for the desktop follow the transparency', () => {
	const a = accountLook({
		...defaultAppearance(),
		glass: 90,
		blur: 30,
		rTile: 28,
		saturation: 120,
	});
	const v = cssVariables(a, false);
	// §132: corners and colour strength are the standard whatever is stored.
	assert.equal(v['--radius-scale'], '1.00');
	assert.equal(v['--wallpaper-filter'], 'saturate(1.00)');
	assert.equal(v['--desk-blur'], '36px');
	// Desktop glass keeps text readable: at least 45 % opaque on dark themes.
	assert.match(v['--desk-surface'], /0\.45\)$/);
	const flat = cssVariables(globalLook({ ...a, glass: 0, blur: 0 }), false);
	assert.equal(flat['--desk-blur'], '0px');
});

test('§132: removed settings stay stored, the standard is applied', () => {
	// What an account may have set before 1.48.
	const stored = sanitizeAppearance({
		desktopProfile: 'kompakt',
		theme: 'eigen',
		custom: {
			bg: '#FFFFFF',
			surface: '#EEEEEE',
			header: '#DDDDDD',
			text: '#111111',
			border: '#999999',
		},
		shine: 55,
		rTile: 30,
		rCtl: 20,
		glow: 80,
		glowColor: '#FF0000',
		saturation: 140,
		menus: { own: true, glass: 10, blur: 2, shine: 50 },
		dialogs: { own: true, glass: 10, blur: 2, shine: 50, dim: 20 },
		// Settings that stay.
		accent: 'rose',
		glass: 60,
		blur: 22,
		font: 110,
		density: 'kompakt',
		motion: false,
	});
	// Still read as stored, so that older versions get them back (way back).
	assert.equal(stored.desktopProfile, 'kompakt');
	assert.equal(stored.theme, 'eigen');
	assert.equal(stored.custom.bg, '#FFFFFF');
	assert.equal(stored.rTile, 30);
	assert.equal(stored.saturation, 140);
	assert.equal(stored.glow, 80);
	assert.equal(stored.menus.own, true);
	assert.equal(stored.dialogs.dim, 20);
	// Shown exactly like the standard with the settings that stay.
	const standard = {
		...defaultAppearance(),
		accent: 'rose',
		glass: 60,
		blur: 22,
		font: 110,
		density: 'kompakt',
		motion: false,
	};
	for (const systemLight of [false, true]) {
		assert.deepEqual(
			cssVariables(accountLook(stored), systemLight),
			cssVariables(standard, systemLight),
		);
		assert.deepEqual(
			dataAttributes(accountLook(stored), systemLight),
			dataAttributes(standard, systemLight),
		);
	}
	// The dark variants show as Graphit; light and automatic stay.
	for (const theme of ['graphit', 'schwarz', 'mitternacht', 'eigen'])
		assert.equal(accountLook({ ...defaultAppearance(), theme }).theme, 'graphit');
	for (const theme of ['hell', 'auto'])
		assert.equal(accountLook({ ...defaultAppearance(), theme }).theme, theme);
	// Own colours no longer decide light or dark (wallpaper variant, dock preview).
	assert.equal(resolvePalette(stored, false).dark, true);
});

test('the sliders count everywhere: glass style, menus and dialogs follow them', () => {
	const old = sanitizeAppearance({
		style: 'outline',
		menus: { own: true, glass: 10 },
		dialogs: { own: true, glass: 10, dim: 40 },
	});
	const g = globalLook(old);
	assert.equal(g.style, 'glass');
	assert.equal(g.menus.own, false);
	assert.equal(g.dialogs.own, false);
	// The stored own values stay for the way back; the dimming stays.
	assert.equal(g.menus.glass, 10);
	assert.equal(g.dialogs.dim, 40);
	assert.equal(globalLook({ ...old, glass: 0, blur: 0 }).style, 'flat');
});

test('dock settings: order, sanitising and the standard set', () => {
	assert.deepEqual(moveItem(['a', 'b', 'c'], 0, 2), ['b', 'c', 'a']);
	assert.deepEqual(moveItem(['a', 'b', 'c'], 2, 0), ['c', 'a', 'b']);
	assert.deepEqual(moveItem(['a', 'b', 'c'], 1, 1), ['a', 'b', 'c']);
	assert.deepEqual(moveItem(['a', 'b'], 5, 0), ['a', 'b']);
	const d = sanitizeDock({
		show: false,
		pinned: ['app:files', 'app:files', '../x', 'docker:immich'],
		customPinned: true,
		size: 200,
		opacity: 5,
		magnify: 7,
		position: 'top',
	});
	assert.deepEqual(d, {
		show: false,
		pinned: ['app:files', 'docker:immich'],
		customPinned: true,
		size: 80,
		opacity: 30,
		magnify: 2,
		position: 'bottom',
		// PLAN 73: with the frame unless switched off.
		border: true,
	});
	assert.deepEqual(sanitizeDock(null), defaultDock());
	const prefs = sanitizeDesktop({});
	const known = new Set(['app:files', 'app:docker', 'app:settings']);
	assert.deepEqual(dockPinned(prefs, known), ['app:files', 'app:docker', 'app:settings']);
	prefs.dock = { ...prefs.dock, pinned: ['app:settings', 'app:gone'], customPinned: true };
	assert.deepEqual(dockPinned(prefs, known), ['app:settings']);
});
