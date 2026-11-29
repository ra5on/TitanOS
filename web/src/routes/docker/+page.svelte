<script lang="ts">
	// Docker › Container (PLAN 67, owner's decision of 7 Nov 2026): one table
	// of all apps – a Compose stack is one row – with state as text, CPU, RAM,
	// ports and updates; Start/Stop and a ⋯ menu per row, the app's own page
	// on a click. Above it the filters and four figures. The earlier card and
	// tile views are gone; the stored docker preference is still read (order
	// and main services of stacks).
	import { page } from '$app/state';
	import PhoneContainers from './PhoneContainers.svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import PageHead from '#lib/components/PageHead.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import { api } from '#lib/api.ts';
	import { t, tOr } from '#lib/i18n/index.svelte.ts';
	import { storage } from '#lib/storage.svelte.ts';
	import SettingGroup from '#lib/components/settings/SettingGroup.svelte';
	import SettingRow from '#lib/components/settings/SettingRow.svelte';
	import AppTable from './AppTable.svelte';
	import ListTools from './ListTools.svelte';
	import Summary from './Summary.svelte';
	import DockerDialogs from './DockerDialogs.svelte';
	import { DockerPage } from './docker-page.svelte.ts';
	import PageMenu from './PageMenu.svelte';

	// State and actions live in docker-page.svelte.ts.
	const p = new DockerPage();
	const activeGroup = $derived(
		p.phone ? p.groups.find((g) => g.id === page.url.searchParams.get('group')) : undefined,
	);
	const logId = $derived(page.url.searchParams.get('logs'));
	const logTarget = $derived(
		logId && p.status ? p.status.containers.find((c) => c.id === logId) : undefined,
	);
	let shownLog = '';
	$effect(() => {
		if (!logId) {
			shownLog = '';
			return;
		}
		if (logTarget && shownLog !== logId) {
			shownLog = logId;
			p.dialog = { kind: 'logs', container: logTarget };
		}
	});
	const area = $derived(page.url.searchParams.get('area') ?? 'containers');

	// PLAN 67-1: the menu bar of the desktop runs the same actions as the toolbar.
	import { registerMenuCommands } from '#lib/menu-commands.svelte.ts';
	import { dockerJobOutput } from '#lib/job-code.ts';
	const jobText = (key: string) => tOr(key, '');
	const ready = () => !!p.status?.running && !p.globalBusy;
	registerMenuCommands({
		// PLAN 87: pulling the list down on the phone (PhoneGestures).
		'docker.refresh': () => void p.load(),
		'docker.import': { run: () => p.open('import'), enabled: () => !!p.status?.running },
		'docker.startAll': {
			run: p.startAll,
			enabled: () => ready() && p.runCount < p.containers.length,
		},
		'docker.stopAll': {
			run: () => (p.confirmStopAll = true),
			enabled: () => ready() && p.runCount > 0,
		},
		'docker.checkUpdates': {
			run: p.checkUpdates,
			enabled: () => !!p.status?.running && !p.globalBusy,
		},
		'docker.updateAll': { run: p.askUpdates, enabled: () => !!p.updatable && !p.globalBusy },
		...Object.fromEntries(
			(['all', 'running', 'stopped', 'updates'] as const).map((f) => [
				'docker.filter.' + f,
				{ run: () => (p.filter = f), checked: () => p.filter === f },
			]),
		),
	});
</script>

<div class="docker-content" bind:clientWidth={p.contentWidth}>
	<PageHead title={activeGroup?.name || t('docker.title')}>
		{#snippet actions()}
			{#if !p.phone}
				<button
					type="button"
					class="btn icon-btn"
					aria-label={t('docker.table.more')}
					title={t('docker.table.more')}
					aria-haspopup="menu"
					aria-expanded={p.pageMenuOpen}
					onpointerdown={() => (p.pageMenuWasOpen = p.pageMenuOpen)}
					onclick={(event) => p.openPageMenu(event.currentTarget)}
					><Icon name="more" size={17} /></button
				>
				{#if p.status?.settings.enabled}
					<a class="btn btn-primary" href="/apps"
						><Icon name="plus" size={15} />{t('docker.installApp')}</a
					>
				{/if}
			{/if}
		{/snippet}
	</PageHead>

	{#if logId && p.status && !logTarget}<p class="notice-warn" role="status">
			{t('settingshome.logMissing')}
		</p>{/if}

	{#if p.phone && p.status?.running}
		<PhoneContainers {p} {activeGroup} {area} />
	{/if}

	<PageMenu {p} />

	{#if p.error}
		<div class="notice-error" role="alert">
			<div class="error-line">
				<span>{p.error.text}</span>{#if p.failedAction}{@const retry = p.failedAction}<button
						type="button"
						class="btn"
						disabled={p.busyKeys.has(retry.key)}
						onclick={() => p.run(retry.key, retry.action, retry.label)}>{t('common.retry')}</button
					>{/if}
			</div>
			{#if p.error.detail}<pre>{p.error.detail}</pre>{/if}
		</div>
	{/if}

	{#if p.refreshError}<div class="notice-warn" role="alert">
			<span
				>{p.refreshError}
				{p.lastRefresh
					? t('docker.stale', { time: new Date(p.lastRefresh).toLocaleTimeString() })
					: t('docker.noCurrentData')}</span
			><button class="btn" disabled={p.refreshing} onclick={p.load}>{t('common.retry')}</button>
		</div>{/if}
	{#if !p.status && !p.refreshError}<p class="muted loading" role="status">
			{t('common.loading')}
		</p>{/if}
	{#if p.status && !p.status.settings.enabled}
		<!-- PLAN 78-5: setting Docker up is a plain heading with its one setting
	     as a row; the button below it switches Docker on. -->
		<SettingGroup title={t('docker.setupTitle')} id="docker-setup" desc={t('docker.setupText')}>
			{#if p.volumes.length === 0}
				<p class="notice-warn">{t('docker.setupNeedVolume')}</p>
			{:else}
				<SettingRow icon="disk" title={t('docker.volume')} for="docker-volume">
					{#snippet control()}<select id="docker-volume" class="field" bind:value={p.draft.volume}
							>{#each p.volumes as volume (volume)}<option value={volume}>{volume}</option
								>{/each}</select
						>{/snippet}
				</SettingRow>
				<div class="row-actions setup-actions">
					<button type="button" class="btn btn-primary" onclick={p.enable} disabled={p.globalBusy}
						>{t('docker.enable')}</button
					>
				</div>
			{/if}
		</SettingGroup>
	{:else if p.status && !p.status.running}
		<p class="notice-warn" role="status">
			{p.volumes.includes(p.status.settings.volume) &&
			storage.status?.volumes.find((volume) => volume.name === p.status?.settings.volume)?.mounted
				? t('docker.starting')
				: t('docker.waitingVolume', { volume: p.status.settings.volume })}
		</p>
	{:else if p.status}
		{#each p.jobs as [app, job] (app)}
			<div class={job.state === 'failed' ? 'notice-error' : 'notice-warn'} role="status">
				{t(job.state === 'failed' ? 'docker.jobFailed' : 'docker.jobRunning', { app })}
				{#if job.state === 'failed' && job.output}<pre>{dockerJobOutput(job, jobText)}</pre>{/if}
				{#if job.state === 'failed'}
					<div class="buttons job-actions">
						<button
							type="button"
							class="btn"
							disabled={p.busyKeys.has(p.appKey(app))}
							onclick={() =>
								p.run(p.appKey(app), () => api.post(`/docker/apps/${app}/update`), app)}
							>{t('common.retry')}</button
						>
						<a class="btn" href="/docker/apps/{app}">{t('docker.edit')}</a>
						<button
							type="button"
							class="btn btn-danger-outline"
							disabled={p.busyKeys.has(p.appKey(app))}
							onclick={() => p.askRemoveApp(app)}>{t('docker.remove')}</button
						>
						<button
							type="button"
							class="btn"
							disabled={p.busyKeys.has(p.appKey(app))}
							onclick={() => p.run(p.appKey(app), () => api.delete(`/docker/apps/${app}/job`), app)}
							>{t('docker.jobDismiss')}</button
						>
					</div>
				{/if}
			</div>
		{/each}

		{#each p.idleApps as app (app)}
			<div class="notice-warn" role="status">
				<div>
					<strong>{t('docker.appIdleTitle', { app })}</strong>
					<p>{t('docker.appIdleNext')}</p>
				</div>
				<div class="buttons job-actions">
					<button
						type="button"
						class="btn"
						disabled={p.busyKeys.has(p.appKey(app))}
						onclick={() => p.run(p.appKey(app), () => api.post(`/docker/apps/${app}/update`), app)}
						>{t('docker.appStart')}</button
					>
					<a class="btn" href="/docker/apps/{app}">{t('docker.edit')}</a>
					<button
						type="button"
						class="btn btn-danger-outline"
						disabled={p.busyKeys.has(p.appKey(app))}
						onclick={() => p.askRemoveApp(app)}>{t('docker.remove')}</button
					>
				</div>
				<details class="setup-details">
					<summary>{t('docker.technicalDetails')}</summary>
					<code>/config/apps/{app}/compose.yaml</code>
				</details>
			</div>
		{/each}

		{#if !p.phone && p.containers.length > 0}
			<ListTools {p} />
			{#if p.shownGroups.length > 0}
				<AppTable {p} />
			{:else}
				<EmptyState title={t('docker.noMatch')} />
			{/if}
			<Summary {p} />
		{:else if !p.phone && p.jobs.length === 0 && p.idleApps.length === 0}
			<EmptyState title={t('docker.empty')} />
		{/if}
	{/if}

	<DockerDialogs {p} />
</div>

<style>
	.docker-content {
		min-width: 0;
		width: 100%;
	}
	.notice-warn {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	.buttons {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2-5);
	}
	.job-actions {
		margin-top: var(--space-2-5);
	}
	.setup-actions {
		margin-top: var(--space-2-5);
	}
	.setup-details {
		flex-basis: 100%;
		overflow-wrap: anywhere;
	}
	.icon-btn {
		width: var(--control-height);
		padding: 0;
	}
	pre {
		margin: var(--space-2) 0 0;
		font-family: var(--font-mono);
		font-size: var(--text-sm);
		white-space: pre-wrap;
		word-break: break-word;
	}
	.error-line {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-2);
	}
</style>
