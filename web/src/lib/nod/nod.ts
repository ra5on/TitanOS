// 1.98: shared bits of the Nod pages (rights, channel).
import { tOr } from '../i18n/index.svelte.ts';
import { areaLabel } from '../kyce-app/kyce-app.ts';

export type Choice = 'auto' | 'ask' | 'never';
export type Level = 'never' | 'read' | 'write';
export type NodArea = {
	id: string;
	admin?: boolean;
	write?: boolean;
	ceiling?: Level;
	actions?: { id: string; choice?: Choice }[];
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
