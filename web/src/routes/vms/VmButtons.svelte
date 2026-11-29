<script lang="ts">
	// 1.44 (§127, draft vm-desktop): the actions of the chosen VM as pills
	// under its name – Bildschirm (or back to the settings while the screen
	// is shown), Konsole, Neu starten, Stoppen, or Starten while it is off –
	// and the rest in "⋯".
	import type { VM } from '#lib/api.ts';
	import Dropdown from '#lib/components/Dropdown.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import TasksPanel from '#lib/components/TasksPanel.svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { addVmConsole } from '#lib/terminal.svelte.ts';
	import { vmLabel } from '#lib/vm-name.ts';
	import type { VmsPage } from './vms-page.svelte.ts';

	let { p, current, tasks = true }: { p: VmsPage; current: VM; tasks?: boolean } = $props();
	const running = $derived(current.state === 'running');
	const onScreen = $derived(p.tab === 'screen');
</script>

<div class="pills">
	{#if onScreen}
		<a
			class="btn"
			href={p.link(current, 'overview')}
			data-sveltekit-replacestate
			data-sveltekit-noscroll><Icon name="gear" size={15} />{t('vmpage.settings')}</a
		>
	{:else}
		<a
			class="btn"
			class:btn-primary={running}
			href={p.link(current, 'screen')}
			data-sveltekit-replacestate
			data-sveltekit-noscroll><Icon name="monitor" size={15} />{t('vmpage.screen')}</a
		>
	{/if}
	{#if running}
		<button type="button" class="btn" onclick={() => addVmConsole(current.name, vmLabel(current))}
			><Icon name="terminal" size={15} />{t('vmpage.console')}</button
		>
		<button
			type="button"
			class="btn"
			onclick={() => p.act(current, 'reboot')}
			disabled={p.isBusy(current)}><Icon name="restart" size={15} />{t('vms.reboot')}</button
		>
		<button
			type="button"
			class="btn"
			onclick={() => p.act(current, 'shutdown')}
			disabled={p.isBusy(current)}><Icon name="stop" size={15} />{t('vmpage.stop')}</button
		>
	{:else}
		<button
			type="button"
			class="btn btn-primary"
			onclick={() => p.act(current, 'start')}
			disabled={p.isBusy(current) || !p.canStart(current)}
			><Icon name="play" size={15} />{t('vms.start')}</button
		>
	{/if}
	<Dropdown label={t('ui.more')} icon="more" align="left">
		{#snippet children(close)}
			<a role="menuitem" href="/vms/edit?vm={encodeURIComponent(current.name)}" onclick={close}
				><Icon name="edit" size={16} /><span>{t('vms.edit')}</span></a
			>
			<a
				role="menuitem"
				href={p.link(current, 'snapshots')}
				data-sveltekit-replacestate
				onclick={close}><Icon name="archive" size={16} /><span>{t('snapshots.title')}</span></a
			>
			<a
				role="menuitem"
				href={p.link(current, 'schedule')}
				data-sveltekit-replacestate
				onclick={close}><Icon name="clock" size={16} /><span>{t('vms.sched.title')}</span></a
			>
			<hr />
			{#if running}
				<button
					type="button"
					role="menuitem"
					disabled={p.isBusy(current)}
					onclick={() => {
						close();
						p.open('poweroff');
					}}><Icon name="power" size={16} /><span>{t('vms.poweroff')}</span></button
				>
				<hr />
			{/if}
			<button
				type="button"
				role="menuitem"
				onclick={() => {
					close();
					p.showXML();
				}}><Icon name="fileText" size={16} /><span>{t('vms.showXml')}</span></button
			>
			{#if !running}
				<button
					type="button"
					role="menuitem"
					disabled={p.isBusy(current) || !!current.job}
					onclick={() => {
						close();
						p.cloning = current;
					}}><Icon name="copy" size={16} /><span>{t('ops.clone')}</span></button
				>
				<button
					type="button"
					role="menuitem"
					disabled={p.isBusy(current)}
					onclick={() => {
						close();
						p.open('remove');
					}}><Icon name="trash" size={16} /><span>{t('vms.remove')}</span></button
				>
			{/if}
		{/snippet}
	</Dropdown>
	{#if tasks}<TasksPanel compact />{/if}
</div>

<style>
	.pills {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
		min-width: 0;
	}
</style>
