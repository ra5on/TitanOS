import { expect, test } from 'vitest';
import { render } from '@testing-library/svelte';
import { setLocale } from '#lib/i18n/index.svelte.ts';
import JobDetail from '#lib/personal-agent/JobDetail.svelte';
import { proposalView, when } from '#lib/personal-agent/proposal.ts';
import type { Capability, Job } from '#lib/personal-agent/api.ts';

const at = '2026-11-29T10:00:00Z';
const caps: Capability[] = [
	{
		id: 'calendar.create',
		title: 'Termin anlegen',
		app: 'calendar',
		sensitive: false,
		effective: 'ask',
		ceiling: 'ask',
	},
	{
		id: 'nas.files.change',
		title: 'Dateien anlegen',
		app: 'nas',
		sensitive: true,
		effective: 'ask',
		ceiling: 'ask',
	},
	{
		id: 'nas.home.change',
		title: 'Home Assistant schalten',
		app: 'home',
		sensitive: false,
		effective: 'ask',
		ceiling: 'ask',
	},
	{
		id: 'nas.backups.change',
		title: 'Sicherungen starten',
		app: 'nas',
		sensitive: true,
		effective: 'ask',
		ceiling: 'ask',
	},
];
const waiting = (tool: string, data: unknown, args?: unknown): Job => ({
	id: 'p1',
	parent: 'a1',
	request: { tool, requestId: 'r', chatId: 'c1', args: args as Record<string, unknown> },
	status: 'waiting',
	phase: 'approval',
	token: 'tok',
	preview: { title: 'x', text: 'folder.create (path=Fotos 2026, root=share/Medien)', data },
	created: at,
	updated: at,
	seen: true,
});
const call = (tool: string, args: Record<string, unknown>) => ({ tool, args });

test('calendar create: title, day and times, the calendar by its name', () => {
	setLocale('de');
	const job = waiting('calendar.create', {
		collection: 'k-7f3a',
		collectionName: 'Privat',
		title: 'Zahnarzt',
		start: '2026-12-02T15:00',
		end: '2026-12-02T16:00',
		location: 'Praxis Dr. Weiß, Hauptstraße 1',
	});
	const v = proposalView(job, caps)!;
	expect(v.sentence).toBe('Termin anlegen: „Zahnarzt“');
	expect(v.summary).toBe('Termin anlegen: „Zahnarzt“ · Mi., 2. Dez. 2026, 15:00–16:00 · Privat');
	expect(v.rows).toContainEqual({ label: 'Ort', value: 'Praxis Dr. Weiß, Hauptstraße 1' });
	expect(v.rows.map((r) => r.value).join(' ')).not.toContain('k-7f3a');
	setLocale('en');
	expect(proposalView(job, caps)!.summary).toBe(
		'Add event: “Zahnarzt” · Wed, 2 Dec 2026, 15:00–16:00 · Privat',
	);
	setLocale('de');
	expect(when('2026-12-24', '2026-12-27', true)).toBe(
		'Do., 24. Dez. 2026 – Sa., 26. Dez. 2026 (ganztägig)',
	);
});

test('folder create: the place as the file manager shows it', () => {
	setLocale('de');
	const data = call('folder_create', {
		root: 'share/Medien',
		path: 'Fotos 2026',
		reason: 'Für die Fotos',
	});
	const v = proposalView(waiting('nas.files.change', data), caps)!;
	expect(v.sentence).toBe('Ordner anlegen: Medien › Fotos 2026');
	expect(v.rows).toEqual([{ label: 'Grund', value: 'Für die Fotos' }]);
});

test('Home Assistant: the device in words and the values with labels', () => {
	setLocale('de');
	const data = {
		...call('ha_call', {
			domain: 'light',
			service: 'turn_on',
			entities: ['light.wohnzimmer'],
			data: { brightness_pct: 40 },
			reason: 'Gewünscht',
		}),
		action: { key: 'ha.call', method: 'POST', path: '/api/v1/homeassistant/call' },
	};
	const v = proposalView(waiting('nas.home.change', data), caps)!;
	expect(v.sentence).toBe('Licht Wohnzimmer einschalten');
	expect(v.rows).toContainEqual({ label: 'Geräte', value: 'light.wohnzimmer' });
	expect(v.rows).toContainEqual({ label: 'Werte', value: 'Helligkeit (%): 40' });
	setLocale('en');
	expect(proposalView(waiting('nas.home.change', data), caps)!.sentence).toBe(
		'Turn on Light Wohnzimmer',
	);
	setLocale('de');
});

test('a catalog action without a sentence lists its arguments in words, never JSON', () => {
	setLocale('de');
	const data = call('backup_restore_files_v2', {
		job: 'nachts',
		paths: ['/home/a.txt', '/home/b.txt'],
		overwrite: false,
		options: { readData: 10 },
	});
	const v = proposalView(waiting('nas.backups.change', data), caps)!;
	expect(v.sentence).toBe('Sicherungen starten und wiederherstellen');
	expect(v.rows).toEqual([
		{ label: 'Sicherung', value: 'nachts' },
		{ label: 'Dateien', value: '/home/a.txt, /home/b.txt' },
		{ label: 'Overwrite', value: 'Nein' },
		{ label: 'Options', value: 'Gelesene Daten (%): 10' },
	]);
	for (const r of v.rows) expect(r.value).not.toMatch(/[{}[\]"]/);
});

test('the approval card shows the sentence and rows, not the call', () => {
	setLocale('de');
	const job = waiting(
		'nas.files.change',
		call('folder_create', { root: 'share/Medien', path: 'Fotos 2026', reason: 'x' }),
	);
	const { container } = render(JobDetail, { job, caps, onaction: () => {}, oncue: () => {} });
	const text = container.textContent ?? '';
	expect(container.querySelector('.pa-proposal-sentence')?.textContent).toBe(
		'Ordner anlegen: Medien › Fotos 2026',
	);
	expect(text).not.toContain('folder.create (');
	expect(text).not.toContain('"root"');
	expect(text).not.toMatch(/\btool\b|\bargs\b/);
});
