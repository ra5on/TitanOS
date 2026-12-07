import type { Job, State } from '../personal-agent/api.ts';
import { jobOutput } from '../personal-agent/sources.ts';
export type Args = Record<string, unknown>;
export type Phone = { id: string; name: string; online: boolean };
export type Call = {
	hold?: boolean;
	id: string;
	method: string;
	args: Args;
	created: number;
	claimed: boolean;
	expires: number;
};
export type Reply = { id: string; value: unknown; error?: string; command?: Call };
export type Peer = {
	grant: string;
	updated: string;
	state: { prefs: Args; agents: { id: string; shape: number; color: string; name: string }[] };
	caps: { write: boolean; rules: boolean; notificationAccess: boolean };
	knowledge?: string[];
	pending: Call[];
	receipts: Reply[];
};
export type Turn = {
	id: string;
	question: string;
	answer: string;
	thread: string;
	time: number;
	device?: string;
	title?: string;
	kind?: string;
};
export function fromJob(j: Job) {
	const out = jobOutput(j);
	return {
		id: j.id,
		owner: 'nas',
		thread: j.request.chatId ?? '',
		run: j.updated,
		time: Date.parse(j.created),
		end: Date.parse(j.updated),
		status:
			(
				{ planned: 'queued', paused: 'waiting', failed: 'error', canceled: 'cancelled' } as Record<
					string,
					string
				>
			)[j.status] ?? j.status,
		kind: 'chat',
		question: j.request.prompt || j.request.tool,
		answer: out?.text || out?.title || j.error || '',
		label: out?.title || j.request.tool,
		progress: j.error || j.activity?.detail || j.activity?.tool || out?.title || j.phase,
		scene: j.status === 'waiting' ? 6 : 2,
		sources: [],
		// TitanOS runs its jobs side by side: one waiting never blocks the input.
		parallel: true,
		// 1.89: a change waiting for approval is a card in the chat with the
		// same "Einmal erlauben" / "Ablehnen" as on the phone.
		...(j.status === 'waiting'
			? {
					label: j.preview?.title || out?.title || j.request.tool,
					pending: {
						tool: j.request.tool,
						args: {
							...(j.preview?.title ? { Aktion: j.preview.title } : {}),
							...(j.preview?.text ? { Vorschau: j.preview.text } : {}),
						},
					},
				}
			: {}),
	};
}
export function conversation(state: State, mirrors: Turn[]) {
	const jobs = state.jobs.filter((j) => j.request.chatId).map(fromJob);
	const shared = mirrors.map((t) => ({
		...t,
		kind: 'chat',
		mirror: true,
		owner: 'nas',
		usedModel: 'Kyce · Android',
		status: 'done',
	}));
	return [...jobs, ...shared].sort((a, b) => b.time - a.time || b.id.localeCompare(a.id));
}
export function threads(
	state: State,
	mirrors: Turn[],
	query: string,
	offset: number,
	names: Record<string, string> = {},
) {
	const unique = new Map<
		string,
		{ thread: string; title: string; owner: string; match: boolean; time: number; device: string }
	>();
	for (const t of conversation(state, mirrors)) {
		const title =
			state.chats.find((c) => c.id === t.thread)?.title ||
			('title' in t && t.title ? String(t.title) : '') ||
			t.question.slice(0, 100);
		// 1.89: the newest time and where the conversation ran, so two chats
		// of the same title stay apart in the list.
		// A phone's id becomes its name; a phone no longer paired is "Handy".
		const id = 'device' in t && t.device ? String(t.device) : 'TitanOS';
		const device = id === 'TitanOS' ? id : names[id] || 'Handy';
		const row = unique.get(t.thread) ?? {
			thread: t.thread,
			title,
			owner: 'nas',
			match: false,
			time: t.time,
			device,
		};
		row.match ||= (title + ' ' + t.question + ' ' + t.answer)
			.toLowerCase()
			.includes(query.toLowerCase());
		unique.set(t.thread, row);
	}
	return [...unique.values()].filter((t) => t.match).slice(offset, offset + 60);
}
export function targetsPhone(q: string) {
	return /\b(?:auf|an|mit|über|vom|am|aufs|ans)\s+(?:(?:dem|mein(?:em)?|das|den)\s+)?(?:handy|android|telefon|smartphone)\b|\bwhatsapp\b|^\s*(?:android|handy)\s*:/i.test(
		q,
	);
}
export function phonePrompt(q: string) {
	return q
		.replace(/^\s*(?:android|handy)\s*:\s*/i, '')
		.replace(
			/\b(?:auf dem|auf meinem|am|über das|vom)\s+(?:handy|android|smartphone|telefon)\b\s*/i,
			'',
		)
		.trim();
}

/** A conversation of a phone (a messenger conversation included) continues there. */
export function phoneThread(mirrors: Turn[], thread: string) {
	if (!thread) return false;
	if (thread.startsWith('incoming-')) return true;
	return mirrors.some((t) => t.thread === thread && !!t.device && t.device !== 'TitanOS');
}
/**
 * Jobs for the phone shown in their conversation until its answer arrives:
 * waiting, taken over by the phone, or why it failed.
 */
export function pendingTurns(
	peer: Peer | undefined,
	mirrors: Turn[],
	online: boolean,
	tr: (de: string, en: string) => string,
) {
	if (!peer) return [];
	const row = (c: Call, status: string, progress: string, answer = '') => ({
		id: 'queued-' + c.id,
		owner: 'nas',
		thread: String(c.args.thread ?? ''),
		time: c.created || Date.now(),
		end: c.created || Date.now(),
		status,
		kind: 'chat',
		question: String(c.args.question ?? ''),
		answer,
		label: progress,
		progress,
		scene: 2,
		sources: [],
		mirror: true,
	});
	const out = [];
	for (const c of peer.pending ?? []) {
		if (c.method !== 'submit') continue;
		out.push(
			row(
				c,
				c.claimed ? 'running' : 'queued',
				c.claimed
					? tr('Das Handy arbeitet daran', 'The phone is working on it')
					: online
						? tr('Wird ans Handy übergeben', 'Handing over to the phone')
						: tr(
								'Wartet auf das Handy · wird übergeben, sobald es online ist',
								'Waiting for the phone · handed over once it is online',
							),
			),
		);
	}
	const recent = Date.now() - 10 * 60 * 1000;
	for (const r of peer.receipts ?? []) {
		const c = r.command;
		if (!c || c.method !== 'submit' || (c.created || 0) < recent) continue;
		if (r.error) {
			out.push(row(c, 'error', r.error, r.error));
			continue;
		}
		const answered = mirrors.some(
			(t) => t.thread === c.args.thread && t.time >= (c.created || 0) - 1000,
		);
		if (!answered)
			out.push(row(c, 'running', tr('Das Handy antwortet gleich', 'The phone answers shortly')));
	}
	return out;
}
