<script lang="ts">
	// 1.83 (AP D): the runs of one scheduled task – history with trigger,
	// status (text and symbol), duration and reason, a run's steps and tool
	// calls in the style of the job detail, "Erneut ausführen", the time
	// limit and retries of the task, and "Gesehen" for a failure or an
	// automatic pause. Retried and cancelled runs are marked as such.
	import { onMount } from 'svelte';
	import Icon from '#lib/components/Icon.svelte';
	import Dialog from '#lib/components/Dialog.svelte';
	import { apiErrorText, t, type MessageKey } from '#lib/i18n/index.svelte.ts';
	import {
		listTaskRuns,
		getTaskRun,
		cancelTaskRun,
		ackTask,
		changeTask,
		runTask,
		resumeRun,
		RISK_CLASSES,
		type RunDetail,
		type RunRecord,
		type Task,
	} from './api.ts';
	import { msg, runFailure, runIcon, runStatus, runTrigger, taskState } from './labels.ts';
	let {
		task,
		onclose,
		onchanged,
		onopen,
	}: {
		task: Task;
		onclose: () => void;
		onchanged?: () => void | Promise<void>;
		onopen?: (chatId: string) => void;
	} = $props();
	let runs = $state<RunRecord[]>([]),
		detail = $state<RunDetail | null>(null),
		error = $state(''),
		busy = $state(false),
		loaded = $state(false);
	// The limits as the form edits them; empty is the default.
	let minutes = $state(15),
		retries = $state(3),
		pauseAfter = $state(3),
		// 1.83 (AP E.12): no new run while approvals are open.
		waitForApprovals = $state(false),
		// 1.83 (AP E.6): the Allow list, one entry per line.
		allow = $state('');
	$effect.pre(() => {
		// 1.83 (AP F.3): a task about mail has 20 minutes by default.
		minutes = task.limits?.minutes || task.defaultMinutes || 15;
		retries = task.limits?.retries ?? 3;
		pauseAfter = task.limits?.pauseAfter || 3;
		allow = (task.allow ?? []).join('\n');
		waitForApprovals = !!task.waitForApprovals;
	});
	async function load() {
		try {
			const list = await listTaskRuns(task.id);
			runs = Array.isArray(list) ? list : [];
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			loaded = true;
		}
	}
	onMount(() => void load());
	function when(value?: string): string {
		if (!value) return '';
		const options: Intl.DateTimeFormatOptions = {
			day: 'numeric',
			month: 'numeric',
			year: 'numeric',
			hour: '2-digit',
			minute: '2-digit',
		};
		try {
			if (task.zone)
				return new Date(value).toLocaleString(undefined, { ...options, timeZone: task.zone });
		} catch {
			// an unknown zone: the browser's
		}
		return new Date(value).toLocaleString(undefined, options);
	}
	function duration(run: RunRecord): string {
		if (!run.started || !run.ended) return '';
		const ms = Date.parse(run.ended) - Date.parse(run.started);
		if (!(ms >= 0)) return '';
		const s = Math.round(ms / 1000);
		return s < 60
			? t('pa.run.seconds' as MessageKey, { n: s })
			: t('pa.run.minutes' as MessageKey, { n: Math.round(s / 60) });
	}
	async function open(run: RunRecord) {
		error = '';
		try {
			detail = await getTaskRun(task.id, run.id);
		} catch (e) {
			error = apiErrorText(e);
		}
	}
	async function act(
		what: 'run' | 'ack' | 'save' | 'cancel' | 'allow' | 'resume',
		run?: RunRecord,
	) {
		if (busy) return;
		busy = true;
		error = '';
		try {
			if (what === 'run') {
				await runTask(task.id);
			} else if (what === 'resume' && task.resumeRun) {
				await resumeRun(task.resumeRun);
			} else if (what === 'ack') {
				await ackTask(task.id);
			} else if (what === 'cancel' && run) {
				await cancelTaskRun(task.id, run.id);
				if (detail?.id === run.id) detail = await getTaskRun(task.id, run.id);
			} else if (what === 'allow') {
				await changeTask(task.id, {
					allow: allow
						.split('\n')
						.map((line) => line.trim())
						.filter(Boolean),
				});
			} else if (what === 'save') {
				if (waitForApprovals !== !!task.waitForApprovals)
					await changeTask(task.id, { waitForApprovals });
				await changeTask(task.id, {
					limits: {
						minutes: minutes === (task.defaultMinutes || 15) ? undefined : minutes,
						retries: retries === 3 ? undefined : retries,
						pauseAfter: pauseAfter === 3 ? undefined : pauseAfter,
						rounds: task.limits?.rounds,
						calls: task.limits?.calls,
						backoff: task.limits?.backoff,
					},
				});
			}
			await Promise.all([load(), onchanged?.()]);
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = false;
		}
	}
	const stepLabel = (s: string) => msg('run.step.' + s);
</script>

<Dialog title={task.title} wide locked={busy} {onclose}>
	<div class="pa-runs">
		<p class="pa-status">
			<Icon name={runIcon(task.state === 'idle' ? 'done' : (task.state ?? 'done'))} />{msg(
				'run.state',
			)}: {task.state === 'waiting_approval' && task.approvals
				? t('pa.task.state.waitingN' as MessageKey, { n: task.approvals })
				: taskState(task.state) || taskState('idle')}
		</p>
		{#if task.escalation}
			<div class="pa-warning pa-runs-escalation" role="status">
				<Icon name="warning" />
				<span
					>{task.escalation.paused
						? t('pa.run.pausedAfter' as MessageKey, { n: task.failures ?? 0 })
						: msg('run.failedNotice')}
					{runFailure(task.escalation.error)}</span
				>
				<button class="pa-button" disabled={busy} onclick={() => act('ack')}
					><Icon name="eye" />{msg('run.ack')}</button
				>
			</div>
		{/if}
		{#if error}<p class="pa-warning" role="alert">{error}</p>{/if}
		<div class="pa-runs-actions">
			<button class="pa-button" disabled={busy} onclick={() => act('run')}
				><Icon name="repeat" />{msg('run.again')}</button
			>
			{#if task.resumeRun}<button class="pa-button" disabled={busy} onclick={() => act('resume')}
					><Icon name="forward" />{msg('approvals.resumeNow')}</button
				>{/if}
			{#if task.chatId}<button
					class="pa-button"
					onclick={() => task.chatId && onopen?.(task.chatId)}
					><Icon name="chat" />{msg('run.openChat')}</button
				>{/if}
		</div>
		<details class="pa-runs-settings">
			<summary>{msg('run.settings')}</summary>
			<form
				onsubmit={(e) => {
					e.preventDefault();
					void act('save');
				}}
			>
				<label
					>{msg('run.timeLimit')}<input
						class="field"
						type="number"
						min="1"
						max="60"
						required
						bind:value={minutes}
					/></label
				>
				<label
					>{msg('run.retries')}<select class="field" bind:value={retries}
						>{#each [0, 1, 2, 3] as n (n)}<option value={n}
								>{n === 0
									? msg('run.retriesNone')
									: t('pa.run.retriesN' as MessageKey, { n })}</option
							>{/each}</select
					></label
				>
				<label
					>{msg('run.pauseAfter')}<input
						class="field"
						type="number"
						min="1"
						max="10"
						required
						bind:value={pauseAfter}
					/></label
				>
				<label class="check"
					><input type="checkbox" bind:checked={waitForApprovals} />{msg(
						'approvals.waitFor',
					)}</label
				>
				<p class="hint">{msg('approvals.waitForHint')}</p>
				<p class="hint">{msg('run.settingsHint')}</p>
				<button class="pa-button" type="submit" disabled={busy}>{msg('save')}</button>
			</form>
		</details>
		{#if task.autonomy}<details class="pa-runs-settings pa-autonomy">
				<summary>{msg('autonomy.title')}</summary>
				<p class="pa-status" role="status">
					<Icon name={task.autonomy.enabled ? 'check' : 'pause'} size={14} />{msg(
						task.autonomy.enabled ? 'autonomy.on' : 'autonomy.off',
					)}
				</p>
				<ul class="pa-autonomy-classes">
					{#each RISK_CLASSES as c (c)}<li>
							<b>{msg('unattended.class.' + c)}</b>
							<small
								>{msg('unattended.inRun')}: {msg(task.autonomy.classes[c])} · {msg(
									'unattended.afterForeign',
								)}: {msg(task.autonomy.foreign[c])}{#if task.autonomy.fallback?.includes(c)}
									({msg('autonomy.fallback')}){/if}</small
							>
						</li>{/each}
				</ul>
				<p class="hint">{msg('autonomy.where')}</p>
				<form
					onsubmit={(e) => {
						e.preventDefault();
						void act('allow');
					}}
				>
					<label
						>{msg('autonomy.allow')}<textarea
							class="field"
							rows="4"
							spellcheck="false"
							autocomplete="off"
							placeholder={'anna@example.org\n@firma.example\nhttps://docs.example/'}
							bind:value={allow}></textarea></label
					>
					<p class="hint">{msg('autonomy.allowHint')}</p>
					<button class="pa-button" type="submit" disabled={busy}>{msg('save')}</button>
				</form>
			</details>{/if}
		<h3>{msg('run.history')}</h3>
		{#if loaded && !runs.length}<p class="pa-muted">{msg('run.none')}</p>{/if}
		<ul class="pa-run-list">
			{#each runs as run (run.id)}<li class:selected={detail?.id === run.id}>
					<button class="pa-run-main" onclick={() => open(run)}>
						<Icon name={runIcon(run.status)} />
						<span>
							<b>{runStatus(run.status)}</b>
							<small
								>{when(run.started || run.queued)} · {runTrigger(
									run.trigger,
								)}{#if duration(run)}{' · '}{duration(run)}{/if}</small
							>
							{#if run.attempt > 1}<small class="pa-run-tag"
									><Icon name="refresh" size={12} />{t('pa.run.attempt' as MessageKey, {
										n: run.attempt,
									})}</small
								>{/if}
							{#if run.trigger === 'resume' && run.approvalResume}<small class="pa-run-tag"
									><Icon name="lock" size={12} />{t('pa.run.resumedApprovals' as MessageKey, {
										n: run.approvalResume,
									})}</small
								>{:else if run.trigger === 'resume'}<small class="pa-run-tag"
									><Icon name="repeat" size={12} />{t('pa.run.resumed' as MessageKey, {
										n: run.resumeCount ?? 1,
									})}</small
								>{/if}
							{#if run.approvals?.length}<small class="pa-run-tag"
									><Icon name="lock" size={12} />{t('pa.run.approvals' as MessageKey, {
										n: run.approvals.length,
									})}</small
								>{/if}
							{#if run.resumeDue}<small>{msg('approvals.resumeDue')}</small>{/if}
							{#if run.recovered}<small class="pa-run-tag"
									><Icon name="restart" size={12} />{msg('run.recovered')}</small
								>{/if}
							{#if run.status === 'running' && run.retryAt && !run.started}<small
									>{t('pa.run.retryAt' as MessageKey, { time: when(run.retryAt) })}</small
								>{/if}
							{#if run.error}<small>{runFailure(run.error)}</small>{/if}
						</span>
					</button>
					{#if !run.ended}<button
							class="pa-icon"
							disabled={busy}
							aria-label={msg('run.cancel')}
							title={msg('run.cancel')}
							onclick={() => act('cancel', run)}><Icon name="stop" /></button
						>{/if}
				</li>{/each}
		</ul>
		{#if detail}
			<article class="pa-detail pa-run-detail" aria-live="polite">
				<div class="pa-kicker">
					<Icon name={runIcon(detail.status)} />{runStatus(detail.status)} · {runTrigger(
						detail.trigger,
					)}
				</div>
				<p class="pa-status">
					<Icon name="clock" />{when(
						detail.started || detail.queued,
					)}{#if detail.ended}{' – '}{when(detail.ended)}{/if}
				</p>
				{#if detail.error}<p class="pa-warning">
						<Icon name="info" />{runFailure(detail.error)}
					</p>{/if}
				{#if detail.limit}<p class="pa-status">
						<Icon name="info" />{msg('run.limit.' + detail.limit)}
					</p>{/if}
				{#if detail.summary}<h3>{msg('run.summary')}</h3>
					<p class="pa-readable">{detail.summary}</p>{/if}
				<dl class="pa-fields">
					{#if detail.model}<div>
							<dt>{msg('run.model')}</dt>
							<dd>{detail.model}</dd>
						</div>{/if}
					<div>
						<dt>{msg('run.rounds')}</dt>
						<dd>{detail.rounds ?? 0}</dd>
					</div>
					<div>
						<dt>{msg('run.calls')}</dt>
						<dd>
							{detail.calls ?? 0}{#if detail.callsFailed}{' · '}{t(
									'pa.run.callsFailed' as MessageKey,
									{ n: detail.callsFailed },
								)}{/if}
						</dd>
					</div>
					{#if detail.corrections}<div>
							<dt>{msg('run.corrections')}</dt>
							<dd>{detail.corrections}</dd>
						</div>{/if}
				</dl>
				{#if detail.attempts?.length}<h3>{msg('run.attempts')}</h3>
					<ol class="pa-run-steps">
						{#each detail.attempts as attempt, i (i)}<li>
								<Icon name="refresh" size={14} />{t('pa.run.attempt' as MessageKey, {
									n: i + 1,
								})} · {when(attempt.at)} · {runFailure(attempt.error)}
							</li>{/each}
					</ol>{/if}
				{#if detail.plan?.length}<h3>{msg('run.plan')}</h3>
					<ol class="pa-run-steps">
						{#each detail.plan as step, i (i)}<li>
								<Icon
									name={step.status === 'done'
										? 'check'
										: step.status === 'blocked_approval'
											? 'lock'
											: step.status === 'skipped'
												? 'minus'
												: 'clock'}
									size={14}
								/><span>{step.text} <small>({stepLabel(step.status)})</small></span>
							</li>{/each}
					</ol>{/if}
				{#if detail.toolCalls?.length}<h3>{msg('run.tools')}</h3>
					<ol class="pa-run-steps">
						{#each detail.toolCalls as call, i (i)}<li>
								<details>
									<summary
										><Icon name={call.ok ? 'check' : 'warning'} size={14} /><b>{call.name}</b>
										<small
											>{call.ok ? msg('run.ok') : msg('run.notOk')} · {t(
												'pa.run.ms' as MessageKey,
												{ n: call.ms },
											)}{#if call.foreign}{' · '}{msg('run.foreign')}{/if}</small
										></summary
									>
									{#if call.argsSummary}<p><small>{msg('run.args')}</small></p>
										<pre>{call.argsSummary}</pre>{/if}
									{#if call.resultSummary}<p><small>{msg('run.result')}</small></p>
										<pre>{call.resultSummary}</pre>{/if}
								</details>
							</li>{/each}
					</ol>
				{:else if !detail.log && detail.ended && !detail.notices?.length}<p class="pa-muted">
						{msg('run.noLog')}
					</p>{/if}
				<!-- 1.83 (AP J): pushes of the run that reached no device. -->
				{#if detail.notices?.length}<h3>{msg('run.notices')}</h3>
					<ul class="pa-notice-log">
						{#each detail.notices as note, i (i)}<li>
								<Icon name={note.status === 'quiet' ? 'moon' : 'warning'} size={14} /><span
									><b>{msg('notice.kind.' + note.kind)}</b> · {msg(
										'notice.status.' + note.status,
									)}{note.error ? ' · ' + note.error : ''}<small>{when(note.at)}</small></span
								>
							</li>{/each}
					</ul>{/if}
				{#if detail.chatId}<button
						class="pa-link"
						onclick={() => detail?.chatId && onopen?.(detail.chatId)}>{msg('run.openChat')}</button
					>{/if}
			</article>
		{/if}
	</div>
</Dialog>

<style>
	.pa-runs {
		display: grid;
		gap: 10px;
	}
	.pa-runs h3 {
		margin: 6px 0 0;
		font-size: 1em;
	}
	.pa-runs-escalation {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px;
	}
	.pa-runs-escalation span {
		flex: 1 1 14em;
		overflow-wrap: anywhere;
	}
	.pa-runs-actions {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
	}
	.pa-runs-settings form {
		display: grid;
		gap: 8px;
		margin-top: 8px;
	}
	.pa-runs-settings label {
		display: grid;
		gap: 4px;
	}
	.pa-runs-settings input {
		max-width: 8em;
	}
	.pa-run-list {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 6px;
	}
	.pa-run-list li {
		display: flex;
		align-items: center;
		gap: 6px;
		padding: 6px 8px;
		border-radius: 12px;
		background: color-mix(in srgb, var(--pa-text) 6%, transparent);
	}
	.pa-run-list li.selected {
		outline: 2px solid var(--pa-accent, currentColor);
	}
	.pa-run-main {
		flex: 1 1 auto;
		display: flex;
		gap: 8px;
		align-items: flex-start;
		text-align: start;
		background: none;
		border: 0;
		padding: 2px;
		min-width: 0;
		cursor: pointer;
	}
	.pa-run-main > span {
		display: grid;
		gap: 2px;
		min-width: 0;
		overflow-wrap: anywhere;
	}
	.pa-run-main small {
		color: var(--pa-muted, inherit);
	}
	.pa-run-tag {
		display: inline-flex;
		align-items: center;
		gap: 4px;
	}
	.pa-run-steps {
		margin: 0;
		padding-inline-start: 1.2em;
		display: grid;
		gap: 4px;
	}
	.pa-run-steps li {
		overflow-wrap: anywhere;
	}
	.pa-run-steps pre {
		white-space: pre-wrap;
		overflow-wrap: anywhere;
		margin: 2px 0 6px;
	}
	.pa-run-detail {
		margin: 0;
	}
	.pa-autonomy-classes {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 6px;
	}
	.pa-autonomy-classes li {
		display: grid;
		gap: 2px;
		overflow-wrap: anywhere;
	}
	.pa-autonomy-classes small {
		color: var(--pa-muted, inherit);
	}
	.pa-autonomy textarea {
		width: 100%;
		resize: vertical;
		font-family: inherit;
	}
</style>
