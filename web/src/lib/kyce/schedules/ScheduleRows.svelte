<script lang="ts">
	// 1.95: schedules as rows: the title, then the rhythm in words and the
	// next run ("Täglich um 07:30 · nächster Lauf Do 10.12.2026, 07:30"), the
	// project where it has one; a row opens the schedule.
	import SettingRow from '../../components/settings/SettingRow.svelte';
	import { t } from '../../i18n/index.svelte.ts';
	import { kyceHref } from '../levels.ts';
	import { moment, rhythm } from '../schedule.ts';
	import type { Schedule } from '../types.ts';

	let {
		list,
		zone = '',
		project = '',
		withProject = true,
	}: {
		list: Schedule[];
		zone?: string;
		/** The project the rows are shown in (their way back leads there). */
		project?: string;
		withProject?: boolean;
	} = $props();

	function rowText(s: Schedule): string {
		const label = rhythm(s.form, s.when ?? '');
		const parts = [
			s.paused
				? t('kyce.schedules.pausedRow', { label })
				: s.form?.repeat === 'once' || !moment(s.next, zone)
					? label
					: t('kyce.schedules.nextRow', { label, next: moment(s.next, zone) }),
		];
		if (withProject && s.projectName)
			parts.push(t('kyce.schedules.inProject', { name: s.projectName }));
		if (s.error) parts.push(t('kyce.schedules.skipped'));
		return parts.join(' · ');
	}
</script>

{#each list as s (s.id)}
	<SettingRow
		icon="clock"
		title={s.title || s.prompt || t('kyce.schedules.untitled')}
		desc={rowText(s)}
		href={kyceHref({ view: 'schedule', schedule: s.id, ...(project ? { project } : {}) })}
	/>
{/each}
