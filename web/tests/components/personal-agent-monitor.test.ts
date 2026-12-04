import { afterEach, expect, test, vi } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/svelte';
import { reply } from './fetch.ts';
import { setLocale } from '#lib/i18n/index.svelte.ts';
import Monitor from '#lib/personal-agent/Monitor.svelte';
import type { MonitorTemplate, MonitorView } from '#lib/personal-agent/api.ts';

// 1.83 (AP G): Aufträge › Überwachung with isolated test data only.

afterEach(() => vi.unstubAllGlobals());

const view: MonitorView = {
	settled: true,
	series: 2,
	rules: [
		{
			rule: {
				id: 'r1',
				title: 'CPU hoch',
				metric: 'cpu',
				op: '>',
				threshold: 90,
				forMinutes: 10,
				severity: 'warn',
				created: '2026-12-04T08:00:00Z',
			},
			status: 'firing',
			targets: [
				{
					phase: 'firing',
					since: '2026-12-04T08:10:00Z',
					known: true,
					value: 95,
					text: '95 %',
					spark: [
						{ at: '2026-12-04T08:00:00Z', value: 40 },
						{ at: '2026-12-04T08:05:00Z', value: 80 },
						{ at: '2026-12-04T08:10:00Z', value: 95 },
					],
				},
			],
		},
		{
			rule: {
				id: 'r2',
				title: 'RAID beeinträchtigt',
				metric: 'raid_state',
				op: 'in',
				threshold: 0,
				states: ['degraded'],
				severity: 'crit',
				paused: true,
				created: '2026-12-04T08:00:00Z',
			},
			status: 'paused',
			targets: [],
		},
	],
};
const templates: MonitorTemplate[] = [
	{
		id: 'cpu-high',
		title: 'CPU über 90 % für 10 Minuten',
		titleEn: 'CPU above 90 % for 10 minutes',
		suggestion: true,
		rule: view.rules[0].rule,
	},
];

function serve() {
	const calls: { method: string; url: string; body: unknown }[] = [];
	vi.stubGlobal(
		'fetch',
		vi.fn((url: string, init?: RequestInit) => {
			const method = init?.method ?? 'GET';
			calls.push({
				method,
				url: String(url),
				body: init?.body ? JSON.parse(String(init.body)) : undefined,
			});
			if (String(url).includes('/monitor/templates')) return Promise.resolve(reply(200, templates));
			if (String(url).includes('/test')) return Promise.resolve(reply(200, { sent: true }));
			if (method !== 'GET') return Promise.resolve(reply(200, view.rules[0].rule));
			return Promise.resolve(reply(200, view));
		}),
	);
	return calls;
}

test('rules show their state in words and with a symbol, the last value and a small line', async () => {
	setLocale('de');
	serve();
	const { container, findByText } = render(Monitor, { poll: 0 });
	await findByText('CPU hoch');
	const text = container.textContent ?? '';
	for (const s of [
		'Alarm',
		'95 %',
		'Pausiert',
		'RAID beeinträchtigt',
		'ist beeinträchtigt',
		'für 10 min',
		'Warnung',
	])
		expect(text).toContain(s);
	expect(container.querySelector('.pa-monitor-count')?.textContent).toBe('1');
	const spark = container.querySelector('svg.pa-monitor-spark');
	expect(spark?.getAttribute('aria-label')).toContain('zwischen 40 und 95');
	expect(container.querySelectorAll('.pa-monitor-head svg').length).toBe(2);
	expect(text).toContain('Vorschläge, nicht gemessen');
});

test('add a template, pause, send a test and delete with a dialog', async () => {
	setLocale('de');
	const calls = serve();
	const { container, findByText, getAllByText, getByText } = render(Monitor, { poll: 0 });
	await findByText('CPU hoch');
	const select = container.querySelector('select') as HTMLSelectElement;
	await waitFor(() => expect(select.options.length).toBe(2));
	await fireEvent.change(select, { target: { value: 'cpu-high' } });
	await fireEvent.click(getByText('Hinzufügen'));
	await waitFor(() =>
		expect(calls.some((c) => c.method === 'POST' && c.url.endsWith('/monitor/rules'))).toBe(true),
	);
	expect(calls.find((c) => c.method === 'POST' && c.url.endsWith('/monitor/rules'))?.body).toEqual({
		template: 'cpu-high',
	});
	await fireEvent.click(getAllByText('Pausieren')[0]);
	await waitFor(() =>
		expect(calls.some((c) => c.method === 'PUT' && c.url.endsWith('/monitor/rules/r1'))).toBe(true),
	);
	await fireEvent.click(getByText('Fortsetzen'));
	await waitFor(() =>
		expect(calls.filter((c) => c.method === 'PUT').map((c) => c.body)).toContainEqual({
			paused: false,
			pauseHours: 0,
		}),
	);
	await fireEvent.click(getAllByText('Test senden')[0]);
	await findByText('Test-Alarm gesendet.');
	await fireEvent.click(getAllByText('Regel löschen')[0]);
	await findByText(/Die Regel „CPU hoch“ löschen/);
	const buttons = document.body.querySelectorAll('.dialog-actions .btn-danger');
	await fireEvent.click(buttons[0]);
	await waitFor(() =>
		expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/monitor/rules/r1'))).toBe(
			true,
		),
	);
});

test('English texts', async () => {
	setLocale('en');
	serve();
	const { container, findByText } = render(Monitor, { poll: 0 });
	await findByText('CPU hoch');
	const text = container.textContent ?? '';
	for (const s of [
		'Monitoring',
		'Alarm',
		'Paused',
		'Send test',
		'Agent analyses',
		'suggestions, not measured',
	])
		expect(text).toContain(s);
	setLocale('de');
});
