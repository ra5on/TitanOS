import { afterEach, expect, test, vi } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/svelte';
import { reply } from './fetch.ts';
import { setLocale } from '#lib/i18n/index.svelte.ts';
import UnattendedSettings from '#lib/personal-agent/UnattendedSettings.svelte';
import TaskRuns from '#lib/personal-agent/TaskRuns.svelte';
import { resolveUnattended, unattendedPatch } from '#lib/personal-agent/unattended.ts';
import type { Capability, Settings, Task } from '#lib/personal-agent/api.ts';

// 1.83 (AP E-a): "Selbstständige Läufe" and the autonomy profile of a task.

afterEach(() => vi.unstubAllGlobals());

const base: Settings = {
	rights: {},
	paused: false,
	theme: 'system',
	motion: 'full',
	dotSize: 10,
	colors: {},
};
const changeFree: Capability = {
	id: 'change.free',
	title: 'change.free',
	app: 'agent',
	sensitive: false,
	effective: 'ask',
	ceiling: 'auto',
	preferred: 'ask',
};

test('the defaults are the table of E.2, as titand reads them', () => {
	const legacy = resolveUnattended(undefined);
	expect(legacy.saved).toBe(false);
	expect(legacy.enabled).toBe(true);
	expect(legacy.classes).toEqual({
		read: 'auto',
		own_low: 'auto',
		own_change: 'ask',
		critical: 'ask',
	});
	expect(legacy.foreign.own_low).toBe('auto');
	expect([legacy.approvalDays, legacy.maxPending, legacy.maxPendingAccount]).toEqual([3, 20, 50]);
	expect(legacy.resumeAuto).toBe(true);
	const v = resolveUnattended({
		enabled: false,
		classes: { critical: 'never', read: 'zzz' as never },
		foreign: { own_low: 'ask' },
		approvalDays: 99,
		maxPending: 5,
	});
	expect(v.saved).toBe(true);
	expect(v.enabled).toBe(false);
	expect(v.classes.critical).toBe('never');
	expect(v.classes.read).toBe('ask'); // invalid counts as ask, never looser
	expect(v.foreign.own_low).toBe('ask');
	expect(v.approvalDays).toBe(3);
	expect(v.maxPending).toBe(5);
	expect(Object.keys(unattendedPatch(v).classes ?? {})).toHaveLength(4);
	expect(Object.keys(unattendedPatch(v).foreign ?? {})).toHaveLength(4);
});

test('an older account sees that change.free still decides, and saving writes the whole section', async () => {
	setLocale('de');
	let saved: Partial<Settings> | null = null;
	const { container, getByText } = render(UnattendedSettings, {
		settings: base,
		caps: [changeFree],
		pending: false,
		onsave: async (s: Partial<Settings>) => {
			saved = s;
		},
	});
	expect(container.textContent).toContain('Noch nicht gespeichert');
	expect(container.textContent).toContain('„Nachfragen“');
	for (const c of ['Lesen', 'Harmlose eigene Aktionen', 'Eigene Daten ändern', 'Kritisch'])
		expect(container.textContent).toContain(c);
	expect(container.textContent).toContain('Heuristik, keine Garantie');
	// Four classes, two columns each; every choice is a word, not a colour.
	const selects = container.querySelectorAll('select');
	expect(selects).toHaveLength(8);
	expect([...selects[0].options].map((o) => o.textContent)).toEqual([
		'Nie',
		'Nachfragen',
		'Selbstständig',
	]);
	await fireEvent.change(selects[6], { target: { value: 'never' } }); // critical in a run
	await fireEvent.click(getByText('Speichern'));
	expect(saved).not.toBeNull();
	const sent = (saved as unknown as Partial<Settings>).unattended!;
	expect(sent.classes).toEqual({
		read: 'auto',
		own_low: 'auto',
		own_change: 'ask',
		critical: 'never',
	});
	expect(sent.foreign).toEqual({
		read: 'auto',
		own_low: 'auto',
		own_change: 'ask',
		critical: 'ask',
	});
	expect(sent).toMatchObject({
		enabled: true,
		approvalDays: 3,
		maxPending: 20,
		maxPendingAccount: 50,
		resumeAuto: true,
	});
});

test('switched off it says so in words, also in English', () => {
	setLocale('en');
	const { container } = render(UnattendedSettings, {
		settings: { ...base, unattended: { enabled: false, classes: { critical: 'never' } } },
		caps: [changeFree],
		pending: false,
		onsave: async () => {},
	});
	expect(container.textContent).not.toContain('Not saved yet');
	expect(container.textContent).toContain('Switched off');
	expect(
		(container.querySelector('input[type="checkbox"]') as HTMLInputElement | null)?.checked,
	).toBe(false);
	setLocale('de');
});

test('the task detail shows its autonomy profile and saves the allow list', async () => {
	setLocale('de');
	const task: Task = {
		id: 't1',
		title: 'Postfach',
		prompt: 'Fasse zusammen',
		repeat: { kind: 'days', every: 1, times: ['08:00'], start: '2026-12-01' },
		created: '2026-12-01T00:00:00Z',
		allow: ['anna@example.org'],
		autonomy: {
			enabled: true,
			classes: { read: 'auto', own_low: 'auto', own_change: 'ask', critical: 'never' },
			foreign: { read: 'auto', own_low: 'ask', own_change: 'ask', critical: 'ask' },
			fallback: ['own_low', 'own_change', 'critical'],
			allow: ['anna@example.org'],
		},
	};
	const sent: unknown[] = [];
	vi.stubGlobal(
		'fetch',
		vi.fn((url: string, init?: RequestInit) => {
			if (init?.method === 'PUT') sent.push(JSON.parse(String(init.body)));
			return Promise.resolve(reply(200, String(url).endsWith('/runs') ? [] : task));
		}),
	);
	const { container, getByText } = render(TaskRuns, { task, onclose: () => {} });
	expect(container.textContent).toContain('Autonomieprofil');
	expect(container.textContent).toContain('Kritisch');
	expect(container.textContent).toContain('Im Lauf: Nie');
	expect(container.textContent).toContain('wie „Ändern auch nach fremden Inhalten“');
	const area = container.querySelector('.pa-autonomy textarea') as HTMLTextAreaElement;
	expect(area.value).toBe('anna@example.org');
	await fireEvent.input(area, { target: { value: 'anna@example.org\n @firma.example \n\n' } });
	await fireEvent.submit(area.closest('form')!);
	await waitFor(() =>
		expect(sent.at(-1)).toEqual({ allow: ['anna@example.org', '@firma.example'] }),
	);
	expect(getByText('Erlaubnisliste')).toBeTruthy();
});
