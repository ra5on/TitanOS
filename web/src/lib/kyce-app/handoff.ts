import { openKyce, type KyceContext } from './open.ts';
import type { Handoff } from './sources.ts';

/**
 * The handoffs of Files, Office and the bell open Kyce's window with what
 * was selected (docs/KYCE.md); a prompt of the handoff stands in the
 * question field, ready to send.
 */
export async function openKyceWith(input: Handoff): Promise<void> {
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
	await openKyce({ from, items, ...(input.prompt ? { text: input.prompt } : {}) });
}
