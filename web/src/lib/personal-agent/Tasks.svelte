<script lang="ts">
	// 1.55 (PLAN §139, owner 29.11.2026: "geplante Aufgaben manuell
	// erstellen … Titel, die Anweisung und wann er das ausführen soll"): the
	// scheduled tasks on the page Aufträge – a list with the next run, pause,
	// run now, edit and delete, and an editor whose repetition works as in
	// the calendar. A reminder instead opens its own notification card.
	import { onMount } from 'svelte';
	import Icon, { type IconName } from '#lib/components/Icon.svelte';
	import Dialog from '#lib/components/Dialog.svelte';
	import { apiErrorText, t, type MessageKey } from '#lib/i18n/index.svelte.ts';
	import {
		listTasks,
		addTask,
		changeTask,
		decideReminder,
		type ReminderDecision,
		deleteTask,
		runTask,
		EVENT_GROUPS,
		type Repeat,
		type Task,
		type TaskInput,
		type Job,
		resumeRun,
		saveTaskAsTemplate,
	} from './api.ts';
	import { msg, runFailure, taskState } from './labels.ts';
	import { session } from '#lib/session.svelte.ts';
	import TaskRuns from './TaskRuns.svelte';
	import TemplatePicker from './TemplatePicker.svelte';
	let {
		onopen,
		taskId,
		onapprovals,
		jobs = [],
	}: {
		onopen?: (chatId: string) => void;
		taskId?: string;
		/** 1.83 (AP E.3): opens the approvals of a run. */
		onapprovals?: (runId: string) => void;
		/** The jobs of the account: a change reloads the state of the tasks. */
		jobs?: Job[];
	} = $props();
	let tasks = $state<Task[]>([]),
		error = $state(''),
		busy = $state(''),
		editing = $state<(TaskInput & { id?: string }) | null>(null),
		removing = $state<Task | null>(null),
		saving = $state(false),
		formError = $state(''),
		reminderId = $state(''),
		reminderError = $state(''),
		filter = $state<'all' | 'remind' | 'agent'>('all'),
		historyId = $state(''),
		// 1.83 (AP H.5): "Neu aus Vorlage"; AP H.2: who wrote the notes of
		// the task in the editor; "Als Vorlage speichern" and its result.
		picking = $state(false),
		notesSource = $state(''),
		savedTemplate = $state(''),
		savingTemplate = $state(false);
	// 1.83 (AP D): the runs of an agent task (also from a push link ?task=).
	const history = $derived(tasks.find((task) => task.id === historyId && task.action !== 'remind'));
	const reminder = $derived(
		tasks.find((task) => task.id === reminderId && task.action === 'remind'),
	);
	const filtered = $derived(
		tasks.filter((task) => filter === 'all' || (task.action ?? 'agent') === filter),
	);
	const modes = ['all', 'remind', 'agent'] as const;
	const decisions: ReminderDecision[] = ['done', '10min', '1h', 'tomorrow'];
	$effect(() => {
		if (taskId) {
			reminderId = taskId;
			historyId = taskId;
		}
	});
	// 1.76: "Bei Meldungen des NAS" only for owners and administrators.
	const admin = $derived(!!session.data?.user && session.data.user.role !== 'user');
	const kinds = $derived<Repeat['kind'][]>([
		'once',
		'days',
		'weekdays',
		'monthly',
		'yearly',
		'hours',
		...(admin ? (['event'] as const) : []),
		// 1.83 (AP G): the task of alarm analyses keeps its kind (made by titand).
		...(editing?.repeat.kind === 'monitor' ? (['monitor'] as const) : []),
	]);
	// Monday first, as in the calendar.
	const week = [1, 2, 3, 4, 5, 6, 0];
	function today(): string {
		const d = new Date();
		return (
			d.getFullYear() +
			'-' +
			String(d.getMonth() + 1).padStart(2, '0') +
			'-' +
			String(d.getDate()).padStart(2, '0')
		);
	}
	async function load() {
		try {
			const list = await listTasks();
			tasks = Array.isArray(list) ? list : [];
		} catch (e) {
			error = apiErrorText(e);
		}
	}
	onMount(() => void load());
	/** "Als Vorlage speichern": the instruction, repetition and limits, never the notes. */
	async function saveAsTemplate(id: string) {
		if (savingTemplate) return;
		savingTemplate = true;
		formError = savedTemplate = '';
		try {
			await saveTaskAsTemplate(id);
			savedTemplate = msg('tpl.saved');
		} catch (e) {
			formError = apiErrorText(e);
		} finally {
			savingTemplate = false;
		}
	}
	// 1.83 (AP E.3): the state of a task follows its jobs (waiting for
	// approvals, continued after them).
	let jobsSeen = '';
	$effect(() => {
		const seen = jobs.map((j) => j.id + j.status).join();
		if (jobsSeen && seen !== jobsSeen) void load();
		jobsSeen = seen;
	});
	function fresh() {
		formError = savedTemplate = '';
		notesSource = '';
		editing = {
			title: '',
			prompt: '',
			action: 'agent',
			text: '',
			repeat: { kind: 'days', every: 1, times: ['08:00'], start: today(), end: 'never' },
		};
	}
	function edit(task: Task) {
		formError = savedTemplate = '';
		notesSource = task.notesSource ?? '';
		editing = {
			id: task.id,
			title: task.title,
			prompt: task.action === 'remind' ? '' : task.prompt,
			action: task.action ?? 'agent',
			text: task.text,
			paused: task.paused,
			on: [...(task.on ?? [])],
			repeat: {
				...task.repeat,
				every: task.repeat.every || 1,
				days: [...(task.repeat.days ?? [])],
				times: [...(task.repeat.times ?? [])],
				end: task.repeat.end || 'never',
			},
			notes: task.action === 'remind' ? undefined : (task.notes ?? ''),
		};
	}
	function dayName(d: number): string {
		return msg('task.day.' + d);
	}
	// 1.83 (AP M): every state of a task in words and with its own symbol
	// (paused says so in place of the next run, with the pause symbol).
	const stateIcon: Record<string, IconName> = {
		idle: 'clock',
		running: 'activity',
		waiting_approval: 'lock',
		failed: 'warning',
		done: 'check',
	};
	function when(task: Task): string {
		if (task.paused) return msg('task.paused');
		if (task.repeat.kind === 'event') return msg('task.onEvent');
		if (task.repeat.kind === 'monitor') return msg('task.onMonitor');
		if (
			task.snoozedUntil &&
			(!task.next || Date.parse(task.snoozedUntil) <= Date.parse(task.next))
		) {
			return t('pa.task.snoozed' as MessageKey, {
				time: readableTime(task.snoozedUntil, task.zone),
			});
		}
		if (!task.next && task.done) {
			const done = t('pa.task.doneAt' as MessageKey, { time: readableTime(task.done, task.zone) });
			const status = receiptStatus(task);
			return status ? done + ' · ' + status : done;
		}
		if (!task.next) return task.lastReminder ? receiptStatus(task) : msg('task.over');
		return t('pa.task.next' as MessageKey, { time: readableTime(task.next, task.zone) });
	}
	// 1.83: times in the zone of the NAS (the zone the schedule runs in),
	// when the browser knows it; else in the browser's.
	function readableTime(value: string, zone?: string) {
		const options: Intl.DateTimeFormatOptions = {
			weekday: 'short',
			day: 'numeric',
			month: 'numeric',
			year: 'numeric',
			hour: '2-digit',
			minute: '2-digit',
		};
		try {
			if (zone) return new Date(value).toLocaleString(undefined, { ...options, timeZone: zone });
		} catch {
			// an unknown zone: the browser's
		}
		return new Date(value).toLocaleString(undefined, options);
	}
	function receiptStatus(task: Task) {
		const receipt = task.lastReminder;
		if (!receipt) return '';
		return msg('task.reminderStatus.' + (receipt.decision === 'done' ? 'done' : receipt.status));
	}
	function kindChanged() {
		if (!editing || editing.action !== 'remind') return;
		editing.repeat = { ...editing.repeat, kind: 'once', times: editing.repeat.times.slice(0, 1) };
		if (!editing.repeat.times.length) editing.repeat.times = ['08:00'];
		editing.on = [];
	}
	function openReminder(task: Task) {
		reminderError = '';
		reminderId = task.id;
	}
	async function decide(task: Task, action: ReminderDecision) {
		if (busy || !task.lastReminder) return;
		busy = task.id;
		reminderError = '';
		try {
			const result = await decideReminder(task.id, task.lastReminder.due, action);
			tasks = tasks.map((row) => (row.id === task.id ? result : row));
			reminderId = '';
		} catch (e) {
			reminderError = apiErrorText(e);
			await load();
		} finally {
			busy = '';
		}
	}
	function toggleGroup(g: string) {
		if (!editing) return;
		const on = editing.on ?? [];
		editing.on = on.includes(g) ? on.filter((x) => x !== g) : [...on, g];
	}
	function rule(r: Repeat, on?: string[]): string {
		if (r.kind === 'monitor') return msg('task.rule.monitor');
		if (r.kind === 'event')
			return t('pa.task.rule.event' as MessageKey, {
				groups: (on ?? []).map((g) => msg('task.event.' + g)).join(', '),
			});
		const times = (r.times ?? []).join(', ');
		switch (r.kind) {
			case 'once':
				return t('pa.task.rule.once' as MessageKey, {
					date: new Date(r.start + 'T12:00').toLocaleDateString(),
					times,
				});
			case 'days':
				return (r.every ?? 1) === 1
					? t('pa.task.rule.daily' as MessageKey, { times })
					: t('pa.task.rule.days' as MessageKey, { n: r.every ?? 1, times });
			case 'weekdays':
				return t('pa.task.rule.weekdays' as MessageKey, {
					days: week
						.filter((d) => r.days?.includes(d))
						.map(dayName)
						.join(', '),
					times,
				});
			case 'monthly':
				return t('pa.task.rule.monthly' as MessageKey, {
					day: Number(r.start.slice(8, 10)),
					times,
				});
			case 'yearly':
				return t('pa.task.rule.yearly' as MessageKey, {
					date: new Date(r.start + 'T12:00').toLocaleDateString(undefined, {
						day: 'numeric',
						month: 'long',
					}),
					times,
				});
			case 'hours':
				return t('pa.task.rule.hours' as MessageKey, { n: r.every ?? 1, time: r.times[0] });
		}
	}
	async function save() {
		if (!editing || saving) return;
		saving = true;
		formError = '';
		const { id, ...input } = editing;
		if (input.action !== 'remind') delete input.text;
		if (input.action === 'remind' || !id) delete input.notes;
		try {
			if (id) await changeTask(id, input);
			else await addTask(input);
			editing = null;
			await load();
		} catch (e) {
			formError = apiErrorText(e);
		} finally {
			saving = false;
		}
	}
	async function act(task: Task, what: 'pause' | 'run' | 'resume') {
		busy = task.id;
		error = '';
		try {
			if (what === 'pause') await changeTask(task.id, { paused: !task.paused });
			else if (what === 'resume' && task.resumeRun) await resumeRun(task.resumeRun);
			else {
				const job = await runTask(task.id);
				if (job?.request?.chatId) onopen?.(job.request.chatId);
			}
			await load();
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = '';
		}
	}
	async function remove() {
		if (!removing) return;
		busy = removing.id;
		try {
			await deleteTask(removing.id);
			removing = null;
			await load();
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = '';
		}
	}
	function toggleDay(d: number) {
		if (!editing) return;
		const days = editing.repeat.days ?? [];
		editing.repeat.days = days.includes(d) ? days.filter((x) => x !== d) : [...days, d];
	}
</script>

<section class="pa-tasks" aria-labelledby="pa-tasks-title">
	<div class="pa-title-row">
		<h2 id="pa-tasks-title">{msg('task.title')}</h2>
		<button class="pa-button" onclick={fresh}><Icon name="plus" />{msg('task.new')}</button>
		<button class="pa-button" onclick={() => (picking = true)} data-tpl-open
			><Icon name="copy" />{msg('tpl.title')}</button
		>
	</div>
	<p class="pa-muted">{msg('task.note')}</p>
	{#if error}<p class="pa-warning" role="alert">{error}</p>{/if}
	<div class="pa-filterbar" aria-label={msg('task.filter')}>
		{#each modes as mode (mode)}
			<button aria-pressed={mode === filter} onclick={() => (filter = mode)}
				>{msg('task.filter.' + mode)}</button
			>
		{/each}
	</div>
	{#if !filtered.length}<p class="pa-muted">{msg('task.none')}</p>{/if}
	<ul class="pa-task-list">
		{#each filtered as task (task.id)}<li class="pa-task" class:paused={task.paused}>
				<button
					class="pa-task-main"
					onclick={() => (task.action === 'remind' ? openReminder(task) : edit(task))}
					><Icon name={task.action === 'remind' ? 'bell' : task.paused ? 'pause' : 'clock'} /><span
						><b>{task.title}</b>{#if task.createdBy === 'agent'}<small
								>{msg('task.createdByAgent')}</small
							>{/if}<small>{rule(task.repeat, task.on)}</small><small>{when(task)}</small
						>{#if task.action !== 'remind' && task.state && !task.paused && task.state !== 'paused'}<small
								class="pa-task-state"
								data-task-state={task.state}
								><Icon name={stateIcon[task.state] ?? 'clock'} size={14} />{task.state ===
									'waiting_approval' && task.approvals
									? t('pa.task.state.waitingN' as MessageKey, { n: task.approvals })
									: taskState(task.state)}</small
							>{/if}{#if task.escalation}<small class="pa-task-state pa-task-alert"
								><Icon name="warning" size={14} />{runFailure(task.escalation.error)}</small
							>{/if}</span
					></button
				>
				<div class="pa-task-actions">
					{#if task.approvals && task.approvalsRun}<button
							class="pa-icon"
							aria-label={msg('approvals.open')}
							title={msg('approvals.open')}
							onclick={() => task.approvalsRun && onapprovals?.(task.approvalsRun)}
							><Icon name="lock" /></button
						>{/if}
					{#if task.resumeRun}<button
							class="pa-icon"
							disabled={busy === task.id}
							aria-label={msg('approvals.resumeNow')}
							title={msg('approvals.resumeNow')}
							onclick={() => act(task, 'resume')}><Icon name="forward" /></button
						>{/if}
					{#if task.action !== 'remind'}<button
							class="pa-icon"
							aria-label={msg('run.history')}
							title={msg('run.history')}
							onclick={() => (historyId = task.id)}><Icon name="list" /></button
						>{/if}
					{#if task.action !== 'remind'}<button
							class="pa-icon"
							disabled={busy === task.id}
							aria-label={msg('task.runNow')}
							title={msg('task.runNow')}
							onclick={() => act(task, 'run')}><Icon name="play" /></button
						>{/if}
					<button
						class="pa-icon"
						disabled={busy === task.id}
						aria-label={msg(task.paused ? 'task.resume' : 'task.pause')}
						title={msg(task.paused ? 'task.resume' : 'task.pause')}
						onclick={() => act(task, 'pause')}
						><Icon name={task.paused ? 'repeat' : 'pause'} /></button
					>
					<button
						class="pa-icon"
						disabled={busy === task.id}
						aria-label={msg('task.delete')}
						title={msg('task.delete')}
						onclick={() => (removing = task)}><Icon name="trash" /></button
					>
				</div>
			</li>{/each}
	</ul>
</section>

{#if history}
	<TaskRuns
		task={history}
		onclose={() => (historyId = '')}
		onchanged={load}
		onopen={(chatId) => {
			historyId = '';
			onopen?.(chatId);
		}}
	/>
{/if}

{#if reminder}
	<Dialog title={reminder.title} locked={busy === reminder.id} onclose={() => (reminderId = '')}>
		<p class="pa-reminder-text">{reminder.text}</p>
		<p>{when(reminder)}</p>
		{#if reminder.lastReminder}
			<p>{readableTime(reminder.lastReminder.due, reminder.zone)} · {receiptStatus(reminder)}</p>
		{/if}
		{#if reminderError}<p class="pa-warning" role="alert">{reminderError}</p>{/if}
		<div class="dialog-actions pa-reminder-actions">
			<button
				class="btn"
				disabled={busy === reminder.id}
				onclick={() => {
					const task = reminder;
					reminderId = '';
					if (task) edit(task);
				}}>{msg('task.edit')}</button
			>
			{#if reminder.lastReminder && !reminder.lastReminder.decision && reminder.lastReminder.status !== 'cancelled'}
				{#each decisions as action (action)}
					<button
						class="btn"
						class:btn-primary={action === 'done'}
						disabled={busy === reminder.id}
						onclick={() => {
							if (reminder) void decide(reminder, action);
						}}>{msg('task.reminderAction.' + action)}</button
					>
				{/each}
			{/if}
		</div>
	</Dialog>
{/if}

{#if editing}
	<Dialog
		title={msg(editing.id ? 'task.edit' : 'task.new')}
		locked={saving}
		onclose={() => (editing = null)}
	>
		<form
			class="pa-task-form"
			onsubmit={(e) => {
				e.preventDefault();
				void save();
			}}
		>
			<label class="pa-task-field"
				>{msg('task.name')}<input
					class="field"
					type="text"
					required
					maxlength="120"
					bind:value={editing.title}
				/></label
			>
			{#if !editing.id}
				<label class="pa-task-field"
					>{msg('task.type')}
					<select class="field" bind:value={editing.action} onchange={kindChanged}>
						<option value="agent">{msg('task.type.agent')}</option>
						<option value="remind">{msg('task.type.remind')}</option>
					</select>
				</label>
			{/if}
			{#if editing.action === 'remind'}
				<label class="pa-task-field"
					>{msg('task.reminderText')}
					<input class="field" required minlength="3" maxlength="300" bind:value={editing.text} />
				</label>
			{:else}
				<label class="pa-task-field"
					>{msg('task.prompt')}<textarea
						class="field"
						rows="4"
						required
						maxlength="8000"
						placeholder={msg('task.promptHint')}
						bind:value={editing.prompt}></textarea></label
				>{/if}
			<label class="pa-task-field"
				>{msg('task.repeat')}<select class="field" bind:value={editing.repeat.kind}
					>{#each kinds.filter((k) => editing?.action !== 'remind' || k !== 'event') as k (k)}<option
							value={k}>{msg('task.kind.' + k)}</option
						>{/each}</select
				></label
			>
			{#if editing.repeat.kind === 'days' || editing.repeat.kind === 'hours'}<label class="pa-field"
					>{msg(editing.repeat.kind === 'hours' ? 'task.everyHours' : 'task.everyDays')}<input
						type="number"
						min="1"
						max={editing.repeat.kind === 'hours' ? 168 : 365}
						bind:value={editing.repeat.every}
					/></label
				>{/if}
			{#if editing.repeat.kind === 'weekdays'}<fieldset class="pa-task-days">
					<legend>{msg('task.days')}</legend>
					{#each week as d (d)}<button
							type="button"
							aria-pressed={editing.repeat.days?.includes(d) ?? false}
							onclick={() => toggleDay(d)}
							>{#if editing.repeat.days?.includes(d)}<Icon name="check" size={14} />{/if}{dayName(
								d,
							)}</button
						>{/each}
				</fieldset>{/if}
			{#if editing.repeat.kind === 'event'}<fieldset class="pa-task-days">
					<legend>{msg('task.events')}</legend>
					{#each EVENT_GROUPS as g (g)}<button
							type="button"
							aria-pressed={editing.on?.includes(g) ?? false}
							onclick={() => toggleGroup(g)}
							>{#if editing.on?.includes(g)}<Icon name="check" size={14} />{/if}{msg(
								'task.event.' + g,
							)}</button
						>{/each}
				</fieldset>
				<p class="hint">{msg('task.eventHint')}</p>
			{:else if editing.repeat.kind === 'monitor'}
				<p class="hint">{msg('task.monitorHint')}</p>
			{:else}
				<label class="pa-task-field"
					>{msg(
						editing.repeat.kind === 'once'
							? 'task.date'
							: editing.repeat.kind === 'monthly' || editing.repeat.kind === 'yearly'
								? 'task.firstDate'
								: 'task.start',
					)}<input class="field" type="date" required bind:value={editing.repeat.start} /></label
				>
				<fieldset class="pa-task-times">
					<legend
						>{msg(
							editing.repeat.kind === 'hours'
								? 'task.firstTime'
								: editing.repeat.kind === 'once'
									? 'task.time'
									: 'task.times',
						)}</legend
					>
					{#each editing.repeat.times as _, i (i)}<div class="pa-task-time">
							<input
								class="field"
								type="time"
								required
								aria-label={msg('task.time') + ' ' + (i + 1)}
								bind:value={editing.repeat.times[i]}
							/>{#if editing.repeat.times.length > 1}<button
									type="button"
									class="pa-icon"
									aria-label={msg('task.removeTime')}
									onclick={() => editing && editing.repeat.times.splice(i, 1)}
									><Icon name="minus" /></button
								>{/if}
						</div>{/each}
					{#if editing.repeat.kind !== 'once' && editing.repeat.kind !== 'hours' && editing.repeat.times.length < 12}<button
							type="button"
							class="pa-button"
							onclick={() => editing && editing.repeat.times.push('12:00')}
							><Icon name="plus" />{msg('task.addTime')}</button
						>{/if}
				</fieldset>
				{#if editing.repeat.kind !== 'once'}
					<label class="pa-task-field"
						>{msg('task.end')}<select class="field" bind:value={editing.repeat.end}
							><option value="never">{msg('task.endNever')}</option><option value="date"
								>{msg('task.endDate')}</option
							><option value="count">{msg('task.endCount')}</option></select
						></label
					>
					{#if editing.repeat.end === 'date'}<label class="pa-task-field"
							>{msg('task.endDate')}<input
								class="field"
								type="date"
								required
								bind:value={editing.repeat.endDate}
							/></label
						>{/if}
					{#if editing.repeat.end === 'count'}<label class="pa-task-field"
							>{msg('task.runs')}<input
								class="field"
								type="number"
								min="1"
								max="10000"
								required
								bind:value={editing.repeat.endCount}
							/></label
						>{/if}
				{/if}
			{/if}
			{#if editing.id && editing.action !== 'remind'}
				<label class="pa-task-field"
					>{msg('task.notes')}<textarea
						class="field"
						rows="3"
						maxlength="4096"
						bind:value={editing.notes}
						data-task-notes></textarea></label
				>
				{#if notesSource === 'foreign'}<p class="pa-task-state pa-task-alert" data-notes-foreign>
						<Icon name="warning" size={14} />{msg('task.notesForeign')}
					</p>{:else if notesSource === 'agent'}<p class="hint">{msg('task.notesAgent')}</p>{/if}
				<p class="hint">{msg('task.notesHint')}</p>
			{/if}
			{#if editing.id && editing.action !== 'remind'}
				<!-- 1.83 (AP M): limits, allow list and autonomy profile live with the
				     run history of the task; the editor leads there. -->
				<div class="pa-task-more">
					<button
						type="button"
						class="pa-button"
						disabled={saving}
						data-task-runs
						onclick={() => {
							const id = editing?.id ?? '';
							editing = null;
							historyId = id;
						}}><Icon name="list" size={15} />{msg('task.limitsAutonomy')}</button
					>
					<p class="hint">{msg('task.limitsAutonomyHint')}</p>
				</div>
			{/if}
			<p class="hint">{msg('task.rights')}</p>
			{#if savedTemplate}<p class="pa-task-state" role="status">
					<Icon name="check" size={14} />{savedTemplate}
				</p>{/if}
			{#if formError}<p class="notice-error" role="alert">{formError}</p>{/if}
			<div class="dialog-actions">
				{#if editing.id && editing.action !== 'remind' && editing.repeat.kind !== 'once' && editing.repeat.kind !== 'monitor'}<button
						type="button"
						class="btn"
						disabled={saving || savingTemplate}
						onclick={() => editing?.id && void saveAsTemplate(editing.id)}
						data-task-save-template><Icon name="copy" size={15} />{msg('tpl.saveAs')}</button
					>{/if}
				<button type="button" class="btn" disabled={saving} onclick={() => (editing = null)}
					>{msg('cancel')}</button
				>
				<button type="submit" class="btn btn-primary" disabled={saving}>{msg('save')}</button>
			</div>
		</form>
	</Dialog>
{/if}

{#if picking}
	<TemplatePicker {admin} onclose={() => (picking = false)} onmade={() => void load()} />
{/if}

{#if removing}
	<Dialog
		title={msg('task.delete')}
		locked={busy === removing.id}
		onclose={() => (removing = null)}
	>
		<p>{t('pa.task.deleteText' as MessageKey, { title: removing.title })}</p>
		<div class="dialog-actions">
			<button type="button" class="btn" onclick={() => (removing = null)}>{msg('cancel')}</button>
			<button type="button" class="btn btn-danger" disabled={busy === removing.id} onclick={remove}
				>{msg('task.delete')}</button
			>
		</div>
	</Dialog>
{/if}

<style>
	.pa-tasks {
		display: grid;
		gap: 8px;
		margin-bottom: 20px;
	}
	.pa-tasks h2 {
		margin: 0;
		font-size: 1.15em;
	}
	.pa-tasks .pa-title-row {
		flex-wrap: wrap;
		gap: 8px;
	}
	.pa-tasks > p {
		margin: 0;
	}
	.pa-task-list {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 8px;
	}
	.pa-task {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 6px;
		padding: 8px 10px;
		border-radius: 14px;
		background: color-mix(in srgb, var(--pa-text) 7%, transparent);
	}
	.pa-task-main {
		flex: 1 1 14em;
		display: flex;
		gap: 10px;
		align-items: flex-start;
		text-align: start;
		background: none;
		border: 0;
		padding: 4px;
		min-width: 0;
		cursor: pointer;
	}
	.pa-task-main > span {
		display: grid;
		gap: 2px;
		min-width: 0;
		overflow-wrap: anywhere;
		word-break: normal;
	}
	.pa-task-main small {
		color: var(--pa-muted, inherit);
	}
	.pa-task-more {
		display: grid;
		gap: 4px;
		justify-items: start;
	}
	.pa-task-state {
		display: inline-flex;
		align-items: center;
		gap: 4px;
	}
	.pa-task-alert {
		font-weight: 600;
	}
	.pa-task-actions {
		display: flex;
		gap: 4px;
		margin-inline-start: auto;
	}
	.pa-reminder-actions {
		flex-wrap: wrap;
	}
	.pa-reminder-text {
		overflow-wrap: anywhere;
	}
	.pa-task-form {
		display: grid;
		gap: 12px;
	}
	.pa-task-field {
		display: grid;
		gap: 5px;
	}
	.pa-task-time input {
		max-width: 10em;
	}
	.pa-task-form fieldset {
		border: 0;
		margin: 0;
		padding: 0;
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
	}
	.pa-task-form legend {
		padding: 0;
		margin-bottom: 6px;
	}
	.pa-task-days button {
		display: inline-flex;
		align-items: center;
		gap: 4px;
		padding: 6px 10px;
		border-radius: 999px;
		border: 1px solid var(--pa-line, currentColor);
		background: none;
	}
	.pa-task-days button[aria-pressed='true'] {
		background: color-mix(in srgb, var(--pa-accent, currentColor) 22%, transparent);
		font-weight: 600;
	}
	.pa-task-time {
		display: flex;
		gap: 6px;
		align-items: center;
	}
</style>
