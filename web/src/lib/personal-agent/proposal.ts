import { i18n, t, tOr, type MessageKey } from '../i18n/index.svelte.ts';
import type { Capability, Job } from './api.ts';
import { capTitle } from './labels.ts';
import { stepTool } from './sources.ts';

// 1.45: what a job of the Agent will do, in words. The card of a proposal
// never shows the call as JSON: a sentence names what happens, the rows
// below name every value that will be used (what, where, when), in the
// language of the page. A tool without a sentence of its own lists its
// arguments with translated labels.

export type ProposalRow = { label: string; value: string };
export type ProposalView = {
	/** What happens, as one sentence. */
	sentence: string;
	/** The sentence and the key facts on one line, for the chat. */
	summary: string;
	rows: ProposalRow[];
};

type Fields = Record<string, unknown>;

const created = ['calendar.create', 'contacts.create', 'reminders.create'];
// The archived agent's changes of an existing object: the server reads the
// object and words the change (its title and times are not in the call).
const worded = [
	'calendar_update',
	'calendar_delete',
	'contacts_update',
	'contacts_delete',
	'tasks_update',
	'tasks_complete',
	'tasks_delete',
];
// Values that only bind the call to a version of an object.
const hidden = ['etag', 'id', 'always', 'collection', 'collectionName', 'timezone', 'connection'];

const p = (key: string, params?: Record<string, string | number>) =>
	t(('pa.prop.' + key) as MessageKey, params);

function isFields(v: unknown): v is Fields {
	return !!v && typeof v === 'object' && !Array.isArray(v);
}
function text(v: unknown): string {
	return typeof v === 'string' ? v.trim() : typeof v === 'number' ? String(v) : '';
}
function list(v: unknown): string[] {
	return Array.isArray(v)
		? v.map((x) => (typeof x === 'string' ? x : value(x))).filter(Boolean)
		: [];
}
function locale() {
	return i18n.locale === 'en' ? 'en-GB' : 'de-DE';
}

/** Readable label of an argument; unknown ones as words. */
export function argLabel(key: string): string {
	return tOr(
		'pa.prop.arg.' + key,
		key
			.replace(/_/g, ' ')
			.replace(/([a-z])([A-Z])/g, '$1 $2')
			.toLowerCase()
			.replace(/^./, (c) => c.toUpperCase()),
	);
}

/** A value as text: yes/no, lists with commas, objects as "label: value". */
export function value(v: unknown): string {
	if (v === null || v === undefined) return '';
	if (typeof v === 'boolean') return p(v ? 'yes' : 'no');
	if (typeof v === 'string' || typeof v === 'number') return String(v);
	if (Array.isArray(v)) return v.map(value).filter(Boolean).join(', ');
	if (isFields(v))
		return Object.entries(v)
			.filter(([k, x]) => !hidden.includes(k) && value(x) !== '')
			.map(([k, x]) => argLabel(k) + ': ' + value(x))
			.join('; ');
	return '';
}

function wall(s: string): { date: Date; time: boolean } | null {
	const m = /^(\d{4})-(\d{2})-(\d{2})(?:T(\d{2}):(\d{2}))?/.exec(s);
	if (!m) return null;
	if (/[zZ]|[+-]\d{2}:\d{2}$/.test(s)) {
		const d = new Date(s);
		return isNaN(d.getTime()) ? null : { date: d, time: true };
	}
	const date = new Date(+m[1], +m[2] - 1, +m[3], m[4] ? +m[4] : 0, m[5] ? +m[5] : 0);
	return { date, time: m[4] !== undefined };
}
function day(d: Date) {
	return new Intl.DateTimeFormat(locale(), {
		weekday: 'short',
		day: 'numeric',
		month: 'short',
		year: 'numeric',
	}).format(d);
}
function clock(d: Date) {
	return new Intl.DateTimeFormat(locale(), { hour: '2-digit', minute: '2-digit' }).format(d);
}

/** A moment or a span as on a calendar: "Mi., 2. Dez. 2026, 15:00–16:00". */
export function when(start: string, end = '', allDay = false): string {
	const a = wall(start);
	if (!a) return start;
	const b = end ? wall(end) : null;
	if (allDay || !a.time) {
		if (!b) return day(a.date);
		// The end of an all-day event is the day after its last day.
		const last = new Date(b.date);
		if (allDay || !b.time) last.setDate(last.getDate() - 1);
		const span = last > a.date ? day(a.date) + ' – ' + day(last) : day(a.date);
		return allDay ? span + ' (' + p('allDay') + ')' : span;
	}
	if (!b) return day(a.date) + ', ' + clock(a.date);
	if (a.date.toDateString() === b.date.toDateString())
		return day(a.date) + ', ' + clock(a.date) + '–' + clock(b.date);
	return day(a.date) + ', ' + clock(a.date) + ' – ' + day(b.date) + ', ' + clock(b.date);
}

/** A place in the file manager: "Medien › Fotos 2026". */
export function where(root: unknown, path?: unknown): string {
	const r = text(root).replace(/^(share|volume|usb)\//, '');
	const parts = text(path).split('/').filter(Boolean);
	return [r, ...parts].filter(Boolean).join(' › ');
}

function entityName(id: string): string {
	const [domain, object = ''] = id.split('.');
	const name = object
		.replace(/_/g, ' ')
		.replace(/\b\p{L}/gu, (c) => c.toUpperCase())
		.trim();
	return (tOr('pa.prop.ha.domain.' + domain, '') + ' ' + name).trim() || id;
}

function rows(fields: Fields, skip: string[] = []): ProposalRow[] {
	return Object.entries(fields)
		.filter(([k, v]) => !hidden.includes(k) && !skip.includes(k) && value(v) !== '')
		.map(([k, v]) => ({ label: argLabel(k), value: value(v) }));
}

function view(sentence: string, facts: ProposalRow[], keys: string[] = []): ProposalView {
	const inline = facts.filter((r) => keys.includes(r.label)).map((r) => r.value);
	return { sentence, summary: [sentence, ...inline].join(' · '), rows: facts };
}

function createdView(tool: string, f: Fields): ProposalView {
	const title = text(f.title);
	const home = text(f.collectionName) || text(f.collection);
	if (tool === 'calendar.create') {
		const facts: ProposalRow[] = [
			{ label: p('arg.when'), value: when(text(f.start), text(f.end), f.allDay === true) },
			{ label: p('arg.calendar'), value: home },
			...rows(f, ['title', 'start', 'end', 'allDay']),
		].filter((r) => r.value);
		return view(p('event', { title }), facts, [p('arg.when'), p('arg.calendar')]);
	}
	if (tool === 'contacts.create') {
		const facts = [...rows(f, ['title'])];
		return view(p('contact', { name: title }), facts, [p('arg.email'), p('arg.phone')]);
	}
	const facts: ProposalRow[] = [
		...(text(f.due) ? [{ label: p('arg.due'), value: when(text(f.due)) }] : []),
		{ label: p('arg.list'), value: home },
		...rows(f, ['title', 'due']),
	].filter((r) => r.value);
	return view(p('reminder', { title }), facts, [p('arg.due')]);
}

function catalogSentence(tool: string, a: Fields): string | null {
	const action = text(a.action);
	const pick = (key: string, params: Record<string, string>) =>
		tOr('pa.prop.' + key, '') ? t(('pa.prop.' + key) as MessageKey, params) : null;
	switch (tool) {
		case 'folder_create':
			return p('folder', { where: where(a.root, a.path) });
		case 'file_rename':
			return p('rename', { from: where(a.root, a.from), to: where('', a.to) });
		case 'file_delete':
			return p('trash', { where: where(a.root, a.path) });
		case 'file_write':
			return p('write', { where: where(a.root, a.path) });
		case 'document_edit':
			return p('edit', { where: where(a.root, a.path) });
		case 'file_copy':
			return p(a.move === true ? 'move' : 'copy', {
				count: list(a.paths).length,
				where: where(a.toRoot, a.toDir),
			});
		case 'files_organize':
			return p('organize', {
				count: typeof a.planned === 'number' ? a.planned : '–',
				where: where(a.root, a.path),
				by: p(a.by === 'month' ? 'organizeMonth' : 'organizeYear'),
			});
		case 'files_move':
			return p('sort', {
				count: Array.isArray(a.moves) ? a.moves.length : 0,
				where: where(a.root),
			});
		case 'container_action':
			return pick('container.' + action, { name: text(a.container) });
		case 'app_action':
			return pick('app.' + action, { name: text(a.app) });
		case 'apps_update_all':
			return p('appsUpdate');
		case 'docker_check_updates':
			return p('imagesCheck');
		case 'docker_auto_update':
			return p(a.enabled === true ? 'autoOn' : 'autoOff', { name: text(a.app) });
		case 'vm_action':
			return pick('vm.' + action, { name: text(a.vm) });
		case 'lxc_action':
			return pick('lxc.' + action, { name: text(a.container) });
		case 'backup_action':
			return pick('backup.' + action, { name: text(a.job) });
		case 'backup_check':
			return p('backupCheck', { name: text(a.job) });
		case 'backup_restore_files':
			return p('restore', {
				count: list(a.paths).length,
				name: text(a.job),
				where: text(a.volume),
			});
		case 'backup_schedule':
			return pick('schedule.' + action, { name: text(a.job) });
		case 'stick_backup':
			return p('stick');
		case 'volume_action':
			return pick('volume.' + action, { name: text(a.volume) });
		case 'disk_test':
			return p('diskTest', { name: text(a.disk) });
		case 'share_create':
			return p('share', { name: text(a.name), where: text(a.volume) });
		case 'update_action':
			return pick('update.' + action, {});
		case 'power_action':
			return pick('power.' + action, {});
		case 'ha_call': {
			const what = list(a.entities).map(entityName).join(', ');
			const service = text(a.service);
			return (
				pick('ha.' + service, { what }) ??
				p('ha.other', { what, service: text(a.domain) + '.' + service })
			);
		}
		case 'ha_undo':
			return p('haUndo');
		case 'mail_send':
			return p('mailSend', { to: list(a.to).join(', ') });
		case 'mail_draft':
			return p('mailDraft', { to: list(a.to).join(', ') || '–' });
		case 'mail_move':
			return p('mailMove', { count: list(a.uids).length, where: text(a.to) });
		case 'mail_delete':
			return p('mailDelete', { count: list(a.uids).length });
		case 'web_search':
			return p('webSearch', { query: text(a.query) });
		case 'web_read':
			return p('webRead', { url: text(a.url) });
		case 'ping':
			return p('ping', { host: text(a.host) });
		case 'speedtest':
			return p(text(a.server) === 'own' ? 'speedtestOwn' : 'speedtest');
	}
	return null;
}

// Rows that the sentence already says in full need no repetition.
const said: Record<string, string[]> = {
	folder_create: ['root', 'path'],
	file_rename: ['root', 'from', 'to'],
	file_delete: ['root', 'path'],
	file_write: ['root', 'path'],
	document_edit: ['root', 'path'],
	container_action: ['container', 'action'],
	app_action: ['app', 'action'],
	vm_action: ['vm', 'action'],
	lxc_action: ['container', 'action'],
	backup_action: ['job', 'action'],
	backup_schedule: ['job', 'action'],
	volume_action: ['volume', 'action'],
	disk_test: ['disk'],
	share_create: ['name', 'volume'],
	update_action: ['action'],
	power_action: ['action'],
	docker_auto_update: ['app', 'enabled'],
	mail_send: ['to'],
	mail_draft: ['to'],
	mail_delete: ['uids'],
	web_search: ['query'],
	web_read: ['url'],
	ping: ['host'],
	speedtest: ['server'],
};

/**
 * What a job of the Agent does, in words; null for a job that is no
 * proposal of a single step (a chat answer, a mail reply …).
 */
export function proposalView(
	job: Job,
	caps: Capability[] = [],
	serverText = '',
): ProposalView | null {
	const tool = job.request.tool;
	if (stepTool(job) !== tool) return null;
	const data = job.preview?.data ?? job.request.args;
	if (created.includes(tool)) {
		const shown = job.preview?.data;
		const f = isFields(shown) ? shown : job.request.args;
		return isFields(f) ? createdView(tool, f) : null;
	}
	const call = isFields(data) && typeof data.tool === 'string' ? data : job.request.args;
	if (!isFields(call) || typeof call.tool !== 'string') return null;
	const name = call.tool;
	const args = isFields(call.args) ? (call.args as Fields) : {};
	const facts = rows(args, said[name] ?? []);
	if (worded.includes(name)) {
		const cap = caps.find((c) => c.id === tool);
		const sentence = serverText.trim() || (cap ? capTitle(cap) : tool);
		return view(sentence, facts);
	}
	const sentence =
		catalogSentence(name, args) ??
		(() => {
			const cap = caps.find((c) => c.id === tool);
			return cap ? capTitle(cap) : tool;
		})();
	return view(sentence, facts);
}

/** 1.83 (AP F.5): a mail the Agent proposes to send (mail_send), for the
 * editor of the approval card and the warning about recipients that are
 * neither the sender of the answered mail nor in the contacts. */
export type MailToSend = { args: Fields; warn: string[] };
export function mailToSend(job: Job | undefined): MailToSend | null {
	if (!job || job.request.tool !== 'mail.new') return null;
	const data = job.preview?.data ?? job.request.args;
	if (!isFields(data) || data.tool !== 'mail_send' || !isFields(data.args)) return null;
	const warn = Array.isArray(data.warn)
		? data.warn.filter((w): w is string => typeof w === 'string')
		: [];
	return { args: data.args, warn };
}
