import { conversation, threads, fromJob, type Turn, type Args, type Peer } from './records.ts';
import type { State } from '../personal-agent/api.ts';
export function nasRead(
	method: string,
	a: Args,
	snapshot: State,
	turns: Turn[],
	look: Peer['state'] | undefined,
	model: string,
) {
	const offset = Number(a.offset) || 0;
	switch (method) {
		case 'state': {
			const s = snapshot.settings;
			const figure = look?.agents.find((a) => a.id === look?.prefs.current) || look?.agents[0];
			const color = figure?.color || s.colors?.orb || '#544cf2';
			return {
				agents: [
					{ id: 'nas', name: 'Kyce', shape: figure?.shape || 0, color, model: 'nas', permit: {} },
				],
				models: [{ id: 'nas', name: model, type: 'ollama' }],
				facts: [],
				catalog: [],
				links: [],
				prefs: {
					welcome: true,
					style: look?.prefs.style,
					gradient: look?.prefs.gradient,
					grain: look?.prefs.grain,
					accent: s.colors?.accent || '#149bf3',
					appearance: { dark: 'night', light: 'day', system: '' }[s.theme],
					motion: s.motion === 'subtle' ? 'calm' : s.motion,
					reduced: s.motion === 'off',
				},
			};
		}
		case 'threads':
			return threads(snapshot, turns, String(a.query || ''), offset);
		case 'conversation':
			return conversation(snapshot, turns)
				.filter((j) => j.thread === a.thread)
				.slice(offset, offset + 45);
		case 'jobs':
			return snapshot.jobs
				.slice()
				.reverse()
				.map(fromJob)
				.slice(offset, offset + 45);
		case 'job': {
			const j = snapshot.jobs.find((j) => j.id === a.id);
			if (j) return fromJob(j);
			break;
		}
	}
	throw Error('Diese Funktion findest du unter TitanOS-Werkzeuge.');
}
