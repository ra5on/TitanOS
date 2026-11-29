import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
	effectiveSleep,
	overridesFrom,
	shortSerial,
	sleepBody,
	stepSleep,
} from '../src/routes/storage/disk-sleep.ts';

test('disk sleep resolves disk before volume before default, like titand', () => {
	const volumes = { tank: 10, cold: 0 };
	assert.deepEqual(effectiveSleep(30, volumes, undefined, undefined), {
		minutes: 30,
		origin: 'default',
	});
	assert.deepEqual(effectiveSleep(30, volumes, 'other', undefined), {
		minutes: 30,
		origin: 'default',
	});
	assert.deepEqual(effectiveSleep(30, volumes, 'tank', undefined), {
		minutes: 10,
		origin: 'volume',
	});
	assert.deepEqual(effectiveSleep(30, volumes, 'cold', undefined), {
		minutes: 0,
		origin: 'volume',
	});
	assert.deepEqual(effectiveSleep(30, volumes, 'tank', 0), { minutes: 0, origin: 'disk' });
	assert.deepEqual(effectiveSleep(0, volumes, 'cold', 120), { minutes: 120, origin: 'disk' });
	assert.deepEqual(effectiveSleep(0, {}, undefined, 60), { minutes: 60, origin: 'disk' });
});

test('saving sends only overrides of volumes and disks that exist now', () => {
	const stored = { 'serial:B': 5, 'serial:gone': 10, 'serial:A': 0 };
	assert.deepEqual(overridesFrom(stored, ['serial:A', 'serial:B', 'serial:C']), {
		'serial:A': 0,
		'serial:B': 5,
	});
	assert.deepEqual(
		JSON.stringify(overridesFrom({ b: 1, a: 2 }, ['b', 'a'])),
		JSON.stringify({ a: 2, b: 1 }),
	);
	assert.deepEqual(overridesFrom({}, ['a']), {});
});

test('long serial numbers are shortened to their end', () => {
	assert.equal(shortSerial('WD-123'), 'WD-123');
	assert.equal(shortSerial('WD-WCC4N7XYZ12345'), '…XYZ12345');
});

test('disk sleep texts exist in both languages', () => {
	// The base file and the texts of 1.44's page (features/storagevm).
	const texts = (lang) => ({
		...JSON.parse(readFileSync(new URL(`../src/lib/i18n/${lang}.json`, import.meta.url))),
		...JSON.parse(
			readFileSync(new URL(`../src/lib/i18n/features/storagevm.${lang}.json`, import.meta.url)),
		),
	});
	const de = texts('de');
	const en = texts('en');
	const dialog = readFileSync(
		new URL('../src/routes/storage/sleep/+page.svelte', import.meta.url),
		'utf8',
	);
	const keys = [...dialog.matchAll(/'((?:storage\.sleep|sleep\.)[A-Za-z.]+)'/g)].map(
		(match) => match[1],
	);
	assert.ok(keys.length > 10);
	for (const key of [...keys, 'error.unknown_disk_sleep_target']) {
		assert.ok(de[key], `de ${key}`);
		assert.ok(en[key], `en ${key}`);
	}
	assert.equal(de['storage.sleepFromVolume'], 'vom Volume');
	assert.equal(de['storage.sleepFromDefault'], 'Standard');
	assert.equal(de['storage.sleepFromDisk'], 'eigene');
});

// 1.44: the page Ruhezustand sends one change at a time, everything else as it is.
test('a change keeps the other values and only existing targets', () => {
	const status = {
		idleMinutes: 30,
		volumes: { Daten: 10, Alt: 60 },
		disks: { 'serial:A': 0, 'serial:Gone': 5 },
		listed: true,
		volumeStatus: [{ name: 'Daten' }, { name: 'Archiv' }],
		diskStatus: [{ id: 'serial:A' }, { id: 'serial:B' }, { id: '' }],
	};
	assert.deepEqual(sleepBody(status, { idleMinutes: 60 }), {
		idleMinutes: 60,
		volumes: { Daten: 10 },
		disks: { 'serial:A': 0 },
	});
	assert.deepEqual(sleepBody(status, { volume: ['Archiv', 0] }), {
		idleMinutes: 30,
		volumes: { Archiv: 0, Daten: 10 },
		disks: { 'serial:A': 0 },
	});
	assert.deepEqual(sleepBody(status, { volume: ['Daten', null], disk: ['serial:B', 120] }), {
		idleMinutes: 30,
		volumes: {},
		disks: { 'serial:A': 0, 'serial:B': 120 },
	});
	// Without listed disks only the default goes: the stored overrides stay.
	assert.deepEqual(sleepBody({ idleMinutes: 30, volumes: { Daten: 10 } }, { idleMinutes: 0 }), {
		idleMinutes: 0,
	});
});

test('the idle time steps through the times titand takes', () => {
	assert.equal(stepSleep(30, true), 60);
	assert.equal(stepSleep(30, false), 15);
	assert.equal(stepSleep(180, true), 180);
	assert.equal(stepSleep(5, false), 5);
	assert.equal(stepSleep(0, true), 5);
	assert.equal(stepSleep(45, false), 30);
});
