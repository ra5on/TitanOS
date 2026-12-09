<script lang="ts">
	// 1.95: all schedules of the account (own place of the side column, below
	// "Projekte"; docs/KYCE.md "Zeitpläne").
	import { api } from '../../api.ts';
	import Icon from '../../components/Icon.svelte';
	import SettingGroup from '../../components/settings/SettingGroup.svelte';
	import { apiErrorText, t } from '../../i18n/index.svelte.ts';
	import type { Schedule } from '../types.ts';
	import ScheduleRows from './ScheduleRows.svelte';

	let { limit = 30 }: { limit?: number } = $props();

	let list = $state<Schedule[] | null>(null),
		zone = $state(''),
		error = $state('');
	$effect(() => {
		api.get<{ schedules?: Schedule[]; zone?: string }>('/kyce/schedules').then(
			(v) => {
				list = (v?.schedules ?? []).filter((s) => !!s?.id);
				zone = v?.zone ?? '';
			},
			(e) => {
				list = [];
				error = apiErrorText(e);
			},
		);
	});
	const full = $derived((list?.length ?? 0) >= limit);
	const active = $derived(list?.filter((s) => !s.paused).length ?? 0);
</script>

<p class="muted intro">{t('kyce.schedules.intro')}</p>
{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
<SettingGroup
	id="kyce-schedules"
	title={t('kyce.schedules.title')}
	desc={list?.length
		? active < list.length
			? t('kyce.schedules.countActive', { n: String(list.length), active: String(active) })
			: t('kyce.schedules.count', { n: String(list.length), max: String(limit) })
		: undefined}
>
	{#snippet tools()}
		{#if full}
			<span class="muted small">{t('kyce.schedules.full', { n: String(limit) })}</span>
		{:else}
			<a class="btn btn-primary add" href="/kyce?schedule=new"
				><Icon name="plus" size={16} />{t('kyce.schedules.add')}</a
			>
		{/if}
		<a class="btn add" href="/kyce?settings=presets"
			><Icon name="eye" size={16} />{t('kyce.schedules.presets')}</a
		>
	{/snippet}
	{#if list === null}
		<p class="muted" role="status">{t('common.loading')}</p>
	{:else if !list.length}
		<p class="muted">{t('kyce.schedules.none')}</p>
	{:else}
		<ScheduleRows {list} {zone} />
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
	.small {
		font-size: var(--text-sm);
		overflow-wrap: break-word;
	}
</style>
