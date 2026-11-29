<script lang="ts">
	// 1.51 (PLAN 141, owner 29.11.2026: "links die ganze Leiste will ich
	// bearbeiten können … Das mit dem Anzeigen kann man ja in den
	// Einstellungen von Dateien unterbringen … alles einzeln. Ich möchte das
	// sehen oder das nicht sehen"): every section of the side bar of Dateien
	// and every share and volume in it as a row with a switch and ↑/↓. Saved
	// at once per account (preference kind "order"); an open Dateien window
	// follows without reloading.
	import { onMount } from 'svelte';
	import { api, type FileRoot } from '#lib/api.ts';
	import Icon from '#lib/components/Icon.svelte';
	import type { IconName } from '#lib/components/Icon.svelte';
	import SettingGroup from '#lib/components/settings/SettingGroup.svelte';
	import {
		FILE_SECTIONS,
		moveEntry,
		orderable,
		placeKey,
		SECTION_KIND,
		sectionsInOrder,
		type FileSection,
	} from '#lib/file-side.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { applyOrder, setFilesSide, sideOrder, sideOrderState } from '#lib/side-order.svelte.ts';

	let roots = $state<FileRoot[]>([]);
	let loadFailed = $state(false);
	onMount(async () => {
		try {
			roots = await api.get<FileRoot[]>('/files/roots', AbortSignal.timeout(10000));
		} catch {
			loadFailed = true;
		}
	});

	const side = $derived(sideOrder());
	const sections = $derived(sectionsInOrder(side.files));
	const label = {
		recent: 'files.side.recent',
		favorites: 'files.favorites',
		shares: 'files.shares',
		volumes: 'files.volumes',
		usb: 'files.usb',
		stick: 'files.stick',
		trash: 'files.trash',
	} as const;
	const icon: Record<FileSection, IconName> = {
		recent: 'clock',
		favorites: 'star',
		shares: 'folder',
		volumes: 'disk',
		usb: 'disk',
		stick: 'disk',
		trash: 'trash',
	};
	const placesOf = (section: FileSection) => {
		const kind = SECTION_KIND[section];
		const list = roots.filter((r) => r.kind === kind && orderable(r));
		return applyOrder(list, side.files, placeKey);
	};
	const shown = (key: string) => !side.filesHidden.includes(key);

	function toggle(key: string) {
		const hidden = shown(key)
			? [...side.filesHidden, key]
			: side.filesHidden.filter((k) => k !== key);
		setFilesSide(side.files, hidden);
	}
	function move(key: string, neighbours: string[], step: number) {
		setFilesSide(moveEntry(side.files, neighbours, key, step), side.filesHidden);
	}
</script>

{#snippet row(key: string, name: string, ico: IconName, neighbours: string[], nested: boolean)}
	{@const at = applyOrder(neighbours, side.files, (k) => k).indexOf(key)}
	<div class="srow side-row" class:nested>
		<div class="srow-head">
			{#if !nested}<span class="srow-ico" aria-hidden="true"
					><Icon name={ico} size={17} fill /></span
				>{/if}
			<div class="srow-text">
				<label class="srow-title" for={'side-' + key}>{name}</label>
			</div>
			<div class="srow-ctl side-ctl">
				<button
					type="button"
					class="btn icon"
					disabled={at <= 0}
					aria-label={t('files.sideSettings.up', { name })}
					title={t('files.sideSettings.up', { name })}
					onclick={() => move(key, neighbours, -1)}><Icon name="chevronUp" size={16} /></button
				>
				<button
					type="button"
					class="btn icon"
					disabled={at < 0 || at >= neighbours.length - 1}
					aria-label={t('files.sideSettings.down', { name })}
					title={t('files.sideSettings.down', { name })}
					onclick={() => move(key, neighbours, 1)}><Icon name="chevronDown" size={16} /></button
				>
				<input
					id={'side-' + key}
					class="switch"
					type="checkbox"
					role="switch"
					checked={shown(key)}
					onchange={() => toggle(key)}
				/>
			</div>
		</div>
	</div>
{/snippet}

<SettingGroup id="files-side" title={t('files.sideSettings.title')}>
	<p class="srow side-intro muted">{t('files.sideSettings.intro')}</p>
	{#each sections as section (section)}
		{@render row(section, t(label[section]), icon[section], [...FILE_SECTIONS], false)}
		{#if shown(section)}
			{@const places = placesOf(section)}
			{@const keys = places.map(placeKey)}
			{#each places as place (place.id)}
				{@render row(placeKey(place), place.name, icon[section], keys, true)}
			{/each}
		{/if}
	{/each}
	{#if loadFailed}<p class="srow notice-error" role="alert">
			{t('files.sideSettings.rootsFailed')}
		</p>{/if}
	{#if sideOrderState.error}<p class="srow notice-error" role="alert">
			{sideOrderState.error}
		</p>{/if}
</SettingGroup>

<style>
	.side-row.nested .srow-head {
		padding-left: var(--srow-indent, 3.5rem);
	}
	.side-ctl {
		display: flex;
		align-items: center;
		gap: var(--space-1-5);
		flex-wrap: nowrap;
	}
	.side-intro {
		margin: 0;
		padding: var(--space-3) var(--space-4);
	}
</style>
