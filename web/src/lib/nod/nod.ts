// 1.98: shared bits of the Nod pages (rights, channel).
import { tOr } from '../i18n/index.svelte.ts';
import { areaLabel } from '../kyce-app/kyce-app.ts';

export type Choice = 'auto' | 'ask' | 'never';
export type Level = 'never' | 'read' | 'write';
/**
 * One kind of action of an area: what applies now (choice), the
 * administrator's ceiling (max, 2.02) and the person's own choice (pick),
 * kept while the ceiling or "Lesen: Nie" hide it.
 */
export type NodAction = { id: string; choice?: Choice; max?: Choice; pick?: Choice };
export type NodArea = {
	id: string;
	admin?: boolean;
	write?: boolean;
	ceiling?: Level;
	actions?: NodAction[];
	off?: string[];
};
export type Channel = {
	current: string;
	pinned: string;
	available?: string;
	checked?: string;
	error?: string;
	auto: boolean;
};

/** The name of an area of Nod's rights. */
export function nodAreaLabel(id: string): string {
	return tOr('nod198.area.' + id, areaLabel(id));
}

/** The name of a kind of action. */
export function nodActionLabel(id: string): string {
	return tOr('kyceapp.action.' + id, id);
}

/** Areas as the NAS sent them, without broken entries. */
export function nodAreas(v: { areas?: unknown } | null | undefined): NodArea[] {
	return (Array.isArray(v?.areas) ? (v.areas as NodArea[]) : []).filter(
		(a) => !!a && typeof a.id === 'string',
	);
}

const ORDER: Record<Choice, number> = { never: 0, ask: 1, auto: 2 };
const isChoice = (c: unknown): c is Choice => c === 'never' || c === 'ask' || c === 'auto';

/** The lower of two levels (never < ask < auto). */
export function lower(a: Choice, b: Choice): Choice {
	return ORDER[a] <= ORDER[b] ? a : b;
}

/** The administrator's ceiling of an action; from the area's ceiling when an older NAS sends none. */
export function actionMax(a: NodArea, act: NodAction): Choice {
	if (isChoice(act.max)) return act.max;
	const ceiling = a.ceiling ?? 'never';
	if (ceiling === 'never' || (act.id !== 'read' && ceiling !== 'write')) return 'never';
	return (a.off ?? []).includes(act.id) ? 'never' : 'auto';
}

/** The person's own choice of an action (missing: reading auto, the rest ask). */
export function actionPick(act: NodAction): Choice {
	if (isChoice(act.pick)) return act.pick;
	if (isChoice(act.choice)) return act.choice;
	return act.id === 'read' ? 'auto' : 'ask';
}

/** The key of an action in the maps the NAS takes ("mail:send"). */
export const actionKey = (a: NodArea, act: NodAction) => a.id + ':' + act.id;
