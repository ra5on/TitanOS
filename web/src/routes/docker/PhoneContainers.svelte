<script lang="ts">
	import type { DockerPage } from './docker-page.svelte.ts';
	import type { DockerGroup } from '#lib/docker-layout.ts';
	import Icon from '#lib/components/Icon.svelte';
	import { formatBytes, formatPercent } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import SettingRow from '#lib/components/settings/SettingRow.svelte';
	import { isRunning, portLabels } from './container.ts';
	import AppTable from './AppTable.svelte';
	import ListTools from './ListTools.svelte';
	import Summary from './Summary.svelte';
	let {
		p,
		activeGroup: group,
		area,
	}: { p: DockerPage; activeGroup?: DockerGroup; area: string } = $props();
	const sections = [
		['containers', 'docker146.list'],
		['resources', 'nord.docker.resources'],
		['manage', 'nord.docker.manage'],
	] as const;
	const resources = [
		['/docker/images', 'box', 'dres.images.title'],
		['/docker/volumes', 'disk', 'dres.volumes.title'],
		['/docker/networks', 'globe', 'dnet.title'],
		['/docker/cleanup', 'trash', 'dres.cleanup.title'],
	] as const;
</script>

{#if group}
	<div class="nord-summary">
		<div>
			<small>{t('docker.table.colState')}</small><strong
				>{p.rowState(group) === 'partial'
					? t('docker146.state.partial', {
							running: p.running(group).length,
							total: group.members.length,
						})
					: t(`docker146.state.${p.rowState(group)}`)}</strong
			>
		</div>
		<div><small>{t('docker.cpu')}</small><strong>{formatPercent(p.groupCpu(group))}</strong></div>
		<div><small>{t('docker.ram')}</small><strong>{formatBytes(p.groupRam(group))}</strong></div>
	</div>
	<div class="tools">
		<button
			class="btn"
			disabled={p.globalBusy || p.groupBusy(group)}
			onclick={() => group && p.groupAction(group, p.isOn(group) ? 'stop' : 'start')}
			>{t(p.isOn(group) ? 'docker.stop' : 'docker.start')}</button
		>
		<button
			class="btn"
			disabled={p.globalBusy || p.groupBusy(group) || !p.isOn(group)}
			onclick={() => group && p.groupAction(group, 'restart')}>{t('docker.restart')}</button
		>
		<button
			class="btn"
			aria-label={t('docker.actionsFor', { name: group.name })}
			onclick={(e) => group && p.openRowMenu(group, e.currentTarget)}
			><Icon name="more" size={18} /></button
		>
	</div>
	{#if p.groupApp(group)}<SettingRow
			icon="edit"
			title={t('docker.edit')}
			href={'/docker/apps/' + encodeURIComponent(p.groupApp(group))}
		/>{/if}
	<div class="nord-list">
		{#each group.members as c (c.id)}
			<details class="service">
				<summary
					><span>{c.service || c.name}</span><small
						>{t(`docker146.state.${p.memberState(c)}`)}</small
					></summary
				>
				<div class="service-content">
					<strong>{c.image}</strong>
					{#if isRunning(c)}<span>{formatPercent(c.cpuPercent)} · {formatBytes(c.memoryBytes)}</span
						>{/if}
					{#if portLabels(c).length}<span
							>{t('docker.column.ports')} · {portLabels(c).join(', ')}</span
						>{/if}
					<button class="btn" onclick={() => (p.dialog = { kind: 'logs', container: c })}
						>{t('docker.logs')}</button
					>
				</div>
			</details>
		{/each}
	</div>
{:else}
	<div class="nord-summary" aria-label={t('docker.title')}>
		<div>
			<small><Icon name="box" size={14} />{t('docker.detail.containers')}</small><strong
				>{p.runCount} <small>/ {p.containers.length}</small></strong
			>
		</div>
		<div>
			<small><Icon name="chip" size={14} />{t('docker.cpu')}</small><strong
				>{formatPercent(p.totalCpu)}</strong
			>
		</div>
		<div>
			<small><Icon name="memory" size={14} />{t('docker.ram')}</small><strong
				>{formatBytes(p.totalRam)}</strong
			>
		</div>
	</div>
	<nav class="nord-segments" aria-label={t('docker.title')}>
		{#each sections as [id, key] (id)}<a
				href={id === 'containers' ? '/docker' : '/docker?area=' + id}
				aria-current={area === id || (id === 'containers' && !sections.some(([s]) => s === area))
					? 'page'
					: undefined}>{t(key)}</a
			>{/each}
	</nav>
	{#if area === 'resources'}
		<div class="nord-list">
			{#each resources as [href, icon, key] (href)}<SettingRow
					{href}
					{icon}
					title={t(key)}
				/>{/each}
		</div>
	{:else if area === 'manage'}
		<div class="nord-list management">
			<button onclick={() => p.open('settings')}
				><Icon name="gear" />{t('docker.settingsTitle')}</button
			>
			<button onclick={() => (p.autoUpdates = true)}
				><Icon name="refresh" />{t('autoUpdate.button')}</button
			>
			<button disabled={p.globalBusy} onclick={p.checkUpdates}
				><Icon name="download" />{t('docker.checkUpdates')}</button
			>
			<button disabled={p.globalBusy || !p.updatable} onclick={p.askUpdates}
				><Icon name="download" />{t('docker.updateAllCount', {
					count: p.updateApps.length,
				})}</button
			>
			<button disabled={p.globalBusy || p.runCount >= p.containers.length} onclick={p.startAll}
				><Icon name="play" />{t('docker.startAll')}</button
			>
			<button disabled={p.globalBusy || !p.runCount} onclick={() => (p.confirmStopAll = true)}
				><Icon name="stop" />{t('docker.stopAll')}</button
			>
			<button onclick={() => p.open('import')}><Icon name="upload" />{t('apps.import')}</button>
			<SettingRow href="/apps/new" icon="plus" title={t('docker.ownContainer')} />
		</div>
	{:else}
		<!-- 1.46 (§127): the same grouped rows as in a window, stacked. -->
		<ListTools {p} />
		{#if p.shownGroups.length > 0}<AppTable {p} />{:else}<p class="none">
				{t(p.groups.length ? 'docker.noMatch' : 'docker.empty')}
			</p>{/if}
		<Summary {p} />
		<a class="back" href="/apps"><Icon name="plus" size={16} />{t('docker.installApp')}</a>
	{/if}
{/if}

<style>
	.tools,
	.back,
	.service-content,
	.management button {
		display: flex;
		align-items: center;
		gap: 8px;
	}
	.tools .btn {
		min-height: 44px;
		flex: 1;
	}
	.back {
		min-height: 44px;
		text-decoration: none;
		color: var(--text);
		font-weight: 600;
		align-self: flex-start;
	}
	.management button {
		min-height: 56px;
		width: 100%;
		padding: 9px 12px;
		color: var(--text);
		text-decoration: none;
		font: inherit;
		background: none;
		border: none;
		text-align: left;
		cursor: pointer;
	}
	.management > * + *,
	.service + .service {
		border-top: 1px solid var(--nord-line);
	}
	small {
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.service summary {
		cursor: pointer;
		padding: 12px;
		min-height: 48px;
		overflow-wrap: anywhere;
	}
	.service summary small {
		margin-inline-start: 8px;
	}
	.service-content {
		align-items: flex-start;
		flex-direction: column;
		padding: 0 12px 12px;
		overflow-wrap: anywhere;
	}
	.none {
		margin: 12px;
	}
</style>
