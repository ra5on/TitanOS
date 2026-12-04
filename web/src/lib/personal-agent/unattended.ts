// 1.83 (AP E-a): "Selbstständige Läufe" – the levels of runs without the
// person per risk class, as titand reads them (personalUnattendedOf in
// backend/internal/api/personal_unattended.go). Keep both in step.
import { RISK_CLASSES, type Level, type RiskClass, type Unattended } from './api.ts';

/** Column "unbeaufsichtigt" of E.2. */
export const UNATTENDED_CLASSES: Record<RiskClass, Level> = {
	read: 'auto',
	own_low: 'auto',
	own_change: 'ask',
	critical: 'ask',
};
/** Column "nach Fremdinhalt" of E.2 (own_low only with the origin check). */
export const UNATTENDED_FOREIGN: Record<RiskClass, Level> = {
	read: 'auto',
	own_low: 'auto',
	own_change: 'ask',
	critical: 'ask',
};
export const APPROVAL_DAYS = { min: 1, max: 14, standard: 3 };
export const MAX_PENDING_RUN = { min: 1, max: 50, standard: 20 };
export const MAX_PENDING_ACCOUNT = { min: 1, max: 200, standard: 50 };

export type UnattendedView = {
	enabled: boolean;
	classes: Record<RiskClass, Level>;
	/** What applies after foreign content once the section is saved. */
	foreign: Record<RiskClass, Level>;
	approvalDays: number;
	maxPending: number;
	maxPendingAccount: number;
	resumeAuto: boolean;
	/** The account has the section; without it change.free still decides after foreign content. */
	saved: boolean;
};

const valid = (l: unknown): l is Level => l === 'auto' || l === 'ask' || l === 'never';
const within = (n: unknown, r: { min: number; max: number; standard: number }) =>
	typeof n === 'number' && Number.isInteger(n) && n >= r.min && n <= r.max ? n : r.standard;

/** The section with every default filled in; an invalid level counts as "ask". */
export function resolveUnattended(u?: Unattended | null): UnattendedView {
	const classes = { ...UNATTENDED_CLASSES };
	const foreign = { ...UNATTENDED_FOREIGN };
	for (const c of RISK_CLASSES) {
		if (u?.classes && c in u.classes) classes[c] = valid(u.classes[c]) ? u.classes[c]! : 'ask';
		if (u?.foreign && c in u.foreign) foreign[c] = valid(u.foreign[c]) ? u.foreign[c]! : 'ask';
	}
	return {
		enabled: u?.enabled ?? true,
		classes,
		foreign,
		approvalDays: within(u?.approvalDays, APPROVAL_DAYS),
		maxPending: within(u?.maxPending, MAX_PENDING_RUN),
		maxPendingAccount: within(u?.maxPendingAccount, MAX_PENDING_ACCOUNT),
		resumeAuto: u?.resumeAuto ?? true,
		// 1.83 (AP J): quiet hours alone (Einstellungen › Mitteilungen) are no
		// saved section; the rules of before still apply.
		saved: !!u && Object.keys(u).some((k) => k !== 'quietHours'),
	};
}

/** The section as the page saves it: all four classes, both columns. */
export function unattendedPatch(
	v: UnattendedView,
	quietHours?: Unattended['quietHours'],
): Unattended {
	return {
		enabled: v.enabled,
		classes: { ...v.classes },
		foreign: { ...v.foreign },
		approvalDays: v.approvalDays,
		maxPending: v.maxPending,
		maxPendingAccount: v.maxPendingAccount,
		resumeAuto: v.resumeAuto,
		...(quietHours ? { quietHours } : {}),
	};
}
