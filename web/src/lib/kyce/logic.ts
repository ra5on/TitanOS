// 1.94: the logic of the Kyce window without the DOM – the chat list
// (each chat once, pinned first, a date to tell equal titles apart), the
// live state of the runs from the event stream, the steps of a run as
// short words ("Kalender gelesen") and the dates. Tested in
// tests/lib/kyce.test.ts.
import { formatDate, formatDateTime, formatTime } from '../format.ts';
import { t, tOr } from '../i18n/index.svelte.ts';
import type { KyceEvent } from './stream.ts';
import type { ChatInfo, KyceState, Message, Run, SearchHit, Step } from './types.ts';

// ---------- dates ----------

/** A Date for an ISO text, or null when there is none or it is broken. */
export function when(iso: string | undefined | null): Date | null {
	if (!iso) return null;
	const d = new Date(iso);
	return Number.isNaN(d.getTime()) || d.getFullYear() < 2000 ? null : d;
}

/** Short: the time today, else the date ('' without a date). */
export function shortDate(iso: string | undefined | null, now = new Date()): string {
	const d = when(iso);
	if (!d) return '';
	const today = d.toDateString() === now.toDateString();
	return today ? formatTime(d) : formatDate(d);
}

/** Date and time ('' without a date). */
export function longDate(iso: string | undefined | null): string {
	const d = when(iso);
	return d ? formatDateTime(d) : '';
}

// ---------- the chat list ----------

/** The title to show: titand's title, else "Neuer Chat". */
export function chatTitle(c: { title?: string } | null | undefined): string {
	const title = c?.title?.trim();
	return title || t('kyce.chat.untitled');
}

const time = (c: ChatInfo) => when(c.updated)?.getTime() ?? when(c.created)?.getTime() ?? 0;

/** Each chat once (the newest state of an id), newest first. */
export function uniqueChats(list: (ChatInfo | null | undefined)[]): ChatInfo[] {
	const byId = new Map<string, ChatInfo>();
	for (const c of list) {
		if (!c || typeof c.id !== 'string' || !c.id) continue;
		const had = byId.get(c.id);
		if (!had || time(c) >= time(had)) byId.set(c.id, c);
	}
	return [...byId.values()].sort((a, b) => time(b) - time(a));
}

/** Pinned and the rest, each chat in one of them only. */
export function chatGroups(list: ChatInfo[]): { pinned: ChatInfo[]; recent: ChatInfo[] } {
	const all = uniqueChats(list);
	return { pinned: all.filter((c) => c.pinned), recent: all.filter((c) => !c.pinned) };
}

/** Titles that more than one chat has: those chats show date and time. */
export function sharedTitles(list: ChatInfo[]): Set<string> {
	const seen = new Map<string, number>();
	for (const c of uniqueChats(list)) {
		const title = chatTitle(c).toLowerCase();
		seen.set(title, (seen.get(title) ?? 0) + 1);
	}
	return new Set([...seen].filter(([, n]) => n > 1).map(([title]) => title));
}

/** Search hits per message → one entry per chat, in the order of the best hit. */
export function hitsByChat(hits: (SearchHit | null | undefined)[]): SearchHit[] {
	const out = new Map<string, SearchHit>();
	for (const h of hits) if (h?.chat && !out.has(h.chat)) out.set(h.chat, h);
	return [...out.values()];
}

/** The beginning of a long text for a hit (marked data-cut="excerpt" where shown). */
export function excerpt(text: string | undefined, max = 140): string {
	const clean = (text ?? '').replace(/\s+/g, ' ').trim();
	if (clean.length <= max) return clean;
	const cut = clean.slice(0, max);
	const space = cut.lastIndexOf(' ');
	return (space > max / 2 ? cut.slice(0, space) : cut) + ' …';
}

// ---------- live runs ----------

/** What the page shows of a run while it goes on. */
export type LiveRun = {
	run: string;
	chat: string;
	/** The id of the answer in the chat ('' until the stream or the POST names it). */
	message: string;
	content: string;
	thinking: string;
	steps: Step[];
	foreign: boolean;
};

export function liveFrom(r: Run, message = ''): LiveRun {
	return {
		run: r.run,
		chat: r.chat,
		message,
		content: r.content ?? '',
		thinking: r.thinking ?? '',
		steps: (r.steps ?? []).map((s) => ({ ...s })),
		foreign: !!r.foreign,
	};
}

/** What the page has to do after an event besides showing the live state. */
export type Followup = { list?: boolean; chat?: string; all?: boolean };

/**
 * Applies an event to the live runs (keyed by chat). Events of an older run
 * of the chat than the one known are dropped; a new run replaces it.
 */
export function applyEvent(live: Record<string, LiveRun>, e: KyceEvent): Followup {
	switch (e.type) {
		case 'resync':
			return { all: true };
		case 'ready': {
			const keep = new Set(e.running.map((r) => r.chat));
			for (const chat of Object.keys(live)) if (!keep.has(chat)) delete live[chat];
			for (const r of e.running) {
				const had = live[r.chat];
				live[r.chat] = liveFrom(r, had?.run === r.run ? had.message : '');
			}
			return { list: true };
		}
		case 'run': {
			const had = live[e.chat];
			if (had?.run === e.run) had.message ||= e.message;
			else
				live[e.chat] = {
					run: e.run,
					chat: e.chat,
					message: e.message,
					content: '',
					thinking: '',
					steps: [],
					foreign: false,
				};
			return { list: true, chat: e.chat };
		}
		case 'done':
			if (live[e.chat]?.run === e.run || !live[e.chat]) delete live[e.chat];
			return { list: true, chat: e.chat };
	}
	let r = live[e.chat];
	if (r && r.run !== e.run) return {};
	if (!r) {
		// A run that began before the stream was there: known from now on.
		r = live[e.chat] = {
			run: e.run,
			chat: e.chat,
			message: '',
			content: '',
			thinking: '',
			steps: [],
			foreign: false,
		};
	}
	switch (e.type) {
		case 'round':
			r.content = '';
			r.thinking = '';
			break;
		case 'delta':
			r.content += e.content;
			r.thinking += e.thinking;
			break;
		case 'step':
		case 'result': {
			const merged = { ...r.steps[e.index], ...e.step };
			if (e.index < r.steps.length) r.steps[e.index] = merged;
			else r.steps.push(merged);
			if (e.step.foreign) r.foreign = true;
			break;
		}
		case 'approval': {
			// No index: it belongs to the step that waits (the last one running).
			let i = -1;
			for (let k = r.steps.length - 1; k >= 0; k--)
				if (r.steps[k].state === 'running' && r.steps[k].name === e.step.name) {
					i = k;
					break;
				}
			if (i < 0)
				for (let k = r.steps.length - 1; k >= 0; k--)
					if (r.steps[k].state === 'running') {
						i = k;
						break;
					}
			if (i < 0) r.steps.push(e.step);
			else r.steps[i] = { ...r.steps[i], ...e.step };
			break;
		}
	}
	return {};
}

/**
 * Has the run of `live` ended according to the chat titand sent? True when
 * the chat has no run going on and the answer of the run is there and no
 * longer running.
 */
export function runEnded(
	chat: { live?: Run | null; messages?: Message[] },
	live: LiveRun,
): boolean {
	if (chat.live?.run) return false;
	return (chat.messages ?? []).some(
		(m) =>
			!!m &&
			m.role === 'assistant' &&
			m.status !== 'running' &&
			((!!live.message && m.id === live.message) || (!!m.run && m.run === live.run)),
	);
}

// ---------- a chat's messages as the page shows them ----------

export type Turn =
	| { kind: 'user'; message: Message }
	| {
			kind: 'answer';
			/** The answer (or a stand-in while it runs and was not read yet). */
			message: Message;
			steps: Step[];
			running: boolean;
			content: string;
			thinking: string;
	  };

/**
 * The messages in turns: each question, then the answer with the steps of
 * its run. A running answer shows the live state of its run.
 */
export function turns(messages: Message[] | undefined, live?: LiveRun): Turn[] {
	const out: Turn[] = [];
	let pending: Step[] = [];
	let usedLive = false;
	for (const m of messages ?? []) {
		if (!m || !m.id) continue;
		if (m.role === 'user') {
			if (pending.length) {
				out.push({
					kind: 'answer',
					message: { id: m.id + '-steps', role: 'assistant' },
					steps: pending,
					running: false,
					content: '',
					thinking: '',
				});
				pending = [];
			}
			out.push({ kind: 'user', message: m });
		} else if (m.role === 'tool') {
			if (m.tool?.name) pending.push(m.tool);
		} else if (m.role === 'assistant') {
			const isLive =
				!!live &&
				m.status === 'running' &&
				(live.message ? live.message === m.id : !m.run || m.run === live.run);
			if (isLive) usedLive = true;
			out.push({
				kind: 'answer',
				message: m,
				steps: isLive ? [...pending, ...live.steps] : pending,
				running: isLive || m.status === 'running',
				content: isLive ? live.content : (m.content ?? ''),
				thinking: isLive ? live.thinking : (m.thinking ?? ''),
			});
			pending = [];
		}
	}
	// A live run whose answer is already there and finished (it ended before
	// the page knew it began) is not shown a second time.
	const ended = !!live && runEnded({ messages }, live);
	if (live && !usedLive && !ended)
		out.push({
			kind: 'answer',
			message: { id: live.message || live.run, role: 'assistant', status: 'running' },
			steps: [...pending, ...live.steps],
			running: true,
			content: live.content,
			thinking: live.thinking,
		});
	return out;
}

// ---------- steps in words ----------

const AREAS: [RegExp, string][] = [
	[/^docs_/, 'help'],
	[/^(files?_|folder_|document_|my_shares$|search_all$)/, 'files'],
	[/^mail_/, 'mail'],
	[/^calendar_/, 'calendar'],
	[/^contacts_/, 'contacts'],
	[/^tasks_/, 'reminders'],
	[/^notes_/, 'notes'],
	[/^(web_|weather$|football$)/, 'web'],
	[/^ha_/, 'home'],
	[/^memory$/, 'memory'],
	[/^skill_/, 'skills'],
	[/^chat_search$/, 'chats'],
	[/^schedule$/, 'schedules'],
	[/^project$/, 'projects'],
	[/^delegate$/, 'delegate'],
	[/^notify$/, 'notify'],
	[/^tools_load$/, 'tools'],
];

/** The area of a tool for its words ("Kalender"); 'nas' for the NAS's own tools. */
export function stepArea(name: string): string {
	for (const [re, area] of AREAS) if (re.test(name)) return area;
	return 'nas';
}

/** What a step does: read, write, delete or send. */
export function stepKind(name: string, args?: unknown): 'read' | 'write' | 'delete' | 'send' {
	if (name === 'mail_send' || name === 'notify' || name === 'calendar_invite') return 'send';
	if (/_delete$/.test(name)) return 'delete';
	const action =
		args && typeof args === 'object' && typeof (args as { action?: unknown }).action === 'string'
			? (args as { action: string }).action
			: '';
	// 1.95: the project tool names its operation `op` (as Kyce for Android).
	if (name === 'project') {
		const op =
			args && typeof args === 'object' && typeof (args as { op?: unknown }).op === 'string'
				? (args as { op: string }).op
				: '';
		return op === 'list' ? 'read' : op === 'remove' ? 'delete' : 'write';
	}
	if (['memory', 'skill_manage', 'schedule'].includes(name)) {
		if (/^(list|view|read|get)$/.test(action)) return 'read';
		if (/^(delete|remove)$/.test(action)) return 'delete';
		return 'write';
	}
	if (name === 'delegate') return 'write';
	if (
		/_(create|update|write|edit|rename|move|organize|copy|draft|complete|action|call|undo|restore_files|schedule|update_all|auto_update|check_updates|backup|check)$/.test(
			name,
		) ||
		name === 'folder_create' ||
		name === 'stick_backup' ||
		name === 'disk_test'
	)
		return 'write';
	return 'read';
}

/** The step in a few words: "Kalender gelesen", "Liest Kalender". */
export function stepLabel(s: Step): string {
	const area = tOr('kyce.area.' + stepArea(s.name), t('kyce.area.nas'));
	if (s.name === 'delegate') return t('kyce.step.delegate');
	if (s.name === 'tools_load') return t('kyce.step.tools');
	const kind = stepKind(s.name, s.args);
	const phase = s.state === 'running' || s.state === 'asking' ? 'running' : 'done';
	return t(`kyce.step.${kind}.${phase}` as 'kyce.step.read.done', { area });
}

/** The state of a step in words, '' for a plain success. */
export function stepStateText(state: string): string {
	if (state === 'done' || !state) return '';
	return tOr('kyce.stepState.' + state, t('kyce.stepState.failed'));
}

/** The arguments of a step as readable text ('' without any). */
export function argsText(args: unknown): string {
	if (args === undefined || args === null) return '';
	if (typeof args === 'string') return args;
	try {
		const text = JSON.stringify(args, null, 2);
		return text === '{}' || text === '[]' ? '' : text;
	} catch {
		return '';
	}
}

/** The status of an answer in words ('' for done or running). */
export function answerStatusText(status: string | undefined): string {
	if (!status || status === 'done' || status === 'running') return '';
	return tOr('kyce.status.' + status, t('kyce.status.failed'));
}

// ---------- the question with what the person looked at ----------

export type ContextItem = {
	kind: string;
	id: string;
	label?: string;
	ref?: Record<string, string>;
};
export type OpenContext = { from: string; items: ContextItem[]; text?: string };

/** Reads ?ctx= (base64url JSON, docs/KYCE.md); null when it is broken. */
export function readContext(raw: string | null): OpenContext | null {
	if (!raw) return null;
	try {
		const b64 = raw.replace(/-/g, '+').replace(/_/g, '/');
		const bytes = Uint8Array.from(atob(b64), (c) => c.charCodeAt(0));
		const v = JSON.parse(new TextDecoder().decode(bytes)) as Record<string, unknown>;
		if (!v || typeof v !== 'object') return null;
		const items = (Array.isArray(v.items) ? v.items : [])
			.filter(
				(i): i is ContextItem =>
					!!i &&
					typeof i === 'object' &&
					typeof (i as ContextItem).kind === 'string' &&
					typeof (i as ContextItem).id === 'string',
			)
			.slice(0, 20)
			.map((i) => {
				const ref: Record<string, string> = {};
				if (i.ref && typeof i.ref === 'object')
					for (const [k, val] of Object.entries(i.ref))
						if (typeof val === 'string' && val) ref[k] = val;
				return {
					kind: i.kind,
					id: i.id,
					...(typeof i.label === 'string' && i.label ? { label: i.label } : {}),
					...(Object.keys(ref).length ? { ref } : {}),
				};
			});
		const text = typeof v.text === 'string' ? v.text : '';
		if (!items.length && !text) return null;
		return { from: typeof v.from === 'string' ? v.from : '', items, ...(text ? { text } : {}) };
	} catch {
		return null;
	}
}

/** The name of a context item to show: its label, else its kind in words. */
export function itemLabel(i: ContextItem): string {
	return i.label?.trim() || tOr('kyce.ctx.kind.' + i.kind.split('.')[0], t('kyce.ctx.kind.other'));
}

/**
 * The first question with the context: the person's words, then the things
 * named with their references, so that Kyce reads them itself with its
 * tools (docs/KYCE.md: the page gives the context as text).
 */
export function questionWithContext(text: string, ctx: OpenContext | null): string {
	if (!ctx || !ctx.items.length) return text;
	const lines = ctx.items.map((i) => {
		const ref = { kind: i.kind, id: i.id, ...(i.ref ?? {}) };
		return `- ${i.label ? i.label + ' ' : ''}${JSON.stringify(ref)}`;
	});
	return `${text}\n\n${t('kyce.ctx.preamble', { from: tOr('kyce.ctx.from.' + ctx.from, ctx.from || '-') })}\n${lines.join('\n')}`;
}

// ---------- why no question can be sent ----------

/**
 * Why Kyce takes no question now, in words ('' when it does): switched off
 * for the account by an administrator, stopped for the whole NAS, stopped
 * by the person, or no model chosen – the first that applies.
 */
export function blockedReason(s: KyceState | null | undefined): string {
	if (!s) return '';
	if (s.off) return t('kyce.blocked.off');
	if (s.adminStopped) return t('kyce.blocked.admin');
	if (s.stopped) return t('kyce.blocked.stopped');
	if (!s.models?.text?.name) return t('kyce.blocked.noModel');
	return '';
}

/** Whether the person can switch Kyce on again themselves (only their own stop). */
export function canResume(s: KyceState | null | undefined): boolean {
	return !!s?.stopped && !s.adminStopped && !s.off;
}
