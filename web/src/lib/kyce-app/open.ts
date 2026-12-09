// Opening Kyce with what the person is looking at (docs/KYCE.md): the
// page /kyce?ctx=<base64url JSON>. The context names things only (ids, a label to
// show); Kyce reads them itself through titand with the person's rights.
import { api } from '#lib/api.ts';
import type { Instance } from './kyce-app.ts';

export type KyceItem = { kind: string; id: string; label?: string; ref?: Record<string, string> };
export type KyceContext = {
	from: 'mail' | 'calendar' | 'contacts' | 'notes' | 'files' | 'office' | 'bell';
	items: KyceItem[];
	text?: string;
};

const MAX_ITEMS = 20;

function base64url(text: string): string {
	const bytes = new TextEncoder().encode(text);
	let bin = '';
	for (const b of bytes) bin += String.fromCharCode(b);
	return btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

/** The page of the instance for a context ("/" without one). */
export function kycePath(ctx?: KyceContext): string {
	if (!ctx || (ctx.items.length === 0 && !ctx.text)) return '/';
	const body = {
		v: 1,
		from: ctx.from,
		items: ctx.items.slice(0, MAX_ITEMS),
		...(ctx.text ? { text: ctx.text } : {}),
	};
	return '/?ctx=' + base64url(JSON.stringify(body));
}

/**
 * Since 1.94 there is no instance per account any more (Kyce is built
 * into titand, docs/KYCE.md); kept for the side panel until it shows the
 * built-in Kyce.
 */
export async function myKyce(): Promise<Instance | null> {
	return null;
}

/** Opens the built-in Kyce with the context; false if Kyce is not ready for the account. */
export async function openKyce(ctx?: KyceContext): Promise<boolean> {
	try {
		const v = await api.get<{ ready?: boolean }>('/kyce/state');
		if (!v.ready) return false;
	} catch {
		return false;
	}
	// Loaded here: open-program needs the SvelteKit runtime (kycePath is
	// tested without it).
	const { openInProgram } = await import('#lib/open-program.ts');
	openInProgram('/kyce' + kycePath(ctx).slice(1));
	return true;
}
