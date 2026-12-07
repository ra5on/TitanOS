import { openInProgram } from '#lib/open-program.ts';
import { openKyce, type KyceContext } from './open.ts';
import type { Handoff } from './sources.ts';

/**
 * 1.92: the handoffs of Files, Office and the bell open the account's own
 * Kyce with what was selected (docs/KYCE-APP.md); without a running
 * instance Settings › Kyce, where it is started.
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
	if (!(await openKyce({ from, items, ...(input.prompt ? { text: input.prompt } : {}) }))) {
		openInProgram('/settings/kyce');
	}
}
