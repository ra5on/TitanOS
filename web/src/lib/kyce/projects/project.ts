// 1.95: small helpers of the project pages (docs/KYCE.md "Projekte").
import { t } from '../../i18n/index.svelte.ts';
import type { Project, ProjectItem } from '../types.ts';

/** "2 offen · 1 erledigt", "Alles erledigt", "Noch keine Punkte". */
export function progressText(p: Pick<Project, 'items'>): string {
	const items = p.items ?? [];
	const open = items.filter((x) => !x.done).length;
	if (!items.length) return t('kyce.projects.noItems');
	if (!open) return t('kyce.projects.allDone');
	return t('kyce.projects.progress', { open: String(open), done: String(items.length - open) });
}

/** The open points first (in their order), then the done ones. */
export function splitItems(items: ProjectItem[] | undefined): {
	open: ProjectItem[];
	done: ProjectItem[];
} {
	const all = (items ?? []).filter((x) => !!x?.id);
	return { open: all.filter((x) => !x.done), done: all.filter((x) => !!x.done) };
}

/** Points from a text, one per line, without empty ones. */
export function linesToItems(text: string): { text: string; done: boolean }[] {
	return text
		.split('\n')
		.map((x) => x.trim())
		.filter(Boolean)
		.map((x) => ({ text: x, done: false }));
}

/** The sentence of the delete dialog: what goes, and the schedules with it. */
export function deleteText(p: Pick<Project, 'name' | 'schedules'>): string {
	const n = p.schedules ?? 0;
	const name = p.name ?? '';
	if (n === 1) return t('kyce.projects.deleteTextOne', { name });
	if (n > 1) return t('kyce.projects.deleteTextMany', { name, n: String(n) });
	return t('kyce.projects.deleteText', { name });
}
