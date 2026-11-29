// 1.51 (§138-4, owner 29.11.2026 "wie am Handy"): the pages of the settings
// have no side bar in a window; a round back button leads one level up.
import { expect, test } from 'vitest';
import { pageDrawsSide, SYSTEM_APPS } from '#lib/desktop/apps.ts';
import { settingsBackHref } from '#lib/settings-search.ts';

const app = (id: string) => SYSTEM_APPS.find((a) => a.id === id)!;

test('no page of the settings shows the side bar of the window', () => {
	const side = app('settings').side;
	for (const path of [
		'/settings',
		'/settings/',
		'/settings/speech',
		'/settings/network',
		'/settings/backups/coverage',
		'/settings/backups/restore',
		'/settings/users',
	])
		expect(pageDrawsSide(side, path), path).toBe(true);
	// Only its own addresses: a look-alike path is no page of the settings.
	expect(pageDrawsSide(side, '/settingsx')).toBe(false);
	// The entries stay for the phone's ⋯ menu and the menu bar.
	expect(side.length).toBeGreaterThan(1);
});

test('other programs keep their side bars', () => {
	expect(pageDrawsSide(app('calendar').side, '/calendar')).toBe(true);
	expect(pageDrawsSide(app('calendar').side, '/calendar/iphone')).toBe(false);
	expect(pageDrawsSide(app('contacts').side, '/contacts/iphone')).toBe(false);
	const docker = SYSTEM_APPS.find((a) => a.paths.includes('/docker'));
	if (docker) expect(pageDrawsSide(docker.side, '/docker')).toBe(false);
});

test('the back button leads to the area, a page below a page to that page', () => {
	expect(settingsBackHref('/settings/speech', true)).toBe('/settings?area=smarthome');
	expect(settingsBackHref('/settings/network/', true)).toBe('/settings?area=network');
	expect(settingsBackHref('/settings/backups/coverage', true)).toBe('/settings/backups');
	expect(settingsBackHref('/settings/about', false)).toBe('/settings?area=system');
	expect(settingsBackHref('/settings/unknown', true)).toBe('/settings');
	expect(settingsBackHref('/settings', true)).toBe('/settings');
});
