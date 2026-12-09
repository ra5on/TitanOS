// 1.94: Kyce is built into TitanOS – its German texts say "du", and nothing
// of the phone pairing or the app per account (App-Center, Instanz) is left.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const dir = new URL('../src/lib/i18n/', import.meta.url).pathname;
const de = {
	...JSON.parse(readFileSync(dir + 'features/kyce.de.json', 'utf8')),
	...JSON.parse(readFileSync(dir + 'features/kyceapp.de.json', 'utf8')),
	...Object.fromEntries(
		Object.entries(JSON.parse(readFileSync(dir + 'de.json', 'utf8'))).filter(([k]) =>
			/kyce/i.test(k),
		),
	),
};

test('the German Kyce texts say du, never Sie', () => {
	for (const [key, text] of Object.entries(de))
		assert.ok(!/\b(Sie|Ihnen|Ihr|Ihre|Ihren|Ihrem|Ihrer)\b/.test(text), `${key}: ${text}`);
});

test('no phone pairing, App-Center or instance left in the Kyce texts', () => {
	for (const [key, text] of Object.entries(de))
		assert.ok(
			!/Handy|Kopplung|gekoppelt|koppeln|Instanz|App-Center/i.test(text),
			`${key}: ${text}`,
		);
});

test('every Kyce key exists in both languages', () => {
	for (const name of ['kyce', 'kyceapp']) {
		const a = Object.keys(JSON.parse(readFileSync(dir + `features/${name}.de.json`, 'utf8')));
		const b = Object.keys(JSON.parse(readFileSync(dir + `features/${name}.en.json`, 'utf8')));
		assert.deepEqual(a.sort(), b.sort(), name);
	}
});
