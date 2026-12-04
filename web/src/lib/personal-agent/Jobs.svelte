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
	} = $props();
	let auditOpen = $state(false);
	let approvalsOpen = $state('');
	// 1.83 (AP G): Überwachung only for owners and administrators.
	const admin = $derived(!!session.data?.user && session.data.user.role !== 'user');
	let lastRun = '';
	$effect(() => {
		if (approvalsRun && approvalsRun !== lastRun) {
			lastRun = approvalsRun;
			approvalsOpen = approvalsRun;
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

<div class="pa-pane">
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
	<Approvals {jobs} {caps} bind:open={approvalsOpen} onselect={select} />
	{#if admin}<Monitor {jobs} />{/if}
	<Tasks {onopen} {taskId} onapprovals={(run) => (approvalsOpen = run)} {jobs} />
	<!-- 1.83 (AP K.1): the audit log, read when opened. -->
	<AuditLog bind:open={auditOpen} />
	<h2 class="pa-jobs-title">{msg('task.jobs')}</h2>
	{#if paused}<p class="pa-status"><Icon name="pause" />{msg('allPaused')}</p>{/if}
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
				>{#if job.status === 'waiting'}<Icon name="lock" />{/if}<Icon name="chevronRight" /></button
			>{/each}
	</div>
</div>
