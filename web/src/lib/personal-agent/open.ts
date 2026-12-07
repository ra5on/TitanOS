import { api } from '../api.ts';
import { openInProgram } from '../agent/open.ts';
import { openKyce, type KyceContext } from '../kyce-app/open.ts';
import { base, type Handoff, type Job } from './api.ts';

/**
 * 1.92: the handoffs of Files, Office, the widget and the bell open the
 * account's own Kyce with what was selected (docs/KYCE-APP.md); without a
 * running instance Settings › Kyce, where it is started.
 */
export async function openPersonalAgent(input: Handoff): Promise<void> {
	const kinds = new Set(input.sources.map((s) => s.kind));
	const from: KyceContext['from'] = kinds.has('office.region')
		? 'office'
		: kinds.has('file') || kinds.has('folder')
			? 'files'
			: input.tool === 'backup.status'
				? 'bell'
				: 'files';
	const items = input.sources.map((s) => ({
		kind: s.kind,
		id: s.id,
		label: s.label,
		// Files name their path in the id; Kyce reads it with root and path.
		ref: s.kind === 'file' || s.kind === 'folder' ? { ...s.ref, path: s.id } : s.ref,
	}));
	if (!(await openKyce({ from, items, ...(input.prompt ? { text: input.prompt } : {}) }))) {
		openInProgram('/settings/kyce');
	}
}
export function consumeSelection(id: string) {
	return api.post<Handoff>(base + '/contexts/' + encodeURIComponent(id) + '/consume', {});
}
export function nativeDraftLink(job: Job): string {
	if (job.status !== 'done') return '';
	const draft = (job.result?.data as { draft?: { app?: string } } | null)?.draft;
	const pages: Record<string, string> = {
		mail: '/mail/compose',
		calendar: '/calendar/event',
		contacts: '/contacts',
		tasks: '/calendar',
	};
	const path = draft?.app && Object.hasOwn(pages, draft.app) ? pages[draft.app] : '';
	return path ? path + '?personalDraft=' + encodeURIComponent(job.id) : '';
}
export function resultLink(job: Job): string {
	if (job.status !== 'done') return '';
	const draft = nativeDraftLink(job);
	if (draft) return draft;
	const href = job.result?.link;
	if (!href || !href.startsWith('/') || /[\\\u0000-\u001f]/.test(href)) return '';
	try {
		const url = new URL(href, location.origin);
		return url.origin === location.origin &&
			/^\/(?:files|mail|contacts|calendar|webapps|backups|settings\/backups)(?:\/|$)/.test(
				url.pathname,
			)
			? url.pathname + url.search + url.hash
			: '';
	} catch {
		return '';
	}
}
