<script lang="ts">
	// 1.44 (§127): Speicher › SSD-Cache – the cache of every mdadm volume on
	// one page (off unless switched on; read cache or read and write cache,
	// docs/rules/STORAGE.md). The same panel stays in the volume's details.
	import PageHead from '#lib/components/PageHead.svelte';
	import SettingGroup from '#lib/components/settings/SettingGroup.svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { session } from '#lib/session.svelte.ts';
	import { storage } from '#lib/storage.svelte.ts';
	import CachePanel from '../CachePanel.svelte';

	const admin = $derived(['owner', 'admin'].includes(session.data?.user?.role ?? ''));
	const volumes = $derived(storage.status?.volumes ?? []);
	const mdadm = $derived(volumes.filter((volume) => volume.filesystem !== 'btrfs'));
	const btrfs = $derived(volumes.filter((volume) => volume.filesystem === 'btrfs'));
</script>

<PageHead title={t('desktop.side.cache')} />

<div class="cache-page">
	<p class="intro">{t('stg.cacheIntro')}</p>
	{#if !storage.status}<p class="muted" role="status">{t('common.loading')}</p>{/if}
	{#each mdadm as volume (volume.name)}
		<SettingGroup title={t('sleep.volume', { volume: volume.name })} id="cache-{volume.name}">
			<div class="panel">
				{#if admin}<CachePanel {volume} />{:else}<p class="muted">{t('error.forbidden')}</p>{/if}
			</div>
		</SettingGroup>
	{:else}
		{#if storage.status}<p class="intro">{t('stg.cacheNone')}</p>{/if}
	{/each}
	{#if btrfs.length}<p class="intro">
			{t('stg.cacheBtrfs', { volumes: btrfs.map((volume) => volume.name).join(', ') })}
		</p>{/if}
</div>

<style>
	.cache-page {
		display: flex;
		flex-direction: column;
		gap: var(--space-5);
		width: 100%;
		max-width: 980px;
		min-width: 0;
	}
	.intro {
		margin: 0 var(--space-4);
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.panel {
		padding: var(--space-3) var(--space-4);
		border-radius: var(--ios-radius, 20px);
		background: var(--ios-row, var(--surface));
	}
	.muted {
		color: var(--muted);
	}
</style>
