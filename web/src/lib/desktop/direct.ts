// PLAN 75-14: apps that bring their own desktop stream (noVNC, Selkies,
// KasmVNC) open directly in their window, under their own HTTPS name; the
// remote view (Chromium on the NAS) is the fallback and can be chosen per
// app. The choice is kept in this browser, like the remote view's own.

const key = 'titanos.direct';

/** The app streams its desktop itself (GET /apps/mine `stream`); 1.69: an
 * account's Nod (PLAN §149) opens directly under its own name too. */
export function hasOwnStream(stream: string | undefined): boolean {
	return stream === 'novnc' || stream === 'selkies' || stream === 'kasmvnc' || stream === 'nod';
}

function read(): Record<string, 'direct' | 'remote'> {
	try {
		const raw = JSON.parse(localStorage.getItem(key) ?? '{}');
		return raw && typeof raw === 'object' ? raw : {};
	} catch {
		return {};
	}
}

/** Direct is the standard; "remote" when the account chose the remote view. */
export function directChosen(app: string): boolean {
	return read()[app] !== 'remote';
}

export function chooseDirect(app: string, direct: boolean) {
	try {
		const all = read();
		if (direct) delete all[app];
		else all[app] = 'remote';
		localStorage.setItem(key, JSON.stringify(all));
	} catch {
		// No storage (private window): the choice holds until the reload.
	}
}

/** How long the enter page may take to say it arrived. */
export const DIRECT_WAIT_MS = 8000;

/** The enter page's message (backend/internal/appproxy/direct.go). */
export function isDirectHello(data: unknown): boolean {
	return (
		!!data && typeof data === 'object' && (data as { type?: unknown }).type === 'titanos-direct'
	);
}

/**
 * 1.80: what the enter page says. `ok: false` – the name was reached, but the
 * app does not answer yet (Nod while it starts): the window waits and asks
 * again instead of taking the remote view. NAS before 1.80 only send ok.
 */
export function directAnswer(data: unknown): 'ok' | 'waiting' | null {
	if (!isDirectHello(data)) return null;
	return (data as { ok?: unknown }).ok === false ? 'waiting' : 'ok';
}

/** How often a direct window asks again while the app does not answer. */
export const DIRECT_RETRY_MS = 5000;

/** An account's Nod (backend: nod.App, "nod-" and ten hex digits). */
export function isNodApp(app: string): boolean {
	return /^nod-[0-9a-f]{10}$/.test(app);
}

/** What GET /apps/mine says of one app (sources.svelte.ts MineApp). */
type Listed = { app: string; stream?: string; state?: string; running?: boolean };

/**
 * 1.80: the window of a Nod closes when the Nod is no longer listed (switched
 * off, the account locked, failed). Only a list that loaded counts: `null`
 * (the request failed) never closes a window.
 */
export function nodGone(app: string, mine: Listed[] | null, seenAsNod: boolean): boolean {
	if (!mine || !(seenAsNod || isNodApp(app))) return false;
	return !mine.some((m) => m.app === app);
}

/** 1.80: what a listed app that is not running is doing ("" when it runs or is just off). */
export function comingUp(entry: Listed | undefined): '' | 'starting' | 'updating' | 'installing' {
	const state = entry?.state;
	return state === 'starting' || state === 'updating' || state === 'installing' ? state : '';
}

/** 1.80: a listed Nod that does not run and will not by itself soon. */
export function stuck(entry: Listed | undefined): '' | 'failed' | 'locked' | 'stopped' {
	const state = entry?.state;
	return state === 'failed' || state === 'locked' || state === 'stopped' ? state : '';
}
