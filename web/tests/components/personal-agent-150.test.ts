import { expect, test } from 'vitest';
import { render } from '@testing-library/svelte';
import { setLocale } from '#lib/i18n/index.svelte.ts';
import MeasureCards from '#lib/personal-agent/MeasureCards.svelte';
import AgentDots from '#lib/personal-agent/AgentDots.svelte';
import {
	didAct,
	figureFor,
	figureWord,
	figures,
	jobFigure,
	namedSteps,
} from '#lib/personal-agent/activity.ts';
import { dotAt, frames, periods } from '#lib/personal-agent/dots.ts';
import { measureCard, measurements, type Measurement } from '#lib/personal-agent/measure.ts';
import { isRead } from '#lib/personal-agent/reading.ts';
import { proposalView } from '#lib/personal-agent/proposal.ts';
import type { Capability, Job } from '#lib/personal-agent/api.ts';

// 1.50: ping and speed test (§137), the eight figures, named steps and the
// tick only where something was really done (§136).

const at = '2026-11-29T10:00:00Z';
const cap = (id: string, change = false): Capability => ({
	id,
	title: id,
	app: id.split('.')[0],
	sensitive: false,
	effective: 'auto',
	ceiling: 'auto',
	change,
});
const caps = [
	cap('chat.ask'),
	cap('calendar.create', true),
	cap('nas.files.change', true),
	cap('mail.inbox'),
	cap('mail.reply', true),
	cap('mail.send', true),
	cap('nas.network.ping'),
	cap('nas.network.speedtest'),
	cap('nas.storage.read'),
];
const job = (tool: string, extra: Partial<Job> = {}): Job => ({
	id: 'j-' + tool,
	request: { tool, requestId: 'r-' + tool },
	status: 'done',
	phase: 'complete',
	created: at,
	updated: at,
	seen: false,
	result: { title: 'x', text: 'Antwort' },
	...extra,
});
const receipt = (tool: string) => ({ step: 1, tool, title: 'x', at });

test('the tick: only a job that really did something', () => {
	expect(didAct(job('calendar.create', { receipts: [receipt('calendar.create')] }), caps)).toBe(
		true,
	);
	expect(didAct(job('nas.files.change', { receipts: [receipt('nas.files.change')] }), caps)).toBe(
		true,
	);
	// An answer, a reading, a ping, a speed test: no tick.
	for (const tool of [
		'chat.ask',
		'mail.inbox',
		'nas.network.ping',
		'nas.network.speedtest',
		'nas.storage.read',
	])
		expect(didAct(job(tool, { receipts: [receipt(tool)] }), caps), tool).toBe(false);
	// A workflow that read and then sent: tick.
	expect(
		didAct(
			job('mail.inbox', {
				receipts: [receipt('mail.inbox'), receipt('mail.reply'), receipt('mail.send')],
			}),
			caps,
		),
	).toBe(true);
	// Cancelled, failed or declined: never.
	for (const status of ['canceled', 'failed'] as const)
		expect(
			didAct(job('calendar.create', { status, receipts: [receipt('calendar.create')] }), caps),
		).toBe(false);
	// An older server without the flag: no tick rather than a wrong one.
	expect(
		didAct(
			job('calendar.create', { receipts: [receipt('calendar.create')] }),
			caps.map((c) => ({ ...c, change: undefined })),
		),
	).toBe(false);
});

test('a figure for every kind of activity, Welle as fallback', () => {
	expect(figureFor('chat.ask')).toBe('wave');
	expect(figureFor('mail.inbox')).toBe('orbit');
	expect(figureFor('web_search')).toBe('orbit');
	expect(figureFor('files.search')).toBe('orbit');
	expect(figureFor('office.compare')).toBe('gather');
	expect(figureFor('calendar.create')).toBe('write');
	expect(figureFor('mail.reply')).toBe('write');
	expect(figureFor('office.document')).toBe('write');
	expect(figureFor('nas.storage.read')).toBe('spin');
	expect(figureFor('storage_overview')).toBe('spin');
	expect(figureFor('office.table')).toBe('swap');
	expect(figureFor('ping')).toBe('signal');
	expect(figureFor('nas.network.speedtest')).toBe('signal');
	expect(figureFor('nas.home.change')).toBe('signal');
	expect(figureFor('ha_call')).toBe('signal');
	expect(figureFor('agent.example')).toBe('wave');
	expect(figureFor('speech.say')).toBe('wave');
	expect(jobFigure(job('calendar.create', { status: 'waiting' }))).toBe('breathe');
	expect(
		jobFigure(
			job('chat.ask', { status: 'running', activity: { tool: 'speedtest', stage: 'download' } }),
		),
	).toBe('signal');
	expect(
		jobFigure(
			job('chat.ask', { status: 'running', activity: { tool: 'speedtest', stage: 'done' } }),
		),
	).toBe('gather');
	setLocale('de');
	expect(figures.map((f) => figureWord(f))).toEqual([
		'Denkt nach …',
		'Sucht …',
		'Trägt zusammen …',
		'Schreibt …',
		'Prüft …',
		'Rechnet …',
		'Misst …',
		'Wartet auf dich',
	]);
	expect(figureWord('signal', 'ha_call')).toBe('Verbindet …');
	setLocale('en');
	expect(figureWord('orbit')).toBe('Searching …');
	setLocale('de');
});

test('every figure moves only in its box and loops without a jump', () => {
	for (const f of figures) {
		expect(periods[f]).toBeGreaterThan(0);
		for (let i = 0; i < 3; i++) {
			for (let n = 0; n <= 40; n++) {
				const d = dotAt(f, i, n / 40);
				expect(Math.hypot(d.x, d.y), f).toBeLessThanOrEqual(0.82);
				expect(d.o).toBeGreaterThanOrEqual(0);
				expect(d.o).toBeLessThanOrEqual(1);
			}
			const keys = frames(f, i);
			expect(keys.every((k) => !('filter' in k))).toBe(true);
			if (f !== 'signal') expect(keys[0], f).toEqual(keys.at(-1));
		}
	}
});

test('named steps instead of "Schritt 2 von 4"', () => {
	setLocale('de');
	const speed = namedSteps(
		job('chat.ask', {
			status: 'running',
			activity: { tool: 'speedtest', stage: 'upload', detail: 'cloudflare' },
		}),
		caps,
	);
	expect(speed.map((s) => [s.name, s.state])).toEqual([
		['Server wählen', 'done'],
		['Download messen', 'done'],
		['Upload messen', 'now'],
		['Auswerten', 'next'],
	]);
	expect(speed[2].detail).toBe('Cloudflare');
	const storage = namedSteps(
		job('chat.ask', { status: 'running', activity: { tool: 'storage_overview' } }),
		caps,
	);
	expect(storage.map((s) => s.name)).toEqual(['Volumes lesen', 'Platten prüfen', 'Auswerten']);
	// A workflow waiting for approval before sending.
	const reply = namedSteps(
		job('mail.inbox', {
			status: 'waiting',
			phase: 'approval',
			steps: ['mail.inbox', 'mail.reply', 'mail.send'],
			completedSteps: 2,
			totalSteps: 3,
		}),
		caps,
	);
	expect(reply.map((s) => [s.name, s.state])).toEqual([
		['Mails lesen', 'done'],
		['Antwort schreiben', 'done'],
		['Auf Freigabe warten', 'now'],
		['Senden', 'next'],
	]);
	// One change: draft, approval, act.
	expect(
		namedSteps(job('calendar.create', { status: 'waiting', phase: 'approval' }), caps).map((s) => [
			s.name,
			s.state,
		]),
	).toEqual([
		['Termin entwerfen', 'done'],
		['Auf Freigabe warten', 'now'],
		['Eintragen', 'next'],
	]);
	// A plain answer has nothing to name; an older server without steps
	// still names what its receipts say.
	expect(namedSteps(job('chat.ask', { status: 'running' }), caps)).toEqual([]);
	const old = namedSteps(
		job('mail.inbox', {
			status: 'running',
			currentTool: 'mail.reply',
			totalSteps: 3,
			completedSteps: 1,
			receipts: [receipt('mail.inbox')],
		}),
		caps,
	);
	expect(old.map((s) => s.state)).toEqual(['done', 'now', 'next']);
	expect(old[1].name).toBe('Antwort schreiben');
});

const ping: Measurement = {
	kind: 'ping',
	host: 'example.org',
	address: '93.184.215.14',
	sent: 4,
	received: 4,
	lossPercent: 0,
	minMs: 11.8,
	avgMs: 12.3,
	maxMs: 13.1,
	reachable: true,
};
const speed: Measurement = {
	kind: 'speedtest',
	server: 'cloudflare',
	name: 'Cloudflare',
	location: 'FRA',
	downloadMbps: 245.3,
	uploadMbps: 41.2,
	latencyMs: 13.9,
	jitterMs: 0.8,
	downloadBytes: 86_000_000,
	uploadBytes: 41_000_000,
	seconds: 12.4,
};

test('readable result cards, in words and with a symbol', () => {
	setLocale('de');
	const p = measureCard(ping);
	expect(p.state).toBe('good');
	expect(p.sentence).toBe('example.org ist erreichbar, Antwortzeit im Mittel 12,3 ms.');
	expect(p.rows.map((r) => r.label + ': ' + r.value)).toContain('Antworten: 4 von 4');
	const down = measureCard({ ...ping, received: 0, reachable: false, lossPercent: 100 });
	expect(down.state).toBe('bad');
	expect(down.sentence).toContain('nicht erreichbar');
	expect(measureCard({ kind: 'ping', host: 'weg.example', unresolved: true }).state).toBe(
		'unknown',
	);
	const s = measureCard(speed);
	expect(s.sentence).toBe('Download 245,3 Mbit/s, Upload 41,2 Mbit/s.');
	expect(s.rows.find((r) => r.label === 'Datenmenge')?.value).toBe('86 MB herunter, 41 MB hoch');
	expect(s.rows.find((r) => r.label === 'Server')?.value).toBe('Cloudflare (FRA)');
	const again = measureCard({ ...speed, reused: true, measuredAt: '2026-11-29T10:02:00Z' });
	expect(again.rows.find((r) => r.label === 'Gemessen')?.value).toMatch(/wiederverwendet/);
	setLocale('en');
	expect(measureCard(speed).sentence).toBe('Download 245.3 Mbit/s, upload 41.2 Mbit/s.');
	setLocale('de');
	expect(
		measurements(
			job('chat.ask', {
				result: { title: 'Antwort', text: 'x', data: { measurements: [ping, { kind: 'other' }] } },
			}),
		),
	).toHaveLength(1);
	const { container } = render(MeasureCards, {
		items: [ping, { ...ping, host: 'x.example', received: 0, reachable: false }, speed],
	});
	const cards = [...container.querySelectorAll('.pa-measure')];
	expect(cards.map((c) => c.getAttribute('data-state'))).toEqual(['good', 'bad', 'good']);
	// The state is a symbol and a sentence, not only a colour.
	expect(cards[1].querySelector('.pa-measure-say svg')).not.toBeNull();
	expect(cards[1].textContent).toContain('nicht erreichbar');
	expect(container.textContent).not.toContain('…');
});

test('ping and speed test: in the reading choice, cards in words', () => {
	expect(isRead({ id: 'nas.network.ping' })).toBe(true);
	expect(isRead({ id: 'nas.network.speedtest' })).toBe(true);
	setLocale('de');
	const card = (args: Record<string, unknown>, tool = 'nas.network.ping') =>
		proposalView(job(tool, { status: 'waiting', request: { tool, requestId: 'x', args } }), caps);
	expect(card({ tool: 'ping', args: { host: 'example.org' } })?.sentence).toBe(
		'Ping an example.org',
	);
	expect(card({ tool: 'speedtest', args: {} }, 'nas.network.speedtest')?.sentence).toBe(
		'Speedtest mit Cloudflare',
	);
	expect(
		card({ tool: 'speedtest', args: { server: 'own' } }, 'nas.network.speedtest')?.rows,
	).toEqual([]);
});

test('the dots carry their figure; still with calm', () => {
	const { container } = render(AgentDots, { shape: 'spin', calm: true });
	const dots = container.querySelector('.pa-dots');
	expect(dots?.getAttribute('data-figure')).toBe('spin');
	expect(dots?.getAttribute('data-motif')).toBeNull();
	expect(dots?.querySelector('svg')).toBeNull();
	expect(dots?.querySelectorAll('i')).toHaveLength(3);
});
