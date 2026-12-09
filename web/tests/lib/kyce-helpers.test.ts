// 1.95: the Kyce fields of Mail, Calendar, Contacts and Notizen – which
// tasks fit what is selected, what an answer hands back (a reply, an
// event), the reply's way into the mail editor, "when" in words and the
// reading of the field's chat.
import { expect, test } from 'vitest';
import { i18n, t, type MessageKey } from '#lib/i18n/index.svelte.ts';
import {
	addressOf,
	askHelper,
	eventDraft,
	eventHref,
	extractBlock,
	helperFits,
	itemsKey,
	keepReply,
	replyHref,
	takeReply,
	textHelpers,
	withoutBlock,
	whenText,
	type Helper,
} from '#lib/kyce-app/helpers.ts';
import { chatRunning, pollDelay } from '#lib/kyce-app/helper-run.svelte.ts';

i18n.locale = 'de';

const H = (id: string, kinds: string[], extra: Partial<Helper> = {}): Helper => ({
	id,
	kinds,
	mode: 'read',
	...extra,
});
const list = [
	H('mail.summary', ['mail'], { needs: 'item' }),
	H('mail.digest', ['mail.folder'], { needs: 'item' }),
	H('mail.ask', ['', 'mail'], { needs: 'text', text: 'question' }),
	H('calendar.day', ['']),
	H('calendar.fromText', [''], { needs: 'text', text: 'data', block: 'termin' }),
];
const mail = { kind: 'mail', id: 'a/INBOX/1', ref: { account: 'a', folder: 'INBOX', uid: '1' } };

test('tasks fit what is selected; the question and the text tasks have their own place', () => {
	expect(list.filter((h) => helperFits(h, [mail])).map((h) => h.id)).toEqual([
		'mail.summary',
		'calendar.day',
	]);
	expect(
		list.filter((h) => helperFits(h, [{ kind: 'mail.folder', id: 'a/INBOX' }])).map((h) => h.id),
	).toEqual(['mail.digest', 'calendar.day']);
	expect(list.filter((h) => helperFits(h, [])).map((h) => h.id)).toEqual(['calendar.day']);
	expect(textHelpers(list).map((h) => h.id)).toEqual(['calendar.fromText']);
	expect(askHelper(list)?.id).toBe('mail.ask');
	expect(itemsKey([mail])).not.toBe(itemsKey([{ ...mail, id: 'a/INBOX/2' }]));
	expect(itemsKey([mail])).toBe(itemsKey([{ ...mail, label: 'anders' }]));
});

test('the reply block and the event block of an answer', () => {
	const answer = 'Hier mein Vorschlag:\n\n```antwort\nHallo Anna,\n\ndanke!\n```\n';
	expect(extractBlock(answer, 'antwort')).toBe('Hallo Anna,\n\ndanke!');
	expect(extractBlock('kein Block', 'antwort')).toBe('');
	expect(extractBlock(undefined, 'antwort')).toBe('');
	expect(withoutBlock(answer, 'antwort')).toBe('Hier mein Vorschlag:');
	const ev = eventDraft(
		'```termin\n{"title":"Lieferung  Sofa","date":"2026-12-15","time":"10:00","end":"12:00","location":"Zuhause","notes":"Klingeln"}\n```',
	);
	expect(ev).toEqual({
		title: 'Lieferung Sofa',
		date: '2026-12-15',
		time: '10:00',
		end: '12:00',
		location: 'Zuhause',
		notes: 'Klingeln',
	});
	const href = eventHref(ev!, '/calendar?view=week');
	const q = new URL(href, 'http://x').searchParams;
	expect(href.startsWith('/calendar/event?')).toBe(true);
	expect([q.get('date'), q.get('time'), q.get('end'), q.get('title'), q.get('back')]).toEqual([
		'2026-12-15',
		'10:00',
		'12:00',
		'Lieferung Sofa',
		'/calendar?view=week',
	]);
	// All day without a time; broken fields are left out, a broken block is none.
	const allDay = eventDraft(
		'```termin\n{"title":"Urlaub","date":"2026-12-20","time":"spät","endDate":"2026-12-01"}\n```',
	);
	expect(allDay).toEqual({ title: 'Urlaub', date: '2026-12-20' });
	expect(new URL(eventHref(allDay!), 'http://x').searchParams.get('allDay')).toBe('1');
	expect(eventDraft('```termin\n{"title":"x","date":"morgen"}\n```')).toBeNull();
	expect(eventDraft('```termin\nkein json\n```')).toBeNull();
});

test('a reply goes once into the editor of the same mail, within ten minutes', () => {
	const mem = new Map<string, string>();
	const store = {
		getItem: (k: string) => mem.get(k) ?? null,
		setItem: (k: string, v: string) => void mem.set(k, v),
		removeItem: (k: string) => void mem.delete(k),
	};
	const ref = { account: 'a', folder: 'INBOX', uid: 7 };
	keepReply(ref, 'Danke!', store, 1000);
	expect(takeReply({ ...ref, uid: 8 }, store, 2000)).toBe('');
	expect(takeReply(ref, store, 2000)).toBe('Danke!');
	expect(takeReply(ref, store, 3000)).toBe('');
	keepReply(ref, 'Zu spät', store, 0);
	expect(takeReply(ref, store, 11 * 60 * 1000)).toBe('');
	expect(replyHref(ref, '/mail?a=a')).toBe(
		'/mail/compose?mode=reply&a=a&f=INBOX&uid=7&back=%2Fmail%3Fa%3Da',
	);
});

test('"when" in words, the sender address', () => {
	const tr = (k: string, v?: Record<string, string>) => t(k as MessageKey, v);
	expect(whenText('every 1h', tr)).toBe('Stündlich');
	expect(whenText('every 30m', tr)).toBe('Alle 30 Minuten');
	expect(whenText('daily 07:00', tr)).toBe('Täglich um 07:00');
	expect(whenText('weekdays 07:00', tr)).toBe('Werktags um 07:00');
	expect(whenText('weekly so 18:00', tr)).toBe('Sonntags um 18:00');
	expect(whenText('in 3d', tr)).toBe('Einmal in 3 Tagen');
	expect(whenText('2026-12-24T18:00', tr)).toBe('2026-12-24T18:00');
	expect(addressOf('Anna <anna@example.org>')).toBe('anna@example.org');
	expect(addressOf({ addr: 'bob@example.org' })).toBe('bob@example.org');
	expect(addressOf(undefined)).toBe('');
});

test('the field reads its chat while a run goes on', () => {
	expect(pollDelay(0)).toBeLessThan(pollDelay(30));
	expect(pollDelay(100)).toBe(3000);
	expect(chatRunning(null)).toBe(false);
	expect(chatRunning({ id: 'c', live: { run: 'r', chat: 'c' } })).toBe(true);
	expect(
		chatRunning({ id: 'c', messages: [{ id: 'a', role: 'assistant', status: 'running' }] }),
	).toBe(true);
	expect(chatRunning({ id: 'c', messages: [{ id: 'a', role: 'assistant', status: 'done' }] })).toBe(
		false,
	);
});
