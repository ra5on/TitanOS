// 1.94: the window of the built-in Kyce – the live stream (lib/kyce/stream.ts),
// what it does to the open runs (lib/kyce/logic.ts), the chat list and the
// levels of the narrow view (lib/kyce/levels.ts).
import { expect, test } from 'vitest';
import { i18n } from '#lib/i18n/index.svelte.ts';
import { kyceHref, kycePlace, kyceUp } from '#lib/kyce/levels.ts';
import {
	applyEvent,
	blockedReason,
	canResume,
	chatGroups,
	chatTitle,
	excerpt,
	hitsByChat,
	itemLabel,
	longDate,
	questionWithContext,
	readContext,
	runEnded,
	sharedTitles,
	shortDate,
	stepLabel,
	turns,
	uniqueChats,
	type LiveRun,
} from '#lib/kyce/logic.ts';
import { parseKyceBlock, splitBlocks } from '#lib/kyce/stream.ts';
import { kycePath } from '#lib/kyce-app/open.ts';
import type { ChatInfo, Message } from '#lib/kyce/types.ts';

i18n.locale = 'de';

const block = (event: string, data: unknown) => `event: ${event}\ndata: ${JSON.stringify(data)}`;

test('a step without index (omitempty) is step 0, an approval has none', () => {
	expect(
		parseKyceBlock(block('step', { chat: 'c1', run: 'r1', step: { name: 'mail_search' } })),
	).toEqual({
		type: 'step',
		chat: 'c1',
		run: 'r1',
		index: 0,
		step: expect.objectContaining({ name: 'mail_search' }),
	});
	const a = parseKyceBlock(
		block('approval', { chat: 'c1', run: 'r1', step: { name: 'mail_send', approval: 'ap1' } }),
	);
	expect(a).toMatchObject({ type: 'approval', step: { approval: 'ap1' } });
	expect(a).not.toHaveProperty('index');
});

test('missing strings become empty, never "undefined"', () => {
	const d = parseKyceBlock(block('delta', { chat: 'c1', run: 'r1' }));
	expect(d).toEqual({ type: 'delta', chat: 'c1', run: 'r1', content: '', thinking: '' });
	const done = parseKyceBlock(block('done', { chat: 'c1', run: 'r1' }));
	expect(done).toMatchObject({ status: 'done', error: '', message: '' });
	expect(parseKyceBlock(block('delta', { run: 'r1' }))).toBeNull();
	expect(parseKyceBlock('event: delta\ndata: {kaputt')).toBeNull();
	expect(parseKyceBlock(': keep-alive')).toBeNull();
	expect(parseKyceBlock(block('resync', {}))).toEqual({ type: 'resync' });
});

test('blocks are split at blank lines, a half block waits', () => {
	const { blocks, rest } = splitBlocks('event: a\ndata: 1\n\nevent: b\ndata: 2\n\nevent: c\nda');
	expect(blocks).toHaveLength(2);
	expect(rest).toBe('event: c\nda');
});

function run(live: Record<string, LiveRun>, ...events: string[]) {
	const out = [];
	for (const raw of events) {
		const e = parseKyceBlock(raw);
		if (e) out.push(applyEvent(live, e));
	}
	return out;
}

test('a run streams text, steps and an approval, and ends', () => {
	const live: Record<string, LiveRun> = {};
	run(
		live,
		block('ready', { running: [] }),
		block('run', { chat: 'c1', run: 'r1', message: 'm1' }),
		block('round', { chat: 'c1', run: 'r1' }),
		block('delta', { chat: 'c1', run: 'r1', content: 'Hal' }),
		block('delta', { chat: 'c1', run: 'r1', content: 'lo' }),
		block('step', { chat: 'c1', run: 'r1', step: { name: 'mail_search', state: 'running' } }),
		block('result', {
			chat: 'c1',
			run: 'r1',
			step: { name: 'mail_search', state: 'done', summary: '3 Mails' },
		}),
		block('step', {
			chat: 'c1',
			run: 'r1',
			index: 1,
			step: { name: 'mail_send', state: 'running' },
		}),
		block('approval', {
			chat: 'c1',
			run: 'r1',
			step: { name: 'mail_send', state: 'asking', approval: 'ap1' },
		}),
	);
	expect(live.c1.content).toBe('Hallo');
	expect(live.c1.steps).toHaveLength(2);
	expect(live.c1.steps[0]).toMatchObject({ state: 'done', summary: '3 Mails' });
	expect(live.c1.steps[1]).toMatchObject({ state: 'asking', approval: 'ap1' });
	const [f] = run(live, block('done', { chat: 'c1', run: 'r1', status: 'done' }));
	expect(live.c1).toBeUndefined();
	expect(f).toEqual({ list: true, chat: 'c1' });
});

test('ready after a reconnect drops runs that ended meanwhile', () => {
	const live: Record<string, LiveRun> = {};
	run(live, block('run', { chat: 'c1', run: 'r1' }), block('run', { chat: 'c2', run: 'r2' }));
	run(live, block('ready', { running: [{ chat: 'c2', run: 'r2', content: 'Teil' }] }));
	expect(Object.keys(live)).toEqual(['c2']);
	// A stale run's events change nothing.
	run(live, block('delta', { chat: 'c2', run: 'alt', content: 'x' }));
	expect(live.c2.run).toBe('r2');
});

test('the live answer replaces the running one; finished turns keep their steps', () => {
	const messages: Message[] = [
		{ id: 'm0', role: 'user', content: 'Frage', created: '2026-12-09T08:00:00Z' },
		{ id: 'm1', role: 'assistant', content: '', status: 'running' },
	];
	const live: LiveRun = {
		run: 'r1',
		chat: 'c1',
		message: 'm1',
		content: 'Antwort',
		thinking: '',
		steps: [],
		foreign: false,
	};
	const list = turns(messages, live);
	expect(list.map((x) => x.kind)).toEqual(['user', 'answer']);
	expect(list[1]).toMatchObject({ content: 'Antwort', running: true });
	// Without the message of the run yet: a stand-in answer.
	expect(turns([messages[0]], { ...live, message: '' }).length).toBe(2);
});

// Seen against titand: a run that fails at once sends `done` before the
// answer to the POST arrives; the POST then marks the run live again. The
// chat from titand (answer `failed`, no `live`) must win: no second answer
// with the same key, no "Kyce arbeitet" that never ends.
test('a run that ended before its start was known is not shown twice', () => {
	const messages: Message[] = [
		{ id: 'q', role: 'user', content: 'Frage', run: 'r1' },
		{ id: 'a', role: 'assistant', run: 'r1', status: 'failed', error: 'Modell weg' },
	];
	const live: LiveRun = {
		run: 'r1',
		chat: 'c1',
		message: 'a',
		content: '',
		thinking: '',
		steps: [],
		foreign: false,
	};
	const list = turns(messages, live);
	expect(list.map((x) => x.message.id)).toEqual(['q', 'a']);
	expect(list[1]).toMatchObject({ running: false });
	expect(runEnded({ messages }, live)).toBe(true);
	expect(runEnded({ messages }, { ...live, message: '' })).toBe(true);
	// While titand still runs it, or the answer still runs, it is live.
	expect(runEnded({ messages, live: { run: 'r1', chat: 'c1' } }, live)).toBe(false);
	expect(runEnded({ messages: [messages[0], { ...messages[1], status: 'running' }] }, live)).toBe(
		false,
	);
	// Another run's finished answer does not end this one.
	expect(runEnded({ messages }, { ...live, run: 'r2', message: 'b' })).toBe(false);
});

test('no chat twice in the list; a date tells same titles apart', () => {
	const a: ChatInfo = { id: 'a', title: 'Wetter', updated: '2026-12-08T10:00:00Z' };
	const b: ChatInfo = { id: 'b', title: 'Wetter', updated: '2026-12-09T10:00:00Z', pinned: true };
	const list = uniqueChats([a, b, { ...a }, null, undefined]);
	expect(list.map((c) => c.id)).toEqual(['b', 'a']);
	expect(chatGroups(list).pinned.map((c) => c.id)).toEqual(['b']);
	expect(sharedTitles(list).has('wetter')).toBe(true);
	expect(longDate(a.updated)).not.toBe(longDate(b.updated));
	expect(
		hitsByChat([
			{ chat: 'a', message: 'm1', text: 'eins' },
			{ chat: 'a', message: 'm2', text: 'zwei' },
			{ chat: 'b', message: 'm3', text: 'drei' },
		]).map((h) => h.chat),
	).toEqual(['a', 'b']);
});

test('missing fields give words, never "undefined", "NaN" or "Invalid Date"', () => {
	const texts = [
		chatTitle({}),
		chatTitle(null),
		shortDate(undefined),
		shortDate('kaputt'),
		longDate(''),
		excerpt(undefined),
		stepLabel({ name: '' }),
		stepLabel({ name: 'mystery_tool', state: 'done' }),
		itemLabel({ kind: 'mail', id: 'x' }),
	];
	for (const s of texts) expect(s).not.toMatch(/undefined|NaN|Invalid Date/);
	expect(chatTitle({})).toBe('Neuer Chat');
});

test('the context of another program reaches the question', () => {
	const query = kycePath({
		from: 'mail',
		items: [{ kind: 'mail', id: 'm7', label: 'Rechnung Dezember', ref: { uid: '7' } }],
	});
	const ctx = readContext(new URLSearchParams(query.slice(2)).get('ctx'));
	expect(ctx?.items[0]).toMatchObject({ kind: 'mail', id: 'm7', label: 'Rechnung Dezember' });
	const q = questionWithContext('Antworte bitte', ctx);
	expect(q.startsWith('Antworte bitte')).toBe(true);
	expect(q).toContain('Rechnung Dezember');
	expect(questionWithContext('Nur so', null)).toBe('Nur so');
	expect(readContext('%%%')).toBeNull();
});

test('every level of the narrow view has its way up', () => {
	const at = (q: string) => new URL('http://nas.test/kyce' + q);
	expect(kycePlace(at(''))).toEqual({ view: 'list' });
	expect(kycePlace(at('?chat=c1'))).toEqual({ view: 'chat', chat: 'c1' });
	expect(kycePlace(at('?settings=skills'))).toEqual({ view: 'settings', section: 'skills' });
	expect(kycePlace(at('?settings=bogus'))).toEqual({ view: 'settings', section: 'home' });
	expect(kyceUp(at('?settings=skills'))).toBe('/kyce?settings=home');
	expect(kyceUp(at('?settings=home'))).toBe('/kyce');
	expect(kyceUp(at('?chat=c1'))).toBe('/kyce');
	expect(kyceUp(at(''))).toBe('/');
	expect(kyceHref({ view: 'chat', chat: 'a b' })).toBe('/kyce?chat=a%20b');
});

test('why no question can be sent: off for the account first, only the own stop can be resumed', () => {
	const model = { models: { text: { name: 'fake' } } };
	expect(blockedReason(null)).toBe('');
	expect(blockedReason(model)).toBe('');
	expect(blockedReason({})).toContain('Sprachmodell');
	expect(blockedReason({ ...model, stopped: true })).toContain('Du hast Kyce angehalten');
	expect(blockedReason({ ...model, adminStopped: true, stopped: true })).toContain(
		'auf diesem NAS',
	);
	const off = blockedReason({ ...model, off: true, stopped: true, adminStopped: true });
	expect(off).toContain('Dein Administrator hat Kyce für dein Konto ausgeschaltet');
	expect(blockedReason({ off: true })).toBe(off);
	expect(canResume({ stopped: true })).toBe(true);
	expect(canResume({ stopped: true, off: true })).toBe(false);
	expect(canResume({ stopped: true, adminStopped: true })).toBe(false);
	expect(canResume({ off: true })).toBe(false);
});
