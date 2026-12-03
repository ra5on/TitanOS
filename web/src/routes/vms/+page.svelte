<script lang="ts">
	import BackendDetail from '#lib/components/BackendDetail.svelte';
	// VMs: the list on the left, the chosen VM on the right with the tabs
	// Overview, Screen and Snapshots.
	import AdoptDialog from './AdoptDialog.svelte';
	import StatusBar from '#lib/components/explorer/StatusBar.svelte';
	import CloneDialog from './CloneDialog.svelte';
	import DangerZone from '#lib/components/DangerZone.svelte';
	import Dialog from '#lib/components/Dialog.svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import PageHead from '#lib/components/PageHead.svelte';
	import TasksPanel from '#lib/components/TasksPanel.svelte';
	import type { VM } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { storage } from '#lib/storage.svelte.ts';
	import { vmLabel } from '#lib/vm-name.ts';
	import { formatBytes } from '#lib/format.ts';
	import { VNC_HEIGHT } from '#lib/vnc-size.ts';
	import { goto } from '$app/navigation';
	import { inWindow } from '#lib/desktop/frame.ts';
	import Overview from './Overview.svelte';
	import ScreenToolbar from './ScreenToolbar.svelte';
	import Snapshots from './Snapshots.svelte';
	import VmActionDialog from './VmActionDialog.svelte';
	import VmHeader from './VmHeader.svelte';
	import VmList from './VmList.svelte';
	import VmRowMenu from './VmRowMenu.svelte';
	import VmXmlDialog from './VmXmlDialog.svelte';
	import VncScreen from './VncScreen.svelte';
	import VncKeyBar from './VncKeyBar.svelte';
	import { noticeClass } from './vm-page.ts';
	import { registerVmsMenu } from './vms-menu.ts';
	import { VmsPage } from './vms-page.svelte.ts';

	// State and actions live in vms-page.svelte.ts.
	const p = new VmsPage();
	const status = $derived(p.status);
	const current = $derived(p.current);
	registerVmsMenu(p);
</script>

<svelte:document
	onfullscreenchange={() => (p.size.fullscreen = document.fullscreenElement === p.size.frame)}
/>
<!-- The corner belongs to the frame itself; clicks into the picture land on noVNC's canvas. -->
<svelte:window
	onpointerdown={(event) => {
		if (event.target === p.size.frame) p.size.dragStart();
	}}
	onpointerup={p.size.dragEnd}
/>

{#if !status && p.error}
	<div class="notice-error" role="alert">
		<div class="notice-line">
			<span class="notice-text">{p.error.text}</span>
			<button type="button" class="btn small" disabled={p.refreshing} onclick={p.load}
				>{t('common.retry')}</button
			>
		</div>
		{#if p.error.detail}<pre>{p.error.detail}</pre>{/if}
	</div>
{:else if !status}
	<p class="muted loading" role="status">{t('common.loading')}</p>
{/if}
{#if status && p.refreshError}
	<div class="notice-warn" role="alert">
		<div class="notice-line">
			<span class="notice-text"
				>{p.refreshError}
				{t('vms.stale', { time: new Date(p.lastRefresh).toLocaleTimeString() })}</span
			>
			<button type="button" class="btn small" disabled={p.refreshing} onclick={p.load}
				>{t('common.retry')}</button
			>
		</div>
	</div>
{/if}

{#if status && p.vms.length === 0}
	{#if !status.kvm}<p class="notice-warn" role="status">{t('vms.noKvm')}</p>{/if}
	<PageHead title={t('vms.title')}>
		{#snippet actions()}
			<a class="btn" href="/vms/media">{t('media.title')}</a>
			<button type="button" class="btn" onclick={() => (p.adopting = true)}
				>{t('vms.adopt.open')}</button
			>
			<TasksPanel compact />
			<a class="btn btn-primary" href="/vms/new">{t('vms.create')}</a>
		{/snippet}
	</PageHead>
	<EmptyState title={t('vms.empty')} />
{:else if status && current}
	<div class="vm-page">
		<!-- 1.44 (§127): the head with tile, name, state and the actions as pills;
		     in a window the title bar names the VM, the page shows it large. -->
		<PageHead
			title={vmLabel(current)}
			id="vm-title"
			section={p.tab === 'snapshots'
				? t('snapshots.title')
				: p.tab === 'schedule'
					? t('vms.sched.title')
					: undefined}
		/>
		<VmHeader {p} {current} />
		{#if current.ioError}<p class="notice-error io-error" role="alert">
				{t('vms.ioError')}
				<button type="button" class="btn small" onclick={() => p.act(current, 'resume')}
					>{t('vms.resume')}</button
				>
			</p>{/if}

		{#if p.notices.length}
			<div class="notices">
				{#each p.allNotices ? p.notices : p.notices.slice(0, 1) as notice, index (index)}
					<div
						class={noticeClass[notice.level]}
						role={notice.level === 'error' ? 'alert' : 'status'}
					>
						<div class="notice-line">
							<span class="notice-text">{notice.text}</span>
							{#if notice.repair}<button
									type="button"
									class="btn small"
									onclick={() => {
										p.repairFailed = false;
										p.repairAsked = current;
									}}>{t('vms.backupRecovery.button')}</button
								>{/if}
							{#if notice.retry && p.failures[current.name]?.action}<button
									type="button"
									class="btn small"
									disabled={p.isBusy(current)}
									onclick={() => p.act(current, p.failures[current.name].action)}
									>{t('ui.retry')}</button
								>{/if}
							{#if index === 0 && p.notices.length > 1}
								<button
									type="button"
									class="more-notices"
									aria-expanded={p.allNotices}
									onclick={() => (p.allNotices = !p.allNotices)}
									>{p.allNotices
										? t('vms.noticesLess')
										: t('vms.noticesMore', { count: p.notices.length - 1 })}</button
								>
							{/if}
						</div>
						{#if notice.detail}<pre>{notice.detail}</pre>{/if}
					</div>
				{/each}
			</div>
		{/if}

		{#if p.tab === 'screen'}<div class="command-bar"><ScreenToolbar {p} {current} /></div>{/if}
		<div class="layout">
			{#if !inWindow && (p.sidebar || p.tab !== 'screen')}
				<VmList {p} {current} />
			{/if}

			<section class="main" aria-labelledby="vm-title">
				{#if p.tab === 'overview' || p.tab === 'hardware' || p.tab === 'schedule'}
					<Overview
						bind:this={p.overview}
						part={p.tab}
						host={p.status?.host}
						bridge={!!p.status?.bridge}
						networks={(p.status?.networks ?? []).filter((n) => n.bridge)}
						vm={current}
						history={p.history[current.name] ?? []}
						volumes={storage.status?.volumes ?? []}
						busy={p.isBusy(current)}
						onchanged={p.load}
						snapshotsHref={p.link(current, 'snapshots')}
						scheduleHref={p.link(current, 'schedule')}
					/>
					<!-- Removing stands apart, at the end of the settings. -->
					{#if p.tab !== 'schedule'}<DangerZone
							hint={t(current.state === 'running' ? 'vms.removeStopFirst' : 'vms.removeHint')}
						>
							<button
								type="button"
								class="btn btn-danger"
								disabled={p.isBusy(current) || current.state === 'running'}
								onclick={() => p.open('remove')}>{t('vms.remove')}</button
							>
						</DangerZone>{/if}
				{:else if p.tab === 'snapshots'}
					<Snapshots vm={current} />
				{:else}
					{#if p.size.error}<p class="notice-error" role="alert">
							{t('vms.size.failed')}<BackendDetail text={p.size.error} />
						</p>{/if}
					<!-- PLAN 87: on a touch screen the key bar follows the picture in one box,
					     which can fill the phone ("Bildschirm groß"). -->
					<div class="screen-area" class:touch={p.touch} class:full={p.touchFull}>
						<div
							class="frame"
							style:height={p.size.fullscreen || p.touchFull ? null : `${p.size.fitted}px`}
							style:width={p.size.fullscreen || p.touchFull || p.size.width === null
								? null
								: `${p.size.width}px`}
							style:max-height={p.size.fullscreen || p.touchFull || p.size.room <= 0
								? null
								: `${Math.max(VNC_HEIGHT.min, Math.floor(p.size.room))}px`}
							class:fullscreen={p.size.fullscreen}
							bind:this={p.size.frame}
						>
							{#if current.state === 'running'}
								{#key current.name}
									<VncScreen
										bind:this={p.screen}
										vm={current.name}
										mode={p.mode}
										resizable={current.template === 'linux'}
										onstatus={(phase) => (p.connectionPhase = phase)}
										touch={p.touch}
										pointer={p.pointer}
										bind:mods={p.mods}
										onkeyboard={(open) => (p.keyboard = open)}
									/>
								{/key}
							{/if}
						</div>
						{#if p.touch && current.state === 'running'}
							<VncKeyBar
								screen={p.screen}
								bind:mods={p.mods}
								bind:pointer={p.pointer}
								keyboard={p.keyboard}
								full={p.touchFull}
								onfull={() => (p.touchFull = !p.touchFull)}
							/>
						{/if}
					</div>
					<div class="screen-footer">
						{#if current.state !== 'running'}
							<div class="screen-state">
								<span class="muted">{t('vms.off', { name: vmLabel(current) })}</span><button
									type="button"
									class="btn btn-primary"
									onclick={() => p.act(current, 'start')}
									disabled={p.isBusy(current) || !p.canStart(current)}>{t('vms.startVm')}</button
								>
							</div>
						{:else if p.connectionPhase !== 'connected'}
							<p class="muted hint" role="status">
								{t(
									p.connectionPhase === 'disabled'
										? 'vms.screenDisabled'
										: p.connectionPhase === 'lost'
											? 'vms.screenLost'
											: 'vms.screenConnecting',
								)}
							</p>
						{/if}
						<p class="muted hint">{t('vms.hint')}</p>
					</div>
				{/if}
			</section>
		</div>
	</div>
{/if}

<!-- PLAN 87: on a touch screen the key bar ends the screen tab; the fixed line of
     figures would lie over it, so it stays away while the screen is shown. -->
{#if status && p.vms.length > 0 && !(p.touch && p.tab === 'screen')}
	{@const memory = p.vms
		.filter((vm) => vm.state === 'running')
		.reduce((sum, vm) => sum + vm.memoryMiB, 0)}
	<!-- PLAN 75-19, style W4: the figures in one line at the bottom. -->
	<StatusBar label={t('vms.title')}>
		<span>{t('vms.title')} <b>{p.counts.all}</b></span>
		<span>{t('vms.filter.running')} <b>{p.counts.running}</b></span>
		<span>{t('vms.memoryRunning')} <b>{formatBytes(memory * 1024 * 1024)}</b></span>
	</StatusBar>
{/if}
{#if p.rowMenu}
	{@const vm = p.rowMenu.vm}
	<VmRowMenu
		{vm}
		x={p.rowMenu.x}
		y={p.rowMenu.y}
		busy={p.isBusy(vm)}
		canStart={p.canStart(vm)}
		onclose={() => (p.rowMenu = null)}
		onchoose={(choice) => p.rowAction((vm) => p.rowChoice(vm, choice))}
	/>
{/if}

{#if p.dialog?.kind === 'xml'}
	<VmXmlDialog text={p.dialog.text} onclose={() => (p.dialog = null)} />
{:else if p.dialog && p.dialogVM}
	<VmActionDialog
		kind={p.dialog.kind}
		vm={p.dialogVM}
		onclose={() => (p.dialog = null)}
		onsubmit={p.submit}
	/>
{/if}
{#if p.repairAsked}
	<Dialog
		title={t('vms.backupRecovery.title')}
		locked={p.repairing}
		onclose={() => (p.repairAsked = null)}
	>
		<p>{t('vms.backupRecovery.text')}</p>
		<p class="muted">{t('vms.backupRecovery.confirm')}</p>
		{#if p.repairFailed}<p class="notice-error" role="alert">
				{t('vms.backupRecovery.failed')}
			</p>{/if}
		<div class="dialog-actions">
			<button
				type="button"
				class="btn"
				disabled={p.repairing}
				onclick={() => (p.repairAsked = null)}>{t('common.cancel')}</button
			>
			<button type="button" class="btn btn-primary" disabled={p.repairing} onclick={p.repair}
				>{t(p.repairing ? 'vms.backupRecovery.running' : 'vms.backupRecovery.run')}</button
			>
		</div>
	</Dialog>
{/if}

{#if p.adopting}<AdoptDialog
		onclose={() => (p.adopting = false)}
		onadopted={async (name) => {
			p.adopting = false;
			await p.load();
			goto(`/vms?vm=${encodeURIComponent(name)}`);
		}}
	/>{/if}

{#if p.cloning}<CloneDialog
		source={p.cloning}
		onclose={() => (p.cloning = null)}
		onstarted={() => {
			p.cloning = null;
			p.load();
		}}
	/>{/if}

<style>
	.vm-page {
		width: 100%;
		max-width: 1480px;
		margin: 0 auto;
		display: flex;
		flex-direction: column;
		gap: 14px;
	}
	.command-bar {
		display: flex;
		align-items: center;
		gap: var(--space-5);
		min-height: 48px;
		border-bottom: 1px solid var(--border);
	}
	.layout {
		display: flex;
		flex-wrap: wrap;
		align-items: flex-start;
		gap: var(--space-5);
	}
	.main {
		flex: 999 1 560px;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
	}
	.notices {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.notice-line {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-1-5) var(--space-3);
	}
	.notice-text {
		flex: 1 1 16rem;
	}
	.more-notices {
		padding: 0;
		background: none;
		border: 0;
		color: inherit;
		font: inherit;
		font-size: var(--text-base);
		text-decoration: underline;
		cursor: pointer;
	}
	.btn.small {
		height: 2rem;
		padding: 0 var(--space-2-5);
		font-size: var(--text-base);
	}
	/* Width and height are dragged at the bottom right corner; it is never
	   wider than its column and never taller than the rest of the window
	   (max-height is set from the page). */
	.frame {
		position: relative;
		width: 100%;
		max-width: 100%;
		min-width: min(320px, 100%);
		min-height: 240px;
		background: var(--screen-bg);
		border: 1px solid var(--border);
		border-radius: var(--radius-tile);
		overflow: hidden;
		resize: both;
	}
	/* PLAN 87: picture and key bar in one box; "groß" it fills the phone. */
	.screen-area {
		display: contents;
	}
	.screen-area.touch {
		display: flex;
		flex-direction: column;
		gap: 0;
	}
	.screen-area.touch .frame {
		resize: none;
		border-bottom-left-radius: 0;
		border-bottom-right-radius: 0;
	}
	.screen-area.full {
		position: fixed;
		inset: 0;
		z-index: 60;
		/* 1.81: held sideways the notch is at a side (mobile review). */
		padding: env(safe-area-inset-top) env(safe-area-inset-right) 0 env(safe-area-inset-left);
		background: var(--screen-bg);
	}
	.screen-area.full .frame {
		flex: 1 1 auto;
		min-height: 0;
		border: 0;
		border-radius: 0;
	}
	.frame.fullscreen {
		width: 100%;
		height: 100%;
		max-height: none;
		border: 0;
		border-radius: 0;
		resize: none;
	}
	.hint {
		font-size: var(--text-sm);
	}
	.screen-footer {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.screen-state {
		display: flex;
		align-items: center;
		flex-wrap: wrap;
		gap: var(--space-3);
	}
	pre {
		margin: var(--space-2) 0 0;
		font-family: var(--font-mono);
		font-size: var(--text-sm);
		white-space: pre-wrap;
		word-break: break-word;
	}
	@media (max-width: 1100px) {
		.command-bar {
			flex-wrap: wrap;
			gap: var(--space-2);
		}
	}
</style>
