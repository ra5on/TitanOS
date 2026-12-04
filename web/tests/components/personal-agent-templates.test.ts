import { afterEach, expect, test, vi } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/svelte';
import { reply } from './fetch.ts';
import { setLocale } from '#lib/i18n/index.svelte.ts';
import TemplatePicker from '#lib/personal-agent/TemplatePicker.svelte';
import Tasks from '#lib/personal-agent/Tasks.svelte';
import type { Task, TaskTemplate } from '#lib/personal-agent/api.ts';

// 1.83 (AP H.2, H.5, H.6): Aufträge › "Neu aus Vorlage" and the notes of a
// task, with isolated test data only.

afterEach(() => vi.unstubAllGlobals());

const templates: TaskTemplate[] = [
	{
		id: 'weekly-overview',
		title: 'Wöchentlicher Überblick',
		titleEn: 'Weekly overview',
		about: 'Einmal pro Woche: Termine und offene Aufgaben.',
		aboutEn: 'Once a week: events and open tasks.',
		prompt: 'Wöchentlicher Überblick. Plan: …',
		plan: ['Termine der Woche', 'Offene Aufgaben'],
		planEn: ['Events of the week', 'Open tasks'],
		repeat: { kind: 'weekdays', every: 1, days: [1], times: ['07:30'], start: '' },
		params: [
			{ key: 'day', default: '1' },
			{ key: 'time', default: '07:30' },
		],
		autonomy: 'read',
		limits: { minutes: 10, calls: 24 },
		risk: 'Liest nur deine eigenen Kalender. Ändert nichts.',
		riskEn: 'Reads only your own calendars. Changes nothing.',
		builtin: true,
	},
	{
		id: 'disk-watch',
		title: 'Disk- und SMART-Wächter',
		prompt: 'Disk',
		repeat: { kind: 'days', every: 1, times: ['07:15'], start: '' },
		params: [{ key: 'time', default: '07:15' }],
		autonomy: 'read',
		limits: { minutes: 10 },
		risk: 'Liest Volumes und SMART-Werte.',
		needs: ['admin'],
		rules: ['volume-85', 'volume-95'],
		builtin: true,
	},
	{
		id: 'u-0123456789ab',
		title: 'Fotos prüfen',
		prompt: 'Zähle die neuen Fotos.',
		repeat: { kind: 'days', every: 1, times: ['10:00'], start: '' },
		params: [{ key: 'time', default: '10:00' }],
		autonomy: 'custom',
		limits: {},
		own: true,
	},
];

const task: Task = {
	id: 't1',
	title: 'Postfach',
	prompt: 'Fasse meine Mails zusammen.',
	repeat: { kind: 'days', every: 1, times: ['08:00'], start: '2026-12-04' },
	created: '2026-12-04T08:00:00Z',
	action: 'agent',
	notes: 'Gemeldet: Anna (Rechnung)',
	notesSource: 'foreign',
} as Task;

function serve() {
	const calls: { method: string; url: string; body: unknown }[] = [];
	vi.stubGlobal(
		'fetch',
		vi.fn((url: string, init?: RequestInit) => {
			const method = init?.method ?? 'GET';
			const u = String(url);
			calls.push({ method, url: u, body: init?.body ? JSON.parse(String(init.body)) : undefined });
			if (u.endsWith('/templates') && method === 'GET')
				return Promise.resolve(reply(200, templates));
			if (u.endsWith('/tasks/from-template'))
				return Promise.resolve(reply(200, { task: { ...task, id: 't2' } }));
			if (u.endsWith('/templates/import'))
				return Promise.resolve(
					reply(200, { ...templates[2], id: 'u-ffffffffffff', title: 'Importiert' }),
				);
			if (u.endsWith('/templates') && method === 'POST')
				return Promise.resolve(reply(200, { ...templates[2], id: 'u-aaaaaaaaaaaa' }));
			if (method === 'DELETE') return Promise.resolve(reply(200, { ok: true }));
			if (u.endsWith('/tasks') && method === 'GET') return Promise.resolve(reply(200, [task]));
			if (u.includes('/tasks/t1') && method === 'PUT') return Promise.resolve(reply(200, task));
			return Promise.resolve(reply(200, []));
		}),
	);
	return calls;
}

test('a template shows what it does, its risk and autonomy, and makes a task in one step', async () => {
	setLocale('de');
	const calls = serve();
	const made = vi.fn();
	const { container, findByText, getByText } = render(TemplatePicker, {
		admin: false,
		onclose: () => {},
		onmade: made,
	});
	await findByText('Wöchentlicher Überblick');
	const list = container.ownerDocument.body.textContent ?? '';
	for (const s of [
		'Eigene Vorlage',
		'Für Besitzer und Administratoren',
		'Liest und berichtet, ändert nichts',
	])
		expect(list).toContain(s);
	await fireEvent.click(getByText('Wöchentlicher Überblick'));
	await findByText(/Liest nur deine eigenen Kalender/);
	const body = container.ownerDocument.body;
	expect(body.textContent).toContain('Risiko');
	expect(body.textContent).toContain('Termine der Woche');
	expect(body.textContent).toContain('Zeitlimit je Lauf: 10 Minuten');
	const day = body.querySelector('[data-tpl-day]') as HTMLSelectElement;
	await fireEvent.change(day, { target: { value: '5' } });
	const time = body.querySelector('[data-tpl-time]') as HTMLInputElement;
	await fireEvent.input(time, { target: { value: '18:00' } });
	await fireEvent.click(getByText('Auftrag anlegen'));
	await waitFor(() => expect(made).toHaveBeenCalled());
	const post = calls.find((c) => c.url.endsWith('/tasks/from-template'));
	expect(post?.body).toEqual({
		template: 'weekly-overview',
		params: { day: 5, time: '18:00' },
		lang: 'de',
		rules: false,
	});
});

test('an administrator creates the recommended monitoring rules along with a watcher', async () => {
	setLocale('de');
	const calls = serve();
	const { findByText, getByText } = render(TemplatePicker, { admin: true, onclose: () => {} });
	await fireEvent.click(await findByText('Disk- und SMART-Wächter'));
	await findByText(/Empfohlene Überwachungsregeln mit anlegen \(2\)/);
	await fireEvent.click(getByText('Auftrag anlegen'));
	await waitFor(() =>
		expect(calls.find((c) => c.url.endsWith('/tasks/from-template'))?.body).toMatchObject({
			template: 'disk-watch',
			rules: true,
		}),
	);
});

test('own templates are imported and deleted after a plain question', async () => {
	setLocale('de');
	const calls = serve();
	const { container, findByText, findAllByText } = render(TemplatePicker, { onclose: () => {} });
	await findByText('Fotos prüfen');
	const body = container.ownerDocument.body;
	const input = body.querySelector('[data-tpl-import]') as HTMLInputElement;
	const doc = { format: 'titanos-agent-template', version: 1, template: { title: 'Importiert' } };
	const file = new File([JSON.stringify(doc)], 'vorlage.json', { type: 'application/json' });
	Object.defineProperty(input, 'files', { value: [file], configurable: true });
	await fireEvent.change(input);
	await findByText('Vorlage „Importiert“ importiert.');
	expect(calls.find((c) => c.url.endsWith('/templates/import'))?.body).toEqual(doc);
	// Not JSON: said at once, nothing sent.
	const bad = new File(['kein json'], 'x.json', { type: 'application/json' });
	Object.defineProperty(input, 'files', { value: [bad], configurable: true });
	await fireEvent.change(input);
	await findByText('Diese Datei ist keine Vorlage im JSON-Format.');
	expect(calls.filter((c) => c.url.endsWith('/templates/import')).length).toBe(1);
	// Only the own template can be deleted, after a plain question (Cancel first in
	// the markup; Dialog.svelte shows the danger button on the left).
	expect(body.querySelectorAll('[data-tpl-delete]').length).toBe(1);
	await fireEvent.click(body.querySelector('[data-tpl-delete]') as HTMLButtonElement);
	await findAllByText(/wird gelöscht/);
	const actions = body.querySelector('.dialog-actions') as HTMLElement;
	expect(actions.firstElementChild?.classList.contains('btn-danger')).toBe(false);
	await fireEvent.click(actions.querySelector('.btn-danger') as HTMLButtonElement);
	await waitFor(() =>
		expect(
			calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/templates/u-0123456789ab')),
		).toBe(true),
	);
});

test('English texts of the templates', async () => {
	setLocale('en');
	serve();
	const { container, findByText, getByText } = render(TemplatePicker, { onclose: () => {} });
	await findByText('Weekly overview');
	await fireEvent.click(getByText('Weekly overview'));
	await findByText(/Reads only your own calendars/);
	const text = container.ownerDocument.body.textContent ?? '';
	for (const s of [
		'Risk',
		'Events of the week',
		'Create task',
		'Reads and reports, changes nothing',
	])
		expect(text).toContain(s);
	setLocale('de');
});

test('the notes of a task are shown with their source, edited and saved; save as template', async () => {
	setLocale('de');
	const calls = serve();
	const { container, findByText, getByText } = render(Tasks, {});
	await fireEvent.click(await findByText('Postfach'));
	const body = container.ownerDocument.body;
	const notes = body.querySelector('[data-task-notes]') as HTMLTextAreaElement;
	await waitFor(() => expect(notes.value).toBe('Gemeldet: Anna (Rechnung)'));
	expect(body.querySelector('[data-notes-foreign]')?.textContent).toContain('fremde Inhalte');
	await fireEvent.click(body.querySelector('[data-task-save-template]') as HTMLButtonElement);
	await findByText(/Als eigene Vorlage gespeichert/);
	expect(calls.find((c) => c.method === 'POST' && c.url.endsWith('/templates'))?.body).toEqual({
		task: 't1',
	});
	await fireEvent.input(notes, { target: { value: 'Anna ist erledigt.' } });
	await fireEvent.click(getByText('Speichern'));
	await waitFor(() =>
		expect(
			calls.find((c) => c.method === 'PUT' && c.url.endsWith('/tasks/t1'))?.body,
		).toMatchObject({
			notes: 'Anna ist erledigt.',
		}),
	);
	// "Neu aus Vorlage" opens the templates.
	await fireEvent.click(body.querySelector('[data-tpl-open]') as HTMLButtonElement);
	await findByText('Wöchentlicher Überblick');
});
