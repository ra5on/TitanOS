// A small NAS for the tests of Notizen: notes with attachments in memory,
// every request written down, an answer held back or refused on demand.
import { vi } from 'vitest';
import { reply } from './fetch.ts';

type Stored = {
	id: string;
	title: string;
	text: string;
	rev: number;
	locked?: boolean;
	attachments: Record<string, unknown>[];
};
export type Asked = { method: string; path: string; body: unknown };

export function notesNas(first: { id: string; text: string; locked?: string }[]) {
	const notes = new Map<string, Stored>();
	for (const n of first)
		notes.set(n.id, {
			id: n.id,
			title: n.locked ?? n.text.split('\n')[0],
			text: n.text,
			rev: 1,
			locked: !!n.locked,
			attachments: [],
		});
	const asked: Asked[] = [];
	const holds: { match: RegExp; gate: Promise<void> }[] = [];
	const refusals: { match: RegExp; status: number; code: string }[] = [];
	const losses: RegExp[] = [];
	const extra: Record<string, unknown> = {};
	let files = 0;
	const view = (n: Stored, full = false) => ({
		id: n.id,
		title: n.title,
		created: '2026-12-01T10:00:00Z',
		updated: '2026-12-01T10:00:00Z',
		rev: n.rev,
		size: n.text.length,
		attachments: n.attachments.map((a) => ({ ...a })),
		locked: n.locked,
		...(full ? { text: n.text } : {}),
	});
	function answer(method: string, u: URL, path: string, body: unknown): Response {
		const line = `${method} ${path}`;
		const no = refusals.find((r) => r.match.test(line));
		if (no) return reply(no.status, { error: { code: no.code, message: no.code } });
		if (line in extra) return reply(200, extra[line]);
		if (path === '/notes')
			return reply(200, { folders: [], notes: [...notes.values()].map((n) => view(n)) });
		if (path === '/notes/shortcuts') return reply(200, { entries: [] });
		const m = /^\/notes\/notes\/([^/]+)(\/.*)?$/.exec(path);
		const n = m && notes.get(m[1]);
		if (!n) return reply(404, { error: { code: 'not_found', message: path } });
		if (m[2] === '/backlinks') return reply(200, { notes: [] });
		if (m[2] === '/attachments' && method === 'POST') {
			const a = {
				id: String(++files).padStart(16, '0'),
				name: u.searchParams.get('name'),
				type: 'text/plain',
				size: 3,
				created: '2026-12-01T10:00:00Z',
				encrypted: u.searchParams.get('encrypted') === '1',
			};
			n.attachments.push(a);
			return reply(200, a);
		}
		if (!m[2] && method === 'PUT') {
			const c = body as {
				text?: string;
				rev?: number;
				lock?: boolean;
				unlock?: boolean;
				title?: string;
			};
			if (c.rev !== n.rev) return reply(409, { error: { code: 'notes_conflict', message: '' } });
			const text = c.text ?? n.text;
			// As titand: plain text into a locked note is refused.
			if (n.locked && !c.unlock && !text.startsWith('titanos-locked-note:'))
				return reply(409, { error: { code: 'notes_locked', message: '' } });
			n.text = text;
			n.title = c.title ?? n.text.split('\n')[0];
			if (c.lock) n.locked = true;
			if (c.unlock) n.locked = false;
			n.rev++;
			return reply(200, view(n));
		}
		return reply(200, view(n, true));
	}
	vi.stubGlobal(
		'fetch',
		vi.fn(async (url: string, init?: RequestInit) => {
			const u = new URL(url, 'http://nas.test');
			const path = u.pathname.replace('/api/v1', '');
			const method = init?.method ?? 'GET';
			const body = typeof init?.body === 'string' ? JSON.parse(init.body) : init?.body;
			asked.push({ method, path: path + u.search, body });
			const held = holds.find((h) => h.match.test(`${method} ${path}`));
			if (held) await held.gate;
			const given = answer(method, u, path, body);
			// Done on the NAS, but the browser never hears of it.
			if (losses.some((l) => l.test(`${method} ${path}`))) return reply(502, null);
			return given;
		}),
	);
	return {
		notes,
		asked,
		/** What was sent with a method, by path. */
		sent: (method: string) => asked.filter((a) => a.method === method),
		/** Answers matching "METHOD /path" wait until the function returned is called. */
		hold(match: RegExp) {
			let open = () => {};
			const entry = { match, gate: new Promise<void>((done) => (open = done)) };
			holds.push(entry);
			return () => {
				holds.splice(holds.indexOf(entry), 1);
				open();
			};
		},
		/** Refuses requests matching "METHOD /path" until the function returned is called. */
		refuse(match: RegExp, status: number, code: string) {
			const entry = { match, status, code };
			refusals.push(entry);
			return () => void refusals.splice(refusals.indexOf(entry), 1);
		},
		/** Does what matching requests ask, but loses the answer, until the function returned is called. */
		lose(match: RegExp) {
			losses.push(match);
			return () => void losses.splice(losses.indexOf(match), 1);
		},
		/** A fixed answer for "METHOD /path". */
		give(line: string, body: unknown) {
			extra[line] = body;
		},
	};
}
