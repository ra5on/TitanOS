// 1.98: shared bits of the Nod pages (rights, channel).
import { tOr } from '../i18n/index.svelte.ts';
import { areaLabel } from '../kyce-app/kyce-app.ts';

export type Choice = 'auto' | 'ask' | 'never';
export type Level = 'never' | 'read' | 'write';
/**
 * One kind of action of an area: what applies now (choice). 2.02 NAS also
 * send the old ceiling (max) and the person's old choice (pick); since 2.03
 * the account has one set, edited in Benutzer › Konto › Nod.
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

const isChoice = (c: unknown): c is Choice => c === 'never' || c === 'ask' || c === 'auto';

/** What applies to an action now (2.03: the one set of the account). */
export function actionLevel(act: NodAction): Choice {
	if (isChoice(act.choice)) return act.choice;
	return act.id === 'read' ? 'auto' : 'ask';
}

/** The key of an action in the maps the NAS takes ("mail:send"). */
export const actionKey = (a: NodArea, act: NodAction) => a.id + ':' + act.id;
