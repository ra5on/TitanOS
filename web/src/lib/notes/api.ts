// 1.56 (PLAN §140, docs/NOTIZEN.md): the routes of Notizen. Every answer
// is checked before it is used; ids are the viewer's (a shared note has
// the grant's id, never the owner's).
import { api, ApiError } from '../api.ts';

export type Attachment = {
	id: string;
	name: string;
	type: string;
	size: number;
	created: string;
	/** 1.62: encrypted in the browser (a locked note) */
	encrypted?: boolean;
};
export type Note = {
	id: string;
	folder?: string;
	title: string;
	excerpt?: string;
	pinned?: boolean;
	created: string;
	updated: string;
	rev: number;
	size: number;
	by?: string;
	sharedBy?: string;
	readOnly?: boolean;
	shares?: number;
	attachments: Attachment[];
	text?: string;
	// 1.60 (PLAN §147)
	tags?: string[];
	template?: boolean;
	trashed?: string;
	/** 1.62: the text is an envelope; the title is the plain one */
	locked?: boolean;
};
export type Folder = {
	id: string;
	name: string;
	parent?: string;
	sharedBy?: string;
	readOnly?: boolean;
	shares?: number;
};
export type NotesView = { folders: Folder[]; notes: Note[] };
export type Hit = { note: Note; line?: string };
export type AppState = {
	enabled: boolean;
	volume?: string;
	available: boolean;
	target?: string;
};

const enc = encodeURIComponent;
const bad = () => new ApiError(0, 'invalid_response', 'unexpected answer');

const str = (v: unknown) => (typeof v === 'string' ? v : '');

function attachmentOf(raw: unknown): Attachment | null {
	const a = raw as Record<string, unknown> | null;
	if (!a || typeof a !== 'object' || typeof a.id !== 'string') return null;
	return {
		id: a.id,
		name: str(a.name),
		type: str(a.type),
		size: typeof a.size === 'number' ? a.size : 0,
		created: str(a.created),
		encrypted: a.encrypted === true,
	};
}

export function noteOf(raw: unknown): Note | null {
	const n = raw as Record<string, unknown> | null;
	if (!n || typeof n !== 'object' || typeof n.id !== 'string') return null;
	return {
		id: n.id,
		folder: str(n.folder) || undefined,
		title: str(n.title),
		excerpt: n.locked === true ? undefined : str(n.excerpt),
		pinned: n.pinned === true,
		created: str(n.created),
		updated: str(n.updated),
		rev: typeof n.rev === 'number' ? n.rev : 0,
		size: typeof n.size === 'number' ? n.size : 0,
		by: str(n.by) || undefined,
		sharedBy: str(n.sharedBy) || undefined,
		readOnly: n.readOnly === true,
		shares: typeof n.shares === 'number' ? n.shares : 0,
		attachments: Array.isArray(n.attachments)
			? n.attachments.map(attachmentOf).filter((a): a is Attachment => !!a)
			: [],
		text: typeof n.text === 'string' ? n.text : undefined,
		tags: Array.isArray(n.tags) ? n.tags.filter((x): x is string => typeof x === 'string') : [],
		template: n.template === true,
		trashed: str(n.trashed) || undefined,
		locked: n.locked === true,
	};
}

function folderOf(raw: unknown): Folder | null {
	const f = raw as Record<string, unknown> | null;
	if (!f || typeof f !== 'object' || typeof f.id !== 'string' || typeof f.name !== 'string')
		return null;
	return {
		id: f.id,
		name: f.name,
		parent: str(f.parent) || undefined,
		sharedBy: str(f.sharedBy) || undefined,
		readOnly: f.readOnly === true,
		shares: typeof f.shares === 'number' ? f.shares : 0,
	};
}

function must<T>(v: T | null): T {
	if (!v) throw bad();
	return v;
}

export async function loadNotes(): Promise<NotesView> {
	const raw = (await api.get<unknown>('/notes')) as { folders?: unknown; notes?: unknown } | null;
	if (!raw || !Array.isArray(raw.folders) || !Array.isArray(raw.notes)) throw bad();
	return {
		folders: raw.folders.map(folderOf).filter((f): f is Folder => !!f),
		notes: raw.notes.map(noteOf).filter((n): n is Note => !!n),
	};
}

export async function searchNotes(q: string, signal?: AbortSignal): Promise<Hit[]> {
	const raw = await api.get<unknown>('/notes/search?q=' + enc(q), signal);
	if (!Array.isArray(raw)) throw bad();
	return raw
		.map((h): Hit | null => {
			const note = noteOf((h as { note?: unknown })?.note);
			return note ? { note, line: str((h as { line?: unknown }).line) || undefined } : null;
		})
		.filter((h): h is Hit => !!h);
}

export const getNote = async (id: string, signal?: AbortSignal) =>
	must(noteOf(await api.get(`/notes/notes/${enc(id)}`, signal)));
export const createNote = async (folder: string, text: string) =>
	must(noteOf(await api.post('/notes/notes', { folder, text })));
export const saveNote = async (id: string, text: string, rev: number) =>
	must(noteOf(await api.put(`/notes/notes/${enc(id)}`, { text, rev })));
export const pinNote = async (id: string, pinned: boolean) =>
	must(noteOf(await api.put(`/notes/notes/${enc(id)}`, { pinned })));
export const moveNote = async (id: string, folder: string) =>
	must(noteOf(await api.put(`/notes/notes/${enc(id)}`, { folder })));
// 1.58 (PLAN §146): the earlier versions of a note, newest first.
export type Version = {
	rev: number;
	saved: string;
	by?: string;
	title: string;
	size: number;
	text?: string;
};
function versionOf(raw: unknown): Version | null {
	if (!raw || typeof raw !== 'object') return null;
	const v = raw as Record<string, unknown>;
	if (typeof v.rev !== 'number' || typeof v.saved !== 'string') return null;
	return {
		rev: v.rev,
		saved: v.saved,
		by: typeof v.by === 'string' ? v.by : undefined,
		title: typeof v.title === 'string' ? v.title : '',
		size: typeof v.size === 'number' ? v.size : 0,
		text: typeof v.text === 'string' ? v.text : undefined,
	};
}
export async function listVersions(id: string): Promise<Version[]> {
	const raw = (await api.get<unknown>(`/notes/notes/${enc(id)}/versions`)) as {
		versions?: unknown;
	};
	const list = Array.isArray(raw?.versions) ? raw.versions : [];
	return list.map(versionOf).filter((v): v is Version => !!v);
}
export async function getVersion(id: string, rev: number): Promise<Version> {
	const v = versionOf(await api.get(`/notes/notes/${enc(id)}/versions/${rev}`));
	if (!v) throw bad();
	return v;
}
// 1.61 (PLAN §147): the card of a link, export and import.
export type LinkPreview = {
	url: string;
	site: string;
	title: string;
	description?: string;
	image?: string;
};
const previews = new Map<string, Promise<LinkPreview | null>>();
export function getPreview(url: string): Promise<LinkPreview | null> {
	let p = previews.get(url);
	if (!p) {
		p = api
			.get<unknown>('/notes/preview?url=' + encodeURIComponent(url))
			.then((raw) => {
				const v = raw as Record<string, unknown> | null;
				if (!v || typeof v.title !== 'string') return null;
				const image =
					typeof v.image === 'string' && /^data:image\/(png|jpeg|webp|gif);base64,/.test(v.image)
						? v.image
						: undefined;
				return {
					url: typeof v.url === 'string' ? v.url : url,
					site: typeof v.site === 'string' ? v.site : '',
					title: v.title,
					description: typeof v.description === 'string' ? v.description : undefined,
					image,
				};
			})
			.catch(() => null);
		previews.set(url, p);
	}
	return p;
}
export const exportURL = '/api/v1/notes/export';
export type ImportResult = {
	folder: string;
	notes: number;
	folders: number;
	attachments: number;
	skipped?: string[];
};
export async function importNotes(file: File): Promise<ImportResult> {
	const name = file.name.toLowerCase();
	const kind = name.endsWith('.jex') ? 'jex' : name.endsWith('.zip') ? 'zip' : 'md';
	return api.post<ImportResult>('/notes/import?kind=' + kind, file);
}

// 1.60 (PLAN §147): the Papierkorb, templates and backlinks.
export async function loadTrash(): Promise<{ notes: Note[]; days: number }> {
	const raw = (await api.get<unknown>('/notes/trash')) as { notes?: unknown; days?: unknown };
	const notes = Array.isArray(raw?.notes)
		? raw.notes.map(noteOf).filter((n): n is Note => !!n)
		: [];
	return { notes, days: typeof raw?.days === 'number' ? raw.days : 30 };
}
export const emptyTrash = () => api.delete('/notes/trash');
export const restoreNote = async (id: string) =>
	must(noteOf(await api.put(`/notes/notes/${enc(id)}`, { restore: true })));
export const setTemplate = async (id: string, template: boolean) =>
	must(noteOf(await api.put(`/notes/notes/${enc(id)}`, { template })));
export async function loadBacklinks(id: string): Promise<Note[]> {
	const raw = (await api.get<unknown>(`/notes/notes/${enc(id)}/backlinks`)) as { notes?: unknown };
	return Array.isArray(raw?.notes) ? raw.notes.map(noteOf).filter((n): n is Note => !!n) : [];
}
export const deleteNote = (id: string) => api.delete(`/notes/notes/${enc(id)}`);
export const leaveShared = (id: string) => api.delete(`/notes/shared/${enc(id)}`);

export const createFolder = async (name: string, parent: string) =>
	must(folderOf(await api.post('/notes/folders', { name, parent })));
export const renameFolder = async (id: string, name: string) =>
	must(folderOf(await api.put(`/notes/folders/${enc(id)}`, { name })));
export const deleteFolder = (id: string) => api.delete(`/notes/folders/${enc(id)}`);
export async function folderContent(id: string): Promise<{ folders: number; notes: number }> {
	const raw = (await api.get<unknown>(`/notes/folders/${enc(id)}/content`)) as Record<
		string,
		unknown
	> | null;
	if (!raw || typeof raw.notes !== 'number' || typeof raw.folders !== 'number') throw bad();
	return { folders: raw.folders, notes: raw.notes };
}

export async function attach(id: string, file: File, unlocking = false): Promise<Attachment> {
	return must(
		attachmentOf(
			await api.post(
				`/notes/notes/${enc(id)}/attachments?name=${enc(file.name)}${unlocking ? '&unlocking=1' : ''}`,
				file,
			),
		),
	);
}
// 1.62 (PLAN §147): a locked note – its envelope with the plain title,
// lock and unlock, encrypted attachments.
export const saveLockedNote = async (id: string, text: string, rev: number, title: string) =>
	must(noteOf(await api.put(`/notes/notes/${enc(id)}`, { text, rev, title })));
export const lockNote = async (id: string, text: string, rev: number, title: string) =>
	must(noteOf(await api.put(`/notes/notes/${enc(id)}`, { text, rev, title, lock: true })));
export const unlockNote = async (id: string, text: string, rev: number) =>
	must(noteOf(await api.put(`/notes/notes/${enc(id)}`, { text, rev, unlock: true })));
export async function attachEncrypted(id: string, name: string, blob: Blob): Promise<Attachment> {
	return must(
		attachmentOf(
			await api.post(`/notes/notes/${enc(id)}/attachments?name=${enc(name)}&encrypted=1`, blob),
		),
	);
}
export async function attachmentBytes(note: string, att: string): Promise<ArrayBuffer> {
	const res = await fetch(attachmentURL(note, att, true), { credentials: 'same-origin' });
	if (!res.ok) throw new Error(String(res.status));
	return res.arrayBuffer();
}
export const detach = (id: string, att: string) =>
	api.delete(`/notes/notes/${enc(id)}/attachments/${enc(att)}`);
/** The address of an attachment (pictures inline, the rest as a download). */
export function attachmentURL(note: string, att: string, download = false): string {
	return `/api/v1/notes/notes/${enc(note)}/attachments/${enc(att)}${download ? '?download=1' : ''}`;
}

export async function loadApp(): Promise<AppState> {
	const raw = (await api.get<unknown>('/notes/app')) as Record<string, unknown> | null;
	if (!raw || typeof raw !== 'object') throw bad();
	return {
		enabled: raw.enabled === true,
		volume: str(raw.volume) || undefined,
		available: raw.available === true,
		target: str(raw.target) || undefined,
	};
}
export const installApp = () => api.post('/notes/app');
export const removeApp = () => api.delete('/notes/app');

/** The depth of a folder (0 at the top) in the list it stands in. */
export function depthOf(folders: Folder[], id: string): number {
	let d = 0;
	let f = folders.find((x) => x.id === id);
	while (f?.parent && d < 10) {
		d++;
		const parent = f.parent;
		f = folders.find((x) => x.id === parent);
	}
	return d;
}

/** The folders in tree order: each followed by the ones inside it. */
export function treeOrder(folders: Folder[]): Folder[] {
	const out: Folder[] = [];
	const ids = new Set(folders.map((f) => f.id));
	const walk = (parent: string | undefined) => {
		const kids = folders
			.filter((f) => (f.parent && ids.has(f.parent) ? f.parent : undefined) === parent)
			.sort((a, b) => a.name.localeCompare(b.name));
		for (const k of kids) {
			out.push(k);
			walk(k.id);
		}
	};
	walk(undefined);
	return out;
}

/** The folder and every folder below it. */
export function belowOf(folders: Folder[], id: string): Set<string> {
	const out = new Set([id]);
	let grew = true;
	while (grew) {
		grew = false;
		for (const f of folders)
			if (f.parent && out.has(f.parent) && !out.has(f.id)) {
				out.add(f.id);
				grew = true;
			}
	}
	return out;
}

/** Ticks or unticks the checkbox of a checklist line ("- [ ]" ↔ "- [x]"). */
export function toggleLine(text: string, line: number): string {
	const lines = text.split('\n');
	const l = lines[line];
	if (l === undefined) return text;
	const m = /^(\s*(?:>\s*)*(?:[-*+]|\d+[.)])\s+)\[( |x|X)\]/.exec(l);
	if (!m) return text;
	lines[line] = m[1] + (m[2] === ' ' ? '[x]' : '[ ]') + l.slice(m[0].length);
	return lines.join('\n');
}
