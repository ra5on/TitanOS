// 1.95: the tasks of the Kyce fields in Mail, Calendar, Contacts and
// Notizen (docs/KYCE.md "Kyce in den Programmen"). titand says which tasks
// the account may run and how (GET /kyce/helpers); a task is an ordinary
// run of Kyce in a chat of its own. What the answer hands back – the text
// of a reply, the fields of an event – the field takes over into the
// program (the person sends or saves it there).
import { api } from '../api.ts';
import type { KyceItem } from './open.ts';

export type HelperFrom = 'mail' | 'calendar' | 'contacts' | 'notes';
export type HelperMode = 'read' | 'do' | 'answer';
export type Helper = {
	id: string;
	kinds: string[];
	needs?: 'item' | 'text';
	text?: 'question' | 'data' | 'hint';
	block?: 'antwort' | 'termin';
	write?: string;
	mode: HelperMode;
	asks?: boolean;
};
export type HelperState = {
	from: HelperFrom;
	blocked: '' | 'off' | 'admin' | 'stopped' | 'model';
	read: boolean;
	helpers: Helper[];
};
export type Started = { chat: string; run: string; message: string };

export function loadHelpers(from: HelperFrom): Promise<HelperState> {
	return api.get<HelperState>('/kyce/helpers?from=' + from);
}

export function runHelper(
	id: string,
	body: { items: KyceItem[]; text?: string; quote?: string; lang?: string; chat?: string },
): Promise<Started> {
	return api.post<Started>('/kyce/helpers/' + encodeURIComponent(id), body);
}

/** Whether a task fits what is selected now. */
export function helperFits(h: Helper, items: KyceItem[]): boolean {
	if (h.text === 'question') return false; // the field's own question
	if (h.needs === 'text') return false; // the "from text" row
	const kinds = new Set(items.map((i) => i.kind));
	if (h.needs === 'item') return h.kinds.some((k) => k && kinds.has(k));
	// Without an item: tasks about the program as a whole.
	return h.kinds.includes('');
}

/** The tasks that work on a text the person writes ("Termin aus Text"). */
export function textHelpers(list: Helper[]): Helper[] {
	return list.filter((h) => h.needs === 'text' && h.text === 'data');
}

/** The task that takes the person's own question. */
export function askHelper(list: Helper[]): Helper | undefined {
	return list.find((h) => h.text === 'question');
}

/**
 * Same thing selected: the field keeps one chat per thing while it is
 * open (a new mail, note or contact begins a new chat).
 */
export function itemsKey(items: KyceItem[]): string {
	return JSON.stringify(items.map((i) => [i.kind, i.id]));
}

// ---------- what the answer hands back ----------

/** The text of a fenced block ```name … ``` of an answer ('' when none). */
export function extractBlock(answer: string | undefined, name: string): string {
	if (!answer) return '';
	const re = new RegExp('```' + name + '[ \\t]*\\r?\\n([\\s\\S]*?)\\r?\\n?```', 'i');
	const m = re.exec(answer);
	return m ? m[1].trim() : '';
}

/** The answer without the ```name block (shown on its own, e.g. as an event). */
export function withoutBlock(answer: string, name: string): string {
	const re = new RegExp('```' + name + '[ \\t]*\\r?\\n[\\s\\S]*?\\r?\\n?```', 'i');
	return answer.replace(re, '').trim();
}

export type EventDraft = {
	title: string;
	date: string;
	time?: string;
	end?: string;
	endDate?: string;
	location?: string;
	notes?: string;
};

const DATE = /^\d{4}-\d{2}-\d{2}$/;
const CLOCK = /^\d{2}:\d{2}$/;
const line = (v: unknown, max: number) =>
	typeof v === 'string' ? v.replace(/\s+/g, ' ').trim().slice(0, max) : '';

/** The fields of an event of the block ```termin``` (null when unusable). */
export function eventDraft(answer: string | undefined): EventDraft | null {
	const raw = extractBlock(answer, 'termin');
	if (!raw) return null;
	let v: Record<string, unknown>;
	try {
		v = JSON.parse(raw);
	} catch {
		return null;
	}
	if (!v || typeof v !== 'object') return null;
	const date = line(v.date, 10);
	if (!DATE.test(date)) return null;
	const out: EventDraft = { title: line(v.title, 200), date };
	const time = line(v.time, 5),
		end = line(v.end, 5),
		endDate = line(v.endDate, 10);
	if (CLOCK.test(time)) out.time = time;
	if (CLOCK.test(end)) out.end = end;
	if (DATE.test(endDate) && endDate >= date) out.endDate = endDate;
	const location = line(v.location, 500);
	if (location) out.location = location;
	if (typeof v.notes === 'string' && v.notes.trim())
		out.notes = v.notes.replace(/\r\n?/g, '\n').trim().slice(0, 4000);
	return out;
}

/** The new event in the calendar's editor (nothing is saved before "Sichern"). */
export function eventHref(d: EventDraft, back = ''): string {
	const q = new URLSearchParams({ date: d.date });
	if (d.title) q.set('title', d.title);
	if (d.time) q.set('time', d.time);
	else q.set('allDay', '1');
	if (d.end) q.set('end', d.end);
	if (d.endDate) q.set('endDate', d.endDate);
	if (d.location) q.set('location', d.location);
	if (d.notes) q.set('notes', d.notes);
	if (back) q.set('back', back);
	return '/calendar/event?' + q.toString();
}

// ---------- a reply into the mail editor ----------

const REPLY_KEY = 'titanos.kyce.reply';
const REPLY_TTL = 10 * 60 * 1000;
type Store = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>;
const session = (): Store | null => {
	try {
		return globalThis.sessionStorage ?? null;
	} catch {
		return null;
	}
};

export type ReplyRef = { account: string; folder: string; uid: string | number };
const replyId = (r: ReplyRef) => [r.account, r.folder, String(r.uid)].join('/');

/**
 * Keeps the text of a reply for the mail editor of this tab (the editor of
 * a window is a frame of the same tab): only the editor of the same mail
 * takes it, once, within ten minutes.
 */
export function keepReply(ref: ReplyRef, text: string, store = session(), now = Date.now()): void {
	store?.setItem(
		REPLY_KEY,
		JSON.stringify({ id: replyId(ref), text: text.slice(0, 20000), at: now }),
	);
}

export function takeReply(ref: ReplyRef, store = session(), now = Date.now()): string {
	if (!store) return '';
	const raw = store.getItem(REPLY_KEY);
	if (!raw) return '';
	try {
		const v = JSON.parse(raw) as { id?: string; text?: string; at?: number };
		if (v.id !== replyId(ref)) return '';
		store.removeItem(REPLY_KEY);
		if (typeof v.at !== 'number' || now - v.at > REPLY_TTL) return '';
		return typeof v.text === 'string' ? v.text : '';
	} catch {
		store.removeItem(REPLY_KEY);
		return '';
	}
}

export function replyHref(ref: ReplyRef, back = ''): string {
	const q = new URLSearchParams({
		mode: 'reply',
		a: ref.account,
		f: ref.folder,
		uid: String(ref.uid),
	});
	if (back) q.set('back', back);
	return '/mail/compose?' + q.toString();
}

// ---------- preset schedules ----------

export type MadeSchedule = { id: string; title: string; when: string; next: string };
export type PresetParam = { id: string; required: boolean; max: number };
export type Preset = {
	id: string;
	kind: 'watch' | 'outlook' | 'review';
	areas: string[];
	when: string;
	whens: string[];
	params: PresetParam[];
	quiet: boolean;
	available: boolean;
	missing?: string;
};

export type PresetList = { presets: Preset[]; zone: string; quiet: string };
export function loadPresets(): Promise<PresetList> {
	return api.get<PresetList>('/kyce/presets');
}

export function createPreset(
	id: string,
	body: { when?: string; params?: Record<string, string>; project?: string },
): Promise<MadeSchedule> {
	return api.post<MadeSchedule>('/kyce/presets/' + encodeURIComponent(id), body);
}

/** The address of a mail (a contact's or a header's) without its name. */
export function addressOf(from: { addr?: string } | string | undefined | null): string {
	if (!from) return '';
	if (typeof from === 'string') {
		const m = /<([^>]+)>/.exec(from);
		return (m ? m[1] : from).trim();
	}
	return (from.addr ?? '').trim();
}

const DAYS = ['so', 'mo', 'di', 'mi', 'do', 'fr', 'sa'];

/**
 * A "when" of a preset in words ("Täglich um 07:00", "Stündlich"); the
 * forms titand reads (docs/KYCE.md "Zeitpläne"). `tr` is t() of i18n.
 */
export function whenText(
	when: string,
	tr: (key: string, v?: Record<string, string>) => string,
): string {
	const w = when.trim().toLowerCase().replace(/\s+/g, ' ');
	let m = /^(every|in) (\d+) ?(m|min|h|d)$/.exec(w);
	if (m) {
		const n = Number(m[2]);
		const unit = m[3] === 'h' ? 'h' : m[3] === 'd' ? 'd' : 'm';
		if (m[1] === 'every' && n === 1 && unit === 'h') return tr('kyceapp.when.hourly');
		return tr(`kyceapp.when.${m[1]}.${unit}`, { n: String(n) });
	}
	m = /^(daily|weekdays) (\d{2}:\d{2})$/.exec(w);
	if (m) return tr('kyceapp.when.' + m[1], { time: m[2] });
	m = /^weekly ([a-z]+) (\d{2}:\d{2})$/.exec(w);
	if (m && DAYS.includes(m[1])) return tr('kyceapp.when.weekly.' + m[1], { time: m[2] });
	return when;
}
