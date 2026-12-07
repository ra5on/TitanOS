// What Mail, Calendar, Contacts, Files and Office hand to Kyce: references
// (kind, id, a label to show, the fields that find it again), never the
// content. Kyce reads the content itself through titand with the person's
// rights (docs/KYCE-APP.md).
import type { Message } from '#lib/tmail/types.ts';

export type Source = { kind: string; id: string; label?: string; ref?: Record<string, string> };
export type Handoff = { sources: Source[]; tool?: string; prompt?: string };

export function mailSelection(account: string, folder: string, m: Message): Source[] {
	const ref = { account, folder, uid: String(m.uid), messageId: m.messageId || '', date: m.date };
	const id = [account, folder, m.uid].map(encodeURIComponent).join('/');
	return [
		{ kind: 'mail', id, label: m.subject, ref },
		...m.attachments
			.filter((p) => p.type.toLowerCase() === 'application/pdf' && !p.inline)
			.map((p) => ({
				kind: 'mail.pdf',
				id: id + '/' + p.part,
				label: p.name,
				ref: { ...ref, part: p.part },
			})),
	];
}
export function pimSelection(
	kind: 'calendar' | 'contacts' | 'reminders',
	collection: string,
	object: string,
	label: string,
	extra: Record<string, string> = {},
): Source[] {
	return [
		{
			kind,
			id: encodeURIComponent(collection) + '/' + encodeURIComponent(object),
			label,
			ref: { collection, object, ...extra },
		},
	];
}
/** A folder UID is scoped to its mailbox and folder. Source display names do not identify it. */
export function samePIMSource(a: Source | undefined, b: Source | undefined): boolean {
	if (!a || !b) return false;
	const fields = [
		'account',
		'folder',
		'uid',
		'messageId',
		'date',
		'collection',
		'object',
		'occurrence',
	];
	return a.kind === b.kind && a.id === b.id && fields.every((k) => a.ref?.[k] === b.ref?.[k]);
}
