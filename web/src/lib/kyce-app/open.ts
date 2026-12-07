// Opening Kyce with what the person is looking at (docs/KYCE-APP.md
// "Von TitanOS zur Instanz"): the instance's own page after the app gate,
// /?ctx=<base64url JSON>. The context names things only (ids, a label to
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

/** The account's own instance, or null without one. */
export async function myKyce(): Promise<Instance | null> {
	try {
		const v = await api.get<{ instance?: Instance & { app?: string } }>('/kyce-app/mine/instance');
		return v.instance ?? null;
	} catch {
		return null;
	}
}

/** Opens Kyce in a tab of its own; false if the account has no running instance. */
export async function openKyce(ctx?: KyceContext): Promise<boolean> {
	// Opened at once (pop-up blockers), then pointed at the entry.
	const tab = window.open('about:blank', '_blank');
	const inst = await myKyce();
	if (!inst?.app || inst.state !== 'running') {
		tab?.close();
		return false;
	}
	try {
		const r = await api.post<{ url: string }>(
			`/apps/${encodeURIComponent(inst.app)}/window?next=${encodeURIComponent(kycePath(ctx))}`,
		);
		if (!tab || !r?.url?.startsWith('https://')) {
			tab?.close();
			return false;
		}
		tab.opener = null;
		tab.location.href = r.url;
		return true;
	} catch {
		tab?.close();
		return false;
	}
}
