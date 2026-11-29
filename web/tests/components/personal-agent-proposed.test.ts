import { expect, test } from 'vitest';
import { render } from '@testing-library/svelte';
import { setLocale } from '#lib/i18n/index.svelte.ts';
import ChatView from '#lib/personal-agent/ChatView.svelte';
import { appTitle, capTitle, preferredLevel } from '#lib/personal-agent/labels.ts';
import type { Capability, Job, Settings } from '#lib/personal-agent/api.ts';

Element.prototype.scrollTo = () => {};

const at = '2026-11-29T10:00:00Z';
const cap = (id: string, title: string, extra: Partial<Capability> = {}): Capability => ({
	id,
	title,
	app: id.split('.')[0],
	sensitive: false,
	effective: 'ask',
	ceiling: 'ask',
	...extra,
});
const caps = [cap('chat.ask', 'Lokales Modell fragen'), cap('calendar.create', 'Termin anlegen')];
const settings: Settings = {
	rights: {},
	paused: false,
	theme: 'system',
	motion: 'off',
	dotSize: 10,
	colors: {},
};
const job = (id: string, tool: string, extra: Partial<Job> = {}): Job => ({
	id,
	request: { tool, requestId: id, chatId: 'c1', prompt: 'Trag morgen Zahnarzt ein' },
	status: 'done',
	phase: 'complete',
	created: at,
	updated: at,
	seen: true,
	...extra,
});
const props = (jobs: Job[]) => ({
	chat: { id: 'c1', title: 'Zahnarzt', created: at },
	jobs,
	caps,
	available: caps,
	settings,
	reduced: true,
	select: () => {},
	onreview: () => {},
	onedit: () => {},
	onsource: () => {},
	onexample: () => {},
	onsettings: () => {},
	oncontext: () => {},
	onbackground: () => {},
	oncue: () => {},
	phaseFor: () => ({ seconds: 0 }),
});

// 1.45: a job the Agent proposed does not repeat the person's question as
// if they had written it again; it names its capability in the page's
// language, and its approval line shows the lock with words.
test('a proposed job names its capability instead of a second question', () => {
	setLocale('de');
	const answer = job('a1', 'chat.ask', {
		result: { title: 'Antwort', text: 'Vorbereitet – bitte freigeben.' },
	});
	const proposed = job('p1', 'calendar.create', {
		parent: 'a1',
		status: 'waiting',
		phase: 'approval',
		preview: { title: 'Zahnarzt', text: 'Privat\nZahnarzt' },
	});
	const { container } = render(ChatView, props([answer, proposed]));
	const bubbles = container.querySelectorAll('.pa-user');
	expect(bubbles.length).toBe(1);
	const line = container.querySelector('.pa-proposed');
	expect(line?.textContent).toContain('Vorschlag des Agenten');
	expect(line?.textContent).toContain('Termin anlegen');
	expect(container.querySelector('.pa-waitline')?.textContent?.trim()).not.toBe('');
});

test('capabilities read in English on an English page, the server title otherwise', () => {
	setLocale('en');
	expect(capTitle({ id: 'calendar.update', title: 'Termin ändern' })).toBe('Change an event');
	expect(capTitle({ id: 'web.search', title: 'Im Internet suchen' })).toBe('Search the internet');
	expect(capTitle({ id: 'future.tool', title: 'Neues Werkzeug' })).toBe('Neues Werkzeug');
	expect(appTitle('nas')).toBe('NAS');
	expect(appTitle('web')).toBe('Internet');
	setLocale('de');
	expect(capTitle({ id: 'nas.docker.change', title: 'x' })).toBe('Apps und Container steuern');
	expect(appTitle('reminders')).toBe('Erinnerungen');
});

test('the personal default comes from the server, the old rule without it', () => {
	expect(preferredLevel({ id: 'web.search', preferred: 'auto' })).toBe('auto');
	expect(preferredLevel({ id: 'chat.ask' })).toBe('auto');
	expect(preferredLevel({ id: 'mail.send' })).toBe('ask');
});
