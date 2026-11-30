// 1.49 (PLAN 133, docs/KALENDER.md "Teilen zwischen Konten"): sharing a
// calendar, a reminder list or the address book with other accounts of
// this TitanOS – each with "Ansehen" (read) or "Ansehen und bearbeiten"
// (read and write the entries). The entries stay once, in the owner's
// collection; the routes sit next to the collection:
// /calendar/calendars/{id}/shares, /calendar/tasklists/{id}/shares,
// /contacts/books/{id}/shares, and /calendar/share-accounts (names only).
import { api, ApiError } from '../api.ts';

// 1.56: and a note or a folder of Notizen (/notes/notes|folders/{id}/shares).
export type ShareKind = 'calendar' | 'tasks' | 'contacts' | 'notes-note' | 'notes-folder';
/** The right of one account: not shared, view, view and edit. */
export type ShareRight = 'none' | 'read' | 'write';
export type Grant = { account: string; write: boolean };

const enc = encodeURIComponent;
const bad = () => new ApiError(0, 'invalid_response', 'unexpected answer');

export function sharesPath(kind: ShareKind, id: string): string {
	if (kind === 'tasks') return `/calendar/tasklists/${enc(id)}/shares`;
	if (kind === 'contacts') return `/contacts/books/${enc(id)}/shares`;
	if (kind === 'notes-note') return `/notes/notes/${enc(id)}/shares`;
	if (kind === 'notes-folder') return `/notes/folders/${enc(id)}/shares`;
	return `/calendar/calendars/${enc(id)}/shares`;
}

function sanitizeGrants(raw: unknown): Grant[] | null {
	const list = (raw as { shares?: unknown } | null)?.shares;
	if (!Array.isArray(list)) return null;
	return list
		.filter((g): g is Record<string, unknown> => !!g && typeof g === 'object')
		.filter((g) => typeof g.account === 'string' && g.account !== '')
		.map((g) => ({ account: g.account as string, write: g.write === true }));
}

/** The other accounts of this TitanOS (the account asking is not in it). */
export async function loadShareAccounts(kind?: ShareKind): Promise<string[]> {
	const raw = await api.get<unknown>(
		kind?.startsWith('notes-') ? '/notes/share-accounts' : '/calendar/share-accounts',
	);
	if (!Array.isArray(raw)) throw bad();
	return raw
		.map((a) => (a && typeof a === 'object' ? (a as { name?: unknown }).name : ''))
		.filter((n): n is string => typeof n === 'string' && n !== '');
}

/** The grants of an own collection. */
export async function loadGrants(kind: ShareKind, id: string): Promise<Grant[]> {
	const g = sanitizeGrants(await api.get<unknown>(sharesPath(kind, id)));
	if (!g) throw bad();
	return g;
}

/** Replaces the grants (an empty list ends sharing). */
export async function saveGrants(kind: ShareKind, id: string, grants: Grant[]): Promise<Grant[]> {
	const g = sanitizeGrants(await api.put<unknown>(sharesPath(kind, id), { shares: grants }));
	if (!g) throw bad();
	return g;
}

/**
 * The owner ends sharing with everyone; for a collection shared with the
 * account it leaves it (it goes from the own view, nothing is deleted).
 */
export function endShares(kind: ShareKind, id: string): Promise<unknown> {
	return api.delete<unknown>(sharesPath(kind, id));
}

/** The rights of the rows as grants (accounts without a right left out). */
export function grantsOf(rights: Record<string, ShareRight>): Grant[] {
	return Object.entries(rights)
		.filter(([, r]) => r !== 'none')
		.map(([account, r]) => ({ account, write: r === 'write' }))
		.sort((a, b) => a.account.localeCompare(b.account));
}

/** The rights of the rows of grants (every account, `none` where not shared). */
export function rightsOf(accounts: string[], grants: Grant[]): Record<string, ShareRight> {
	const out: Record<string, ShareRight> = {};
	for (const a of accounts) out[a] = 'none';
	for (const g of grants) out[g.account] = g.write ? 'write' : 'read';
	return out;
}
