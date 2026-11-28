<script lang="ts">
	// 1.43 (owner 28.11.2026: "ganz unten wird dann dieser Kopiervorgang
	// angezeigt … sehr komisch", drafts files-desktop-jobs / files-phone-jobs):
	// the jobs are no longer a block below the list. This is the content of
	// the popover (desktop) or sheet (phone) the jobs pill in the bar opens.
	// Every action of the former panel stays: pause/resume, priority, MB/s
	// limit, cancel, retry, copy missing files, remove the record, open the
	// destination; the long explanations sit behind "Mehr erfahren".
	import type { CopyJob, FileRoot } from '#lib/api.ts';
	import Icon, { type IconName } from '#lib/components/Icon.svelte';
	import { copyErrorKey, isKept, problemKey } from '#lib/copy-problems.ts';
	import { MB, formatBytes } from '#lib/format.ts';
	import { i18n, t } from '#lib/i18n/index.svelte.ts';
	import { transferProblem } from '#lib/transfer-progress.ts';
	import { jobTitle, percent, withErrors, type FileJobs } from './file-jobs.svelte.ts';

	type Props = {
		jobs: FileJobs;
		roots: FileRoot[];
		canRetry: (job: CopyJob) => boolean;
		onopen: (root: string, path: string) => void;
	};
	let { jobs, roots, canRetry, onopen }: Props = $props();

	let box = $state<HTMLElement>();
	/** Removes a record; the focus stays in the list (its button goes away). */
	async function forget(job: CopyJob) {
		await jobs.forget(job);
		box?.focus({ preventScroll: true });
	}
	/** Jobs whose speed editor is open. */
	let rateOpen = $state<Record<string, boolean>>({});

	const count = (n: number) => n.toLocaleString(i18n.locale);
	const rootName = (id: string) => roots.find((r) => r.id === id)?.name ?? id;
	const place = (root: string, dir: string) =>
		[rootName(root), ...dir.split('/').filter(Boolean)].join(' › ');
	const parent = (path: string) => path.split('/').slice(0, -1).join('/');

	const symbol = (job: CopyJob): IconName =>
		job.operation === 'extract'
			? 'archive'
			: job.operation === 'download'
				? 'download'
				: job.move
					? 'forward'
					: 'copy';
	const tone = (job: CopyJob) =>
		job.operation === 'extract'
			? 'orange'
			: job.operation === 'download'
				? 'green'
				: job.move
					? 'indigo'
					: 'blue';
	const stateText = (job: CopyJob) =>
		withErrors(job)
			? t('files.jobState.partial')
			: t(`files.jobState.${job.state}` as 'files.jobState.done');
	function remaining(job: CopyJob, speed: number) {
		const seconds = (job.bytes - job.copied) / speed;
		if (seconds < 3600)
			return t('files.jobRemainingMinutes', { minutes: Math.max(1, Math.ceil(seconds / 60)) });
		return t('files.jobRemainingHours', { hours: Math.max(1, Math.round(seconds / 3600)) });
	}
	const rateText = (job: CopyJob) =>
		(job.rate ?? 0) > 0
			? t('files.jobRateValue', { value: Math.round((job.rate ?? 0) / MB) })
			: t('files.jobRateUnlimited');

	const transferring = $derived(jobs.active.filter((job) => !job.waiting).length);
	const running = $derived(jobs.active.filter((job) => !job.waiting || job.paused).length);
	const waiting = $derived(jobs.active.filter((job) => job.waiting && !job.paused).length);
	const ended = $derived(jobs.jobs.length - jobs.active.length);
	const counts = $derived(
		[
			running
				? running === 1
					? t('files.jobsHead.runningOne')
					: t('files.jobsHead.runningMany', { count: running })
				: '',
			waiting
				? waiting === 1
					? t('files.jobsHead.waitingOne')
					: t('files.jobsHead.waitingMany', { count: waiting })
				: '',
			ended ? t('files.jobsHead.ended', { count: ended }) : '',
		]
			.filter(Boolean)
			.join(' · '),
	);
</script>

<div class="jobs" role="region" aria-labelledby="files-jobs-title" tabindex="-1" bind:this={box}>
	<div class="head">
		<h2 id="files-jobs-title">{t('files.jobs')}</h2>
		{#if counts}<span class="counts">{counts}</span>{/if}
	</div>
	{#if jobs.retryError}<p class="notice-error" role="alert">{jobs.retryError}</p>{/if}
	{#if jobs.pollError}<p class="notice-warn" role="status">{t('files.jobsStale')}</p>{/if}
	{#if transferring > 1}<div class="overall">
			<strong>{t('files.overallProgress', { count: jobs.active.length })}</strong><progress
				max="100"
				value={jobs.totalKnown && jobs.totalBytes > 0
					? Math.min(100, (100 * jobs.totalCopied) / jobs.totalBytes)
					: undefined}
				aria-label={t('files.overallProgress', { count: jobs.active.length })}
			></progress><span
				>{formatBytes(jobs.totalCopied)} / {jobs.totalKnown
					? formatBytes(jobs.totalBytes)
					: t('files.totalPending')}{#if jobs.overallSpeed > 0}
					{' · '}{formatBytes(jobs.overallSpeed)}/s{/if}</span
			>
		</div>{/if}
	{#each jobs.jobs as job (job.id)}
		{@const speed = jobs.samples[job.id]?.speed ?? 0}
		<div class="job" class:quiet={job.state === 'running' && job.waiting && !job.paused}>
			<div class="title">
				<span class="tile {tone(job)}" aria-hidden="true"
					><Icon name={symbol(job)} size={18} fill /></span
				>
				<div class="what">
					<strong>{jobTitle(job)}</strong>
					<span class="route"
						>{#if job.from && !job.operation}<span class="sr-only">{t('files.jobFrom')}</span
							>{place(job.from, parent(job.names[0] ?? ''))} <span aria-hidden="true">→</span>
						{/if}<span class="sr-only">{t('files.jobTo')}</span>{place(job.to, job.dir)}</span
					>
				</div>
				{#if job.state !== 'running'}<span
						class="chip"
						class:chip-warn={withErrors(job) || job.state === 'failed'}>{stateText(job)}</span
					>{:else if job.paused}<span class="chip">{t('files.transferPaused')}</span>{/if}
			</div>
			{#if job.state === 'running' && job.waiting && !job.paused}
				<p class="line">{t('files.jobWaitingText')}</p>
			{:else}
				<progress
					value={job.bytes > 0 || job.state !== 'running' ? percent(job) : undefined}
					max="100"
					aria-label={jobTitle(job)}
				></progress>
				<p class="line">
					{#if job.operation === 'download'}{t('files.jobBytes', {
							done: formatBytes(job.copied),
							total: job.bytes > 0 ? formatBytes(job.bytes) : t('files.urlSizeUnknown'),
						})} · <span class="mono">{job.names[0]}</span>{:else}{t('files.jobBytes', {
							done: formatBytes(job.copied),
							total: formatBytes(job.bytes),
						})} · {t('files.jobFiles', { done: count(job.done), files: count(job.files) })}{/if}
				</p>
				{#if job.state === 'running' && !job.paused && !job.planning}<p class="line">
						{#if speed > 0}{formatBytes(speed)}/s{#if job.bytes > job.copied}
								{' · '}{remaining(job, speed)}{/if}{:else}{t('files.speedPending')}{/if}
					</p>{/if}
				{#if job.state === 'running' && job.current}<p class="line mono current">
						{job.current}
					</p>{/if}
			{/if}
			{#if job.state === 'running' && job.planning}<p class="line" role="status">
					{t('files.jobPlanning')}
				</p>{/if}
			{#if job.state === 'running' && job.paused}<p class="line">{t('files.jobPausedText')}</p>{/if}
			{#if (job.identical ?? 0) > 0}<p class="line">
					{t('files.jobIdentical', { count: job.identical ?? 0 })}
				</p>{/if}
			{#if job.state === 'running'}
				<div class="controls">
					{#if !job.operation}
						<button
							type="button"
							class="btn"
							disabled={!!jobs.controlling || (!!job.paused && !canRetry(job))}
							onclick={() => jobs.control(job, { paused: !job.paused })}
							><Icon name={job.paused ? 'play' : 'pause'} size={16} />{t(
								job.paused ? 'files.transferResume' : 'files.transferPause',
							)}</button
						>
						<label class="btn pill-select"
							><span>{t('files.jobPriorityShort')}</span>
							<select
								aria-label={t('files.transferPriority')}
								disabled={!!jobs.controlling}
								value={String(job.priority ?? 0)}
								onchange={(e) => jobs.control(job, { priority: Number(e.currentTarget.value) })}
								><option value="0">{t('files.priorityNormal')}</option><option value="1"
									>{t('files.priorityHigh')}</option
								><option value="2">{t('files.priorityFirst')}</option></select
							><Icon name="chevronDown" size={14} /></label
						>
						<button
							type="button"
							class="btn"
							aria-expanded={!!rateOpen[job.id]}
							onclick={() => (rateOpen = { ...rateOpen, [job.id]: !rateOpen[job.id] })}
							>{t('files.jobRate', { rate: rateText(job) })}<Icon
								name={rateOpen[job.id] ? 'chevronUp' : 'chevronDown'}
								size={14}
							/></button
						>
					{/if}
					<button type="button" class="btn cancel" onclick={() => jobs.cancel(job)}
						>{t('common.cancel')}</button
					>
				</div>
				{#if !job.operation && rateOpen[job.id]}
					<div class="rate">
						<label
							>{t('files.transferRate')}
							<input
								class="field"
								aria-label={t('files.transferRate')}
								disabled={!!jobs.controlling}
								type="number"
								min="0"
								max="1073"
								step="1"
								value={Math.round((job.rate ?? 0) / MB)}
								onchange={(e) => {
									if (e.currentTarget.checkValidity())
										jobs.control(job, { rate: Number(e.currentTarget.value) * MB });
								}}
							/></label
						>
						<p class="line">{t('files.jobRateHint')}</p>
					</div>
				{/if}
			{/if}
			{#if job.problems?.length}
				<details class="problems" open={job.problems.length <= 5}>
					<summary
						>{t('files.problemSummary', {
							failed: job.failed ?? 0,
							kept: job.kept ?? 0,
						})}</summary
					>
					<ul>
						{#each job.problems as problem, index (index)}<li class:kept={isKept(problem.code)}>
								<span class="mono">{problem.path}</span><span>{t(problemKey(problem.code))}</span>
							</li>{/each}
					</ul>
					{#if (job.failed ?? 0) + (job.kept ?? 0) > job.problems.length}<p class="line">
							{t('files.problemsMore', {
								count: (job.failed ?? 0) + (job.kept ?? 0) - job.problems.length,
							})}
						</p>{/if}
				</details>
			{/if}
			{#if job.error}<div class="notice-warn">
					<strong
						>{copyErrorKey(job.errorCode)
							? t(copyErrorKey(job.errorCode) as 'files.copyError.other')
							: t(`files.transferProblem.${transferProblem(job.error)}`)}</strong
					>{#if job.current}<p class="mono">{job.current}</p>{/if}
					<details>
						<summary>{t('files.technicalDetails')}</summary>
						<p>{job.error}</p>
					</details>
				</div>{/if}
			{#if job.durable}<p class="line">{t('ops.durable')}</p>{/if}
			{#if job.blocked}<p class="notice-warn">{t('ops.transferBlocked')}</p>{/if}
			{#if job.state !== 'running'}
				<div class="controls">
					{#if job.retryable}<button
							type="button"
							class="btn"
							disabled={jobs.retrying !== '' || !canRetry(job)}
							onclick={() => jobs.retry(job)}
							>{t(withErrors(job) ? 'files.retryFailed' : 'files.retryRemaining')}</button
						>{/if}
					{#if job.rebooted && !job.operation && !job.blocked}<button
							type="button"
							class="btn"
							disabled={jobs.retrying !== '' || !canRetry(job)}
							onclick={() => jobs.copyMissing(job)}>{t('files.copyMissing')}</button
						>{/if}
					<button type="button" class="btn" onclick={() => onopen(job.to, job.dir)}
						>{t('files.openDestination')}</button
					>
					<button type="button" class="btn" disabled={!!jobs.retrying} onclick={() => forget(job)}
						>{t('ops.forget')}</button
					>
				</div>
			{/if}
		</div>
	{/each}
	<p class="foot"><Icon name="info" size={15} /><span>{t('files.jobsKeepRunning')}</span></p>
	<details class="more">
		<summary>{t('files.jobsMore')}</summary>
		<p>{t('files.queueHint')}</p>
		<p>{t('files.jobsForgetInfo')}</p>
		{#if jobs.jobs.some((job) => job.retryable)}<p>{t('files.retryHint')}</p>{/if}
		{#if jobs.jobs.some((job) => job.rebooted && job.state !== 'running')}<p>
				{t('files.rebootedHint')}
			</p>{/if}
	</details>
	{#if ended > 0}<button
			type="button"
			class="btn clear"
			disabled={!!jobs.retrying}
			onclick={jobs.clearFinished}>{t('files.clearFinishedJobs')}</button
		>{/if}
</div>

<style>
	.jobs:focus {
		outline: none;
	}
	.jobs {
		display: flex;
		flex-direction: column;
		gap: var(--space-2-5);
		min-width: 0;
	}
	.head {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		justify-content: space-between;
		gap: var(--space-1) var(--space-3);
		padding: 0 var(--space-1);
	}
	h2 {
		margin: 0;
		font-size: var(--text-lg);
		font-weight: 650;
	}
	.counts {
		color: var(--muted);
		font-size: var(--text-sm);
	}
	p {
		margin: 0;
	}
	.overall {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		padding: 0 var(--space-1);
		font-size: var(--text-sm);
	}
	.job {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		padding: var(--space-3) var(--space-3-5, 14px);
		background: var(--ios-row);
		border-radius: var(--ios-radius);
		min-width: 0;
	}
	.title {
		display: flex;
		align-items: flex-start;
		gap: var(--space-3);
	}
	.tile {
		display: inline-grid;
		place-items: center;
		flex: none;
		width: 34px;
		height: 34px;
		border-radius: 9px;
		color: #fff;
		background-image: linear-gradient(180deg, rgb(255 255 255 / 0.25), rgb(0 0 0 / 0.1));
	}
	.tile.blue {
		background-color: #2f7ff0;
	}
	.tile.indigo {
		background-color: #6366c9;
	}
	.tile.orange {
		background-color: #d9771f;
	}
	.tile.green {
		background-color: #2f9e57;
	}
	.what {
		flex: 1 1 auto;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 2px;
	}
	.what strong,
	.route {
		overflow-wrap: break-word;
	}
	/* On the card (a tint over the popover's glass) the muted text is drawn a
	   little toward the text colour, so it keeps 4.5:1 in the light theme too. */
	.route,
	.line {
		color: color-mix(in srgb, var(--muted) 75%, var(--text));
		font-size: var(--text-sm);
		overflow-wrap: break-word;
	}
	.current {
		overflow-wrap: anywhere;
	}
	.chip {
		flex: none;
	}
	.chip-warn {
		background: var(--warn-bg);
		border: 1px solid var(--warn-border);
		color: var(--warn-text);
	}
	progress {
		width: 100%;
		height: 6px;
		accent-color: var(--accent);
		border-radius: 3px;
	}
	.controls {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	.controls .btn {
		gap: var(--space-1-5);
	}
	.cancel {
		margin-left: auto;
		color: var(--error-text);
	}
	.pill-select {
		position: relative;
		cursor: pointer;
	}
	.pill-select select {
		appearance: none;
		border: 0;
		background: transparent;
		color: inherit;
		font: inherit;
		font-weight: 500;
		padding: 0 var(--space-1) 0 0;
		cursor: pointer;
	}
	.pill-select:focus-within {
		box-shadow: inset 0 0 0 1.5px color-mix(in srgb, var(--text) 45%, transparent);
	}
	.pill-select select:focus {
		outline: none;
	}
	.rate {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
	}
	.rate label {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
		font-size: var(--text-base);
	}
	.rate input {
		width: 6rem;
	}
	.problems summary,
	.more summary {
		cursor: pointer;
		font-weight: 600;
	}
	.problems ul {
		list-style: none;
		margin: var(--space-2) 0 0;
		padding: 0;
		max-height: 16rem;
		overflow: auto;
	}
	.problems li {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-3);
		padding: var(--space-1) 0;
		border-top: 1px solid var(--ios-sep);
		font-size: var(--text-sm);
	}
	.problems li .mono {
		overflow-wrap: anywhere;
	}
	.problems li.kept span:last-child {
		color: var(--muted);
	}
	.foot {
		display: flex;
		align-items: flex-start;
		gap: var(--space-1-5);
		padding: 0 var(--space-1);
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.foot :global(svg) {
		flex: none;
		margin-top: 2px;
	}
	.more {
		padding: 0 var(--space-1);
		font-size: var(--text-sm);
	}
	.more p {
		margin-top: var(--space-1-5);
		color: var(--muted);
	}
	.clear {
		align-self: flex-start;
	}
</style>
