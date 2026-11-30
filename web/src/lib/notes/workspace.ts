import { api } from '#lib/api.ts';
import { getNote, type Note } from './api.ts';
import { openTasksIn } from './markdown.ts';

export type Shortcut =
	| { kind: 'bookmark'; note: string; target?: string }
	| { kind: 'location'; note: string; folder: string }
	| { kind: 'filter'; query: string };
type Workspace = { entries: Shortcut[] };
export type OpenTask = { note: Note; line: number; title: string; raw: string };
export type QuickView = 'tasks' | 'marks' | 'recent' | 'filters' | 'location';

export async function loadShortcuts(): Promise<Shortcut[]> {
	const data = await api.get<{ notesworkspace?: Workspace | null }>('/preferences');
	return data.notesworkspace?.entries ?? [];
}
export async function updateShortcut(entry: Shortcut, remove = false): Promise<Shortcut[]> {
	return (await api.put<Workspace>('/preferences/notesworkspace', { entry, remove })).entries;
}

/** Load full text only while the account-wide task list is open. Markdown-it supplies
 * the same task ranges as the note itself, including nested lists and fenced code. */
export async function loadOpenTasks(
	notes: Note[],
	signal: AbortSignal,
	receive: (rows: OpenTask[]) => void,
) {
	const visible = notes.filter((n) => !n.locked && !n.trashed);
	for (let i = 0; i < visible.length && !signal.aborted; i += 5) {
		const groups = await Promise.all(
			visible.slice(i, i + 5).map(async (meta) => {
				const n = await getNote(meta.id, signal);
				if (n.locked || n.trashed) return [];
				const text = n.text ?? '';
				return openTasksIn(text).map((row) => ({
					...row,
					note: { ...meta, rev: n.rev, readOnly: n.readOnly },
				}));
			}),
		);
		if (!signal.aborted) receive(groups.flat());
	}
}

export function matchesFilter(note: Note, query: string): boolean {
	const hay = [note.title, note.excerpt, ...(note.tags ?? [])]
		.filter(Boolean)
		.join(' ')
		.toLocaleLowerCase();
	return query
		.trim()
		.toLocaleLowerCase()
		.split(/\s+/)
		.every((term) => {
			if (term === 'is:pinned') return note.pinned;
			if (term === 'has:files') return !!note.attachments?.length;
			if (term === 'has:pdf')
				return note.attachments?.some(
					(a) => a.type === 'application/pdf' || a.name.toLowerCase().endsWith('.pdf'),
				);
			if (term[0] === '#')
				return note.tags?.some((tag) => tag.toLocaleLowerCase() === term.slice(1));
			return hay.includes(term);
		});
}
