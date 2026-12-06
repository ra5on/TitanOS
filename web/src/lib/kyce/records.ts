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
export function threads(state: State, mirrors: Turn[], query: string, offset: number) {
	const unique = new Map<
		string,
		{ thread: string; title: string; owner: string; match: boolean }
	>();
	for (const t of conversation(state, mirrors)) {
		const title = state.chats.find((c) => c.id === t.thread)?.title || t.question.slice(0, 100);
		const row = unique.get(t.thread) ?? { thread: t.thread, title, owner: 'nas', match: false };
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
