<script lang="ts">
	// 1.94: Kyce's settings inside its window – a list of pages (the look of
	// the control panel's rows) and the page chosen. The page's bar has the
	// way back (to the chats, from a page to this list).
	import SettingGroup from '../../components/settings/SettingGroup.svelte';
	import SettingRow from '../../components/settings/SettingRow.svelte';
	import type { IconName } from '../../components/Icon.svelte';
	import { t } from '../../i18n/index.svelte.ts';
	import { session } from '../../session.svelte.ts';
	import type { Section } from '../levels.ts';
	import { kyce } from '../store.svelte.ts';
	import ApprovalsPane from './ApprovalsPane.svelte';
	import GeneralPane from './GeneralPane.svelte';
	import MemoryPane from './MemoryPane.svelte';
	import RightsPane from './RightsPane.svelte';
	import SchedulesPane from './SchedulesPane.svelte';
	import SkillsPane from './SkillsPane.svelte';
	import PresetsPane from './PresetsPane.svelte';
	import ManualPane from './ManualPane.svelte';

	let {
		section,
		wanted = '',
		onopenchat,
	}: { section: Section | 'home'; wanted?: string; onopenchat: (id: string) => void } = $props();

	const admin = $derived(['owner', 'admin'].includes(session.data?.user?.role ?? ''));
	const pages: { id: Section; icon: IconName }[] = [
		{ id: 'general', icon: 'power' },
		{ id: 'memory', icon: 'memory' },
		{ id: 'skills', icon: 'book' },
		{ id: 'schedules', icon: 'clock' },
		{ id: 'rights', icon: 'shield' },
		{ id: 'approvals', icon: 'check' },
		{ id: 'presets', icon: 'eye' },
		{ id: 'manual', icon: 'info' },
	];
	const summary = (id: Section): string | undefined => {
		const s = kyce.state;
		if (id !== 'general' || !s) return undefined;
		return s.off
			? t('kyce.stop.isOff')
			: s.stopped || s.adminStopped
				? t('kyce.stop.isStopped')
				: t('kyce.stop.isOn');
	};
</script>

<div class="kyce-settings">
	{#if section === 'home'}
		<SettingGroup id="kyce-settings">
			{#each pages as p (p.id)}
				<SettingRow
					icon={p.icon}
					title={t(('kyce.settings.' + p.id) as 'kyce.settings.memory')}
					desc={t(('kyce.settings.' + p.id + 'Desc') as 'kyce.settings.memoryDesc')}
					summary={summary(p.id)}
					href={'/kyce?settings=' + p.id}
				/>
			{/each}
		</SettingGroup>
		{#if admin}
			<SettingGroup id="kyce-admin" title={t('kyce.settings.admin')}>
				<SettingRow
					icon="gear"
					title={t('kyce.settings.nas')}
					desc={t('kyce.settings.nasDesc')}
					href="/settings/kyce"
				/>
			</SettingGroup>
		{/if}
	{:else if section === 'general'}
		<GeneralPane />
	{:else if section === 'memory'}
		<MemoryPane />
	{:else if section === 'skills'}
		<SkillsPane max={kyce.state?.limits?.skillChars} />
	{:else if section === 'schedules'}
		<SchedulesPane limit={kyce.state?.limits?.schedules} {onopenchat} />
	{:else if section === 'rights'}
		<RightsPane />
	{:else if section === 'approvals'}
		<ApprovalsPane {wanted} />
	{:else if section === 'presets'}
		<PresetsPane />
	{:else if section === 'manual'}
		<ManualPane />
	{/if}
</div>

<style>
	.kyce-settings {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
		width: 100%;
		max-width: 52rem;
		margin: 0 auto;
		padding: var(--space-4);
		box-sizing: border-box;
		min-width: 0;
	}
	@media (max-width: 619px) {
		.kyce-settings {
			padding: var(--space-3);
		}
	}
</style>
