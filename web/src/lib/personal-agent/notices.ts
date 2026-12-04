// 1.83 (AP J, owner 03.12.2026: "Push darf nicht unterdrückt werden, wenn
// der Agent-Tab offen ist, plus Glocke"): besides the push, the open Agent
// window shows reminders, alarms, approvals and failures as a banner that
// stays until the person acknowledges it. titand keeps the messages of
// the last day in RAM (GET /state, notices); which ones this browser has
// acknowledged stays here, on this device only.
import type { Delivery } from './api.ts';

export const NOTICE_KINDS = ['reminder', 'alarm', 'approval', 'failure'] as const;
const KEY = 'titanos.agent.noticesSeen';
const KEEP = 100;

/** The ids this browser acknowledged (empty in a private window). */
export function readAcknowledged(): string[] {
	try {
		const v = JSON.parse(localStorage.getItem(KEY) ?? '[]');
		return Array.isArray(v) ? v.filter((x) => typeof x === 'string').slice(-KEEP) : [];
	} catch {
		return [];
	}
}

/** Keeps the acknowledged ids (the newest hundred). */
export function saveAcknowledged(ids: string[]): void {
	try {
		localStorage.setItem(KEY, JSON.stringify(ids.slice(-KEEP)));
	} catch {
		/* not kept: the banner comes back after a reload */
	}
}

/** The banners still to show, newest first. */
export function pendingNotices(list: Delivery[] | undefined, acknowledged: string[]): Delivery[] {
	const seen = new Set(acknowledged);
	return (list ?? []).filter(
		(n) => (NOTICE_KINDS as readonly string[]).includes(n.kind) && !seen.has(n.id),
	);
}
