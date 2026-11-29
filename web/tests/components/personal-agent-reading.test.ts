import { expect, test } from 'vitest';
import { fireEvent, render } from '@testing-library/svelte';
import { setLocale } from '#lib/i18n/index.svelte.ts';
import ReadingRights from '#lib/personal-agent/ReadingRights.svelte';
import { isRead, readingRights, readingState } from '#lib/personal-agent/reading.ts';
import type { Capability, Level } from '#lib/personal-agent/api.ts';

const cap = (id: string, ceiling: Level = 'auto', preferred: Level = 'auto'): Capability => ({
	id,
	title: id,
	app: id.split('.')[0],
	sensitive: false,
	effective: preferred,
	ceiling,
	preferred,
});
const caps = [
	cap('mail.search'),
	cap('nas.docker.read'),
	cap('nas.system.read'),
	cap('web.search'),
	// The selection-based reading of files: its limit stays "ask".
	cap('files.read', 'ask', 'ask'),
	cap('web.free', 'auto', 'ask'),
	cap('calendar.update', 'ask', 'ask'),
	cap('mail.new', 'ask', 'ask'),
];

test('reading covers mail, files, the NAS and the web – not changes, not web.free', () => {
	expect(caps.filter(isRead).map((c) => c.id)).toEqual([
		'mail.search',
		'nas.docker.read',
		'nas.system.read',
		'web.search',
		'files.read',
	]);
});

test('the main choice writes every read right, capped by the limit', () => {
	const ask = readingRights(caps, { 'mail.new': 'ask' }, 'ask');
	expect(ask).toEqual({
		'mail.new': 'ask',
		'mail.search': 'ask',
		'nas.docker.read': 'ask',
		'nas.system.read': 'ask',
		'web.search': 'ask',
		'files.read': 'ask',
	});
	const auto = readingRights(caps, ask, 'auto');
	expect(auto['files.read']).toBe('ask');
	expect(auto['nas.docker.read']).toBe('auto');
	expect(auto['web.free']).toBeUndefined();
	expect(readingState(caps, auto).kind).toBe('auto');
	expect(readingState(caps, ask).kind).toBe('ask');
	// The default (nothing chosen) is reading without asking.
	expect(readingState(caps, {}).kind).toBe('auto');
});

test('one area set apart shows "Gemischt" with the counts, in words', async () => {
	setLocale('de');
	let saved: Record<string, Level> | null = null;
	const rights: Record<string, Level> = { 'nas.docker.read': 'ask', 'mail.search': 'never' };
	expect(readingState(caps, rights)).toEqual({
		kind: 'mixed',
		counts: { auto: 2, ask: 2, never: 1 },
	});
	const { container, getByText } = render(ReadingRights, {
		caps,
		rights,
		onrights: (r: Record<string, Level>) => (saved = r),
	});
	expect(container.querySelector('[role="status"]')?.textContent).toContain(
		'Gemischt: 2 ohne Nachfrage, 2 mit Nachfrage, 1 nie.',
	);
	for (const b of container.querySelectorAll('.pa-filterbar button'))
		expect(b.getAttribute('aria-pressed')).toBe('false');
	expect(container.querySelectorAll('select').length).toBe(5);
	await fireEvent.click(getByText('Lesen ohne Nachfrage'));
	expect(saved).toMatchObject({
		'nas.docker.read': 'auto',
		'mail.search': 'auto',
		'files.read': 'ask',
	});
});

test('the chosen state is pressed and said in English as well', () => {
	setLocale('en');
	const { container } = render(ReadingRights, { caps, rights: {}, onrights: () => {} });
	const pressed = container.querySelector('button[aria-pressed="true"]');
	expect(pressed?.textContent).toContain('Read without asking');
	expect(container.querySelector('[role="status"]')?.textContent).toContain(
		'The Agent reads without asking.',
	);
	setLocale('de');
});
