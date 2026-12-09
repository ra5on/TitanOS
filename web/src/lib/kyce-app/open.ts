// Opening Kyce with what the person is looking at (docs/KYCE.md): the
// page /kyce?ctx=<base64url JSON>. The context names things only (ids, a label to
// show); Kyce reads them itself through titand with the person's rights.
// The window of Kyce shows them above the question field and sends them
// with the first question (lib/kyce/logic.ts questionWithContext).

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

/** The query for a context ("/" without one): "/?ctx=…". */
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

/** The address of Kyce's window for a context; `send`: its text goes out at once. */
export function kyceHrefFor(ctx?: KyceContext, send = false): string {
	const query = kycePath(ctx).slice(1);
	if (!query) return '/kyce?new=1';
	return '/kyce' + query + (send && ctx?.text ? '&send=1' : '');
}

/**
 * Opens the built-in Kyce with the context. The window itself says when
 * Kyce cannot answer now (stopped, no model) and how to change that.
 */
export async function openKyce(ctx?: KyceContext, send = false): Promise<void> {
	// Loaded here: open-program needs the SvelteKit runtime (kycePath is
	// tested without it).
	const { openInProgram } = await import('#lib/open-program.ts');
	openInProgram(kyceHrefFor(ctx, send));
}
