import { i18n, t, type MessageKey } from '../i18n/index.svelte.ts';
import type { Job } from './api.ts';
import { jobOutput } from './sources.ts';

// 1.50 (PLAN §137): the result of a ping or a speed test as a readable
// card under the answer – a sentence that says what came out, in words
// and with a symbol (never only by colour), and the measured values with
// their labels. The values are those TitanOS measured, never what the
// model wrote about them.

export type Measurement = {
	kind: 'ping' | 'speedtest';
	host?: string;
	address?: string;
	sent?: number;
	received?: number;
	lossPercent?: number;
	minMs?: number;
	avgMs?: number;
	maxMs?: number;
	reachable?: boolean;
	unresolved?: boolean;
	server?: string;
	name?: string;
	location?: string;
	downloadMbps?: number;
	uploadMbps?: number;
	latencyMs?: number;
	jitterMs?: number;
	downloadBytes?: number;
	uploadBytes?: number;
	seconds?: number;
	partial?: boolean;
	/** A speed test of the last ten minutes given again, with its time. */
	reused?: boolean;
	measuredAt?: string;
};

export type MeasureRow = { label: string; value: string };
export type MeasureCard = {
	kind: 'ping' | 'speedtest';
	/** good: reachable or measured; bad: not reachable; unknown: no address. */
	state: 'good' | 'bad' | 'unknown';
	title: string;
	sentence: string;
	rows: MeasureRow[];
};

const m = (key: string, params?: Record<string, string | number>) =>
	t(('pa.measure.' + key) as MessageKey, params);

function num(v: number | undefined, digits = 1): string {
	return new Intl.NumberFormat(i18n.locale === 'en' ? 'en-GB' : 'de-DE', {
		maximumFractionDigits: digits,
	}).format(v ?? 0);
}

function mb(bytes: number | undefined): string {
	return num((bytes ?? 0) / 1e6, 0) + ' MB';
}

/** The measurements in the result of a job (none for any other job). */
export function measurements(j: Job): Measurement[] {
	const data = jobOutput(j)?.data;
	if (!data || typeof data !== 'object' || !('measurements' in data)) return [];
	const list = (data as { measurements: unknown }).measurements;
	return Array.isArray(list)
		? list.filter(
				(x): x is Measurement =>
					!!x &&
					typeof x === 'object' &&
					((x as Measurement).kind === 'ping' || (x as Measurement).kind === 'speedtest'),
			)
		: [];
}

export function measureCard(x: Measurement): MeasureCard {
	if (x.kind === 'ping') {
		const host = x.host ?? '';
		if (x.unresolved)
			return {
				kind: 'ping',
				state: 'unknown',
				title: m('pingTitle', { host }),
				sentence: m('unresolved', { host }),
				rows: [],
			};
		const rows: MeasureRow[] = [
			{ label: m('address'), value: x.address ?? '' },
			{ label: m('answers'), value: m('answersOf', { n: x.received ?? 0, m: x.sent ?? 0 }) },
			{ label: m('loss'), value: num(x.lossPercent) + ' %' },
		];
		if (x.reachable)
			rows.push(
				{ label: m('avg'), value: num(x.avgMs, 2) + ' ms' },
				{ label: m('range'), value: num(x.minMs, 2) + ' – ' + num(x.maxMs, 2) + ' ms' },
			);
		return {
			kind: 'ping',
			state: x.reachable ? 'good' : 'bad',
			title: m('pingTitle', { host }),
			sentence: x.reachable
				? m('reachable', { host, ms: num(x.avgMs, 2) })
				: m('unreachable', { host, n: x.sent ?? 0 }),
			rows: rows.filter((r) => r.value),
		};
	}
	const server =
		x.server === 'own'
			? m('ownServer', { name: x.name ?? '' })
			: 'Cloudflare' + (x.location ? ' (' + x.location + ')' : '');
	return {
		kind: 'speedtest',
		state: 'good',
		title: m('speedTitle'),
		sentence: m(x.partial ? 'speedPartial' : 'speed', {
			down: num(x.downloadMbps),
			up: num(x.uploadMbps),
		}),
		rows: [
			{ label: m('download'), value: num(x.downloadMbps) + ' Mbit/s' },
			{ label: m('upload'), value: num(x.uploadMbps) + ' Mbit/s' },
			{ label: m('latency'), value: num(x.latencyMs) + ' ms' },
			{ label: m('jitter'), value: num(x.jitterMs) + ' ms' },
			{ label: m('server'), value: server },
			{
				label: m('volume'),
				value: m('volumeOf', { down: mb(x.downloadBytes), up: mb(x.uploadBytes) }),
			},
			...(x.seconds ? [{ label: m('duration'), value: num(x.seconds) + ' s' }] : []),
			...(x.reused && x.measuredAt
				? [
						{
							label: m('measured'),
							value: m('reusedAt', {
								time: new Intl.DateTimeFormat(i18n.locale === 'en' ? 'en-GB' : 'de-DE', {
									hour: '2-digit',
									minute: '2-digit',
								}).format(new Date(x.measuredAt)),
							}),
						},
					]
				: []),
		],
	};
}
