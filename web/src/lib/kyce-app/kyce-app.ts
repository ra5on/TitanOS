// Kyce as an app per account (docs/KYCE-APP.md): shared types and labels of
// the settings, the account's ceilings and the person's choices.
import { t } from '#lib/i18n/index.svelte.ts';

export type Level = 'never' | 'read' | 'write';
export type Choice = 'auto' | 'ask' | 'never';
export type Model = {
	name: string;
	context?: number;
	think?: '' | 'off' | 'low' | 'medium' | 'high';
};
export type Models = { text: Model; image: Model; video: Model };
export type AreaInfo = { id: string; admin: boolean; default: Level; write: boolean };
export type OllamaModel = { name: string; capabilities?: string[]; contextLength?: number };

export const areaLabel = (id: string) => t(('kyceapp.area.' + id) as 'kyceapp.area.files');

export const emptyModels = (): Models => ({
	text: { name: '' },
	image: { name: '' },
	video: { name: '' },
});

/** A Kyce instance as the manager reports it (kyceapp.Status). */
export type Instance = {
	account: string;
	/** The app name of the instance on the app proxy (its window). */
	app?: string;
	state: string;
	error?: string;
	stopped?: '' | 'admin' | 'person';
	update: boolean;
	url?: string;
	memoryMiB: number;
};

const states = [
	'installing',
	'updating',
	'starting',
	'running',
	'stopped',
	'locked',
	'removing',
	'failed',
];

/** The state in words; a stop names who set it. */
export function stateLabel(i: Instance): string {
	if (i.stopped)
		return t(('kyceapp.instance.stoppedBy.' + i.stopped) as 'kyceapp.instance.stoppedBy.admin');
	const s = states.includes(i.state) ? i.state : 'failed';
	return t(('kyceapp.instance.state.' + s) as 'kyceapp.instance.state.running');
}
