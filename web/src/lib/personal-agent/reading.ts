import type { Capability, Level } from './api.ts';
import { levels } from './api.ts';
import { preferredLevel } from './labels.ts';

// 1.45 (owner 29.11.2026, "Berechtigung einstellbar"): one choice for all
// reading of the Agent – mail, files, calendar, contacts, reminders, the
// NAS with its logs and container output, the manual and the web. It only
// writes the single rights below it; the server knows no rule of its own,
// and the administrator's limit (ceiling) still caps every one of them.
// "Internet auch nach gelesenen Daten" (web.free) keeps its own rule.

const reads = new Set([
	'mail.search',
	'files.read',
	'files.search',
	'calendar.search',
	'contacts.search',
	'reminders.search',
	// 1.56: Notizen.
	'notes.search',
	'docs.read',
	'web.search',
	'web.read',
	// 1.50: measuring from the NAS follows the same choice.
	'nas.network.ping',
	'nas.network.speedtest',
]);

export function isRead(c: Pick<Capability, 'id'>): boolean {
	return reads.has(c.id) || /^nas\.[a-z]+\.read$/.test(c.id);
}

/** The lower of two levels, as the server takes them (personal_policy.go). */
export function capped(want: Level, ceiling: Level): Level {
	return levels[Math.min(levels.indexOf(want), levels.indexOf(ceiling))] ?? 'never';
}

export function levelOf(c: Capability, rights: Record<string, Level>): Level {
	return rights[c.id] ?? preferredLevel(c);
}

export type ReadingState = {
	kind: 'auto' | 'ask' | 'mixed';
	counts: Record<Level, number>;
};

/**
 * Whether all reading runs without asking, with asking, or mixed. A right
 * the administrator caps below the choice counts as following it.
 */
export function readingState(caps: Capability[], rights: Record<string, Level>): ReadingState {
	const read = caps.filter(isRead);
	const counts: Record<Level, number> = { auto: 0, ask: 0, never: 0 };
	for (const c of read) counts[levelOf(c, rights)]++;
	const all = (want: Level) => read.every((c) => levelOf(c, rights) === capped(want, c.ceiling));
	return { kind: all('auto') ? 'auto' : all('ask') ? 'ask' : 'mixed', counts };
}

/** The rights the main choice writes: every read, capped by its limit. */
export function readingRights(
	caps: Capability[],
	rights: Record<string, Level>,
	choice: 'auto' | 'ask',
): Record<string, Level> {
	const next = { ...rights };
	for (const c of caps.filter(isRead)) next[c.id] = capped(choice, c.ceiling);
	return next;
}
