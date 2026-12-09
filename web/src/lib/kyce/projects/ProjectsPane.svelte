<script lang="ts">
	// 1.95: the projects of the account (owner 09.12.2026, as Kyce for
	// Android 0.27): each with its color, how much is open, and the way to
	// a new one. The schedules have their own row on top.
	import { api } from '../../api.ts';
	import Icon from '../../components/Icon.svelte';
	import SettingGroup from '../../components/settings/SettingGroup.svelte';
	import SettingRow from '../../components/settings/SettingRow.svelte';
	import { apiErrorText, t } from '../../i18n/index.svelte.ts';
	import { kyceHref } from '../levels.ts';
	import type { Project, Schedule } from '../types.ts';
	import { progressText } from './project.ts';

	let { limit = 100 }: { limit?: number } = $props();

	let list = $state<Project[] | null>(null),
		plans = $state<Schedule[]>([]),
		error = $state('');
	$effect(() => {
		Promise.all([
			api.get<{ projects?: Project[] }>('/kyce/projects'),
			api.get<{ schedules?: Schedule[] }>('/kyce/schedules').catch(() => ({ schedules: [] })),
		]).then(
			([p, s]) => {
				list = (p?.projects ?? []).filter((x) => !!x?.id);
				plans = (s?.schedules ?? []).filter((x) => !!x?.id);
			},
			(e) => {
				list = [];
				error = apiErrorText(e);
			},
		);
	});
	const active = $derived(plans.filter((s) => !s.paused).length);
</script>

<p class="muted intro">{t('kyce.projects.intro')}</p>
{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
<SettingGroup id="kyce-plans">
	<SettingRow
		icon="clock"
		title={t('kyce.schedules.title')}
		desc={plans.length
			? active < plans.length
				? t('kyce.schedules.countActive', { n: String(plans.length), active: String(active) })
				: plans.length === 1
					? t('kyce.schedules.one')
					: t('kyce.schedules.many', { n: String(plans.length) })
			: t('kyce.settings.schedulesDesc')}
		href="/kyce?schedules=1"
	/>
</SettingGroup>
<SettingGroup id="kyce-projects" title={t('kyce.projects.title')}>
	{#snippet tools()}
		{#if (list?.length ?? 0) < limit}
			<a class="btn btn-primary add" href="/kyce?projects=new"
				><Icon name="plus" size={16} />{t('kyce.projects.add')}</a
			>
		{/if}
	{/snippet}
	{#if list === null}
		<p class="muted" role="status">{t('common.loading')}</p>
	{:else if !list.length}
		<p class="muted">{t('kyce.projects.none')}</p>
	{:else}
		{#each list as p (p.id)}
			<SettingRow
				title={p.name || t('kyce.projects.untitled')}
				desc={progressText(p)}
				href={kyceHref({ view: 'project', project: p.id })}
			>
				{#snippet badge()}<span
						class="dot"
						style:background={p.color || 'var(--accent)'}
						aria-hidden="true"
					></span>{/snippet}
			</SettingRow>
		{/each}
	{/if}
</SettingGroup>

<style>
	.intro {
		margin: 0;
		overflow-wrap: break-word;
	}
	.add {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1-5);
		text-decoration: none;
	}
	.dot {
		display: inline-block;
		width: 12px;
		height: 12px;
		margin-left: var(--space-1-5);
		border-radius: 50%;
		vertical-align: middle;
		flex: none;
	}
</style>
