<script lang="ts">
	import { stepTool } from './sources.ts';
	import Icon from '#lib/components/Icon.svelte';
	import Tasks from './Tasks.svelte';
	import Approvals from './Approvals.svelte';
	import Monitor from './Monitor.svelte';
	import KillSwitch from './KillSwitch.svelte';
	import AuditLog from './AuditLog.svelte';
	import { session } from '#lib/session.svelte.ts';
	import { msg, iconFor, jobTitle } from './labels.ts';
	import type { Capability, Job, JobStatus, KillState } from './api.ts';
	import type { IconName } from '#lib/components/Icon.svelte';
	import { t, type MessageKey } from '#lib/i18n/index.svelte.ts';
	let {
		jobs,
		caps,
		paused,
		select,
		toggle,
		pending,
		onopen,
		taskId,
		approvalsRun,
		kill,
		onrefresh,
		monitorLink,
	}: {
		jobs: Job[];
		caps: Capability[];
		paused: boolean;
		pending: boolean;
		select: (j: Job) => void;
		toggle: () => void;
		/** Opens the chat of a task run (1.55). */
		onopen?: (chatId: string) => void;
		taskId?: string;
		/** 1.83 (AP E.3): the run whose approvals to show (/agent?approvals=<run>). */
		approvalsRun?: string;
		/** 1.83 (AP K.5): the emergency stop (Settings.kill). */
		kill?: KillState;
		/** Reads the state again after the stop or its lifting. */
		onrefresh?: () => void;
		/** 1.83 (AP G/M): /agent?monitor=… (an alarm's push) opens Überwachung. */
		monitorLink?: string;
	} = $props();
	let auditOpen = $state(false);
	let approvalsOpen = $state('');
	// 1.83 (AP G): Überwachung only for owners and administrators.
	const admin = $derived(!!session.data?.user && session.data.user.role !== 'user');
	// 1.83 (AP M): Aufträge in sections – Geplant (with the run history of each
	// task), Freigaben, Überwachung, Protokoll and all jobs; the emergency stop
	// stays above them. Every section stays mounted (hidden when not chosen),
	// so the counts keep coming and a link can open its card at once.
	type Section = 'tasks' | 'approvals' | 'monitor' | 'audit' | 'jobs';
	let section = $state<Section>('tasks');
	let pendingCount = $state(0),
		firingCount = $state(0);
	const sections = $derived(
		(
			[
				{ id: 'tasks', icon: 'clock', label: msg('section.tasks'), count: 0 },
				{ id: 'approvals', icon: 'lock', label: msg('approvals.title'), count: pendingCount },
				{ id: 'monitor', icon: 'heartbeat', label: msg('monitor.title'), count: firingCount },
				{ id: 'audit', icon: 'shield', label: msg('audit.title'), count: 0 },
				{ id: 'jobs', icon: 'list', label: msg('task.jobs'), count: 0 },
			] as { id: Section; icon: IconName; label: string; count: number }[]
		).filter((s) => s.id !== 'monitor' || admin),
	);
	function choose(id: Section) {
		section = id;
		if (id === 'audit') auditOpen = true;
	}
	let lastRun = '';
	$effect(() => {
		if (approvalsRun && approvalsRun !== lastRun) {
			lastRun = approvalsRun;
			approvalsOpen = approvalsRun;
		}
	});
	// A card that opens (from a link or from a task) shows its section, else
	// the dialog would sit in a hidden part of the page.
	$effect(() => {
		if (approvalsOpen) section = 'approvals';
	});
	let lastMonitor = '';
	$effect(() => {
		if (monitorLink && monitorLink !== lastMonitor && admin) {
			lastMonitor = monitorLink;
			section = 'monitor';
		}
	});
	let lastTask = '';
	$effect(() => {
		if (taskId && taskId !== lastTask) {
			lastTask = taskId;
			section = 'tasks';
		}
	});
	const filters: ('all' | JobStatus)[] = [
		'all',
		'running',
		'waiting',
		'planned',
		'done',
		'paused',
		'failed',
		'canceled',
	];
	let filter = $state<(typeof filters)[number]>('all');
	const rows = $derived(jobs.filter((j) => filter === 'all' || j.status === filter).toReversed());
</script>

<div class="pa-pane pa-jobs">
	<div class="pa-title-row">
		<h1>{msg('jobs')}</h1>
		<button
			class="pa-icon"
			disabled={pending || !!kill}
			aria-label={msg(paused ? 'continueAll' : 'pauseAll')}
			title={kill ? msg('kill.pausedByKill') : msg(paused ? 'continueAll' : 'pauseAll')}
			onclick={toggle}><Icon name={paused ? 'play' : 'pause'} /></button
		>
	</div>
	<!-- 1.83 (AP K.5): Not-Aus; lifting it is a button of its own. -->
	<KillSwitch {kill} onchange={onrefresh} />
	{#if paused}<p class="pa-status"><Icon name="pause" />{msg('allPaused')}</p>{/if}
	<div class="pa-sections" role="tablist" aria-label={msg('section.label')}>
		{#each sections as s (s.id)}<button
				type="button"
				role="tab"
				id={'pa-section-' + s.id}
				aria-selected={section === s.id}
				aria-controls={'pa-panel-' + s.id}
				data-section={s.id}
				onclick={() => choose(s.id)}
				><Icon name={s.icon} size={16} /><span>{s.label}</span>{#if s.count}<small
						class="pa-section-count"
						aria-label={t(
							(s.id === 'approvals' ? 'pa.approvals.count' : 'pa.monitor.firingN') as MessageKey,
							{ n: s.count },
						)}>{s.count}</small
					>{/if}</button
			>{/each}
	</div>
	<div
		id="pa-panel-tasks"
		role="tabpanel"
		aria-labelledby="pa-section-tasks"
		hidden={section !== 'tasks'}
	>
		<Tasks {onopen} {taskId} onapprovals={(run) => (approvalsOpen = run)} {jobs} />
	</div>
	<div
		id="pa-panel-approvals"
		role="tabpanel"
		aria-labelledby="pa-section-approvals"
		hidden={section !== 'approvals'}
	>
		<Approvals {jobs} {caps} bind:open={approvalsOpen} bind:pendingCount onselect={select} />
	</div>
	{#if admin}<div
			id="pa-panel-monitor"
			role="tabpanel"
			aria-labelledby="pa-section-monitor"
			hidden={section !== 'monitor'}
		>
			<Monitor {jobs} bind:firingCount />
		</div>{/if}
	<div
		id="pa-panel-audit"
		role="tabpanel"
		aria-labelledby="pa-section-audit"
		hidden={section !== 'audit'}
	>
		<!-- 1.83 (AP K.1): the audit log, read when opened. -->
		<AuditLog bind:open={auditOpen} />
	</div>
	<div
		id="pa-panel-jobs"
		role="tabpanel"
		aria-labelledby="pa-section-jobs"
		hidden={section !== 'jobs'}
	>
		<div class="pa-filterbar" aria-label={msg('status')}>
			{#each filters as f (f)}<button aria-pressed={f === filter} onclick={() => (filter = f)}
					>{msg(f)}</button
				>{/each}
		</div>
		{#if !rows.length}<p class="pa-muted">{msg('noneJobs')}</p>{/if}
		<div class="pa-row-list">
			{#each rows as job (job.id)}<button class="pa-row" onclick={() => select(job)}
					><i><Icon name={iconFor(stepTool(job))} /></i><span
						><b>{jobTitle(job, caps)}</b><small
							>{msg(job.status)}{job.status === 'planned' && job.request.runAt
								? ' · ' + new Date(job.request.runAt).toLocaleString()
								: ''}</small
						></span
					>{#if job.status === 'waiting'}<Icon name="lock" />{/if}<Icon
						name="chevronRight"
					/></button
				>{/each}
		</div>
	</div>
</div>

<style>
	/* 1.83 (AP M): the sections of Aufträge. They wrap instead of being cut,
	   the chosen one is marked by its fill and aria-selected, a count is a
	   number with its words for screen readers. */
	.pa-sections {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
		margin-block: 4px 2px;
	}
	.pa-sections button {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		min-height: 36px;
		padding: 6px 12px;
		border: 1px solid var(--pa-line);
		border-radius: 999px;
		overflow-wrap: anywhere;
	}
	.pa-sections button[aria-selected='true'] {
		background: var(--pa-button);
		font-weight: 600;
		border-color: var(--pa-accent);
	}
	.pa-section-count {
		display: inline-block;
		min-width: 1.4em;
		padding: 0 0.4em;
		border-radius: 999px;
		background: var(--pa-accent);
		color: var(--pa-on-accent, var(--pa-background));
		font-size: 0.75em;
		font-weight: 600;
		text-align: center;
	}
	[role='tabpanel'] {
		display: grid;
		gap: 12px;
		min-width: 0;
	}
	[role='tabpanel'][hidden] {
		display: none;
	}
	/* The tab names the section and carries its count; the section's own
	   heading would say it twice (the panel is labelled by its tab). */
	[role='tabpanel'] :global(.pa-approvals > .pa-title-row),
	[role='tabpanel'] :global(.pa-monitor > .pa-title-row),
	[role='tabpanel'] :global(.pa-audit > summary) {
		display: none;
	}
</style>
