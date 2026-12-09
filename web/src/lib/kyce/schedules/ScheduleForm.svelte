<script lang="ts">
	// 1.95: create or change a schedule like an alarm clock (owner
	// 09.12.2026): Schließen and Fertig in the head, on top the summary in
	// plain words with the next run (it follows every tap), the task with
	// suggestions, the big time, the weekday circles (all seven are "every
	// day", Mo–Fr the workdays) with quick chips, then quiet rows for the
	// repetition (Einmal, Alle …, Monatlich), the project and the skills.
	// The form builds the machine form of `when` (lib/kyce/schedule.ts);
	// titand checks it again and answers in German.
	import { untrack } from 'svelte';
	import { api } from '../../api.ts';
	import Dialog from '../../components/Dialog.svelte';
	import Icon from '../../components/Icon.svelte';
	import Segments from '../../components/Segments.svelte';
	import Stepper from '../../components/Stepper.svelte';
	import { apiErrorText, t } from '../../i18n/index.svelte.ts';
	import {
		DAYS,
		MODES,
		WEEKEND,
		WORKDAYS,
		WhenError,
		dayText,
		isoDay,
		monthDays,
		nextRun,
		sameDays,
		shortMoment,
		startState,
		stepEvery,
		summary,
		whenOf,
		type Day,
		type Mode,
		type WhenState,
	} from '../schedule.ts';
	import type { Project, Schedule, SkillInfo } from '../types.ts';
	import ChoiceChips from './ChoiceChips.svelte';

	let {
		id,
		project = '',
		backHref,
		onsaved,
	}: {
		/** 'new' or the schedule to change. */
		id: string;
		/** The project a new schedule starts in. */
		project?: string;
		backHref: string;
		onsaved: (s: Schedule) => void;
	} = $props();

	let loaded = $state(false),
		error = $state(''),
		formError = $state(''),
		busy = $state(false),
		zone = $state(''),
		skills = $state<SkillInfo[]>([]),
		projects = $state<Project[]>([]),
		title = $state(''),
		prompt = $state(''),
		chosenSkills = $state<string[]>([]),
		chosenProject = $state(''),
		w = $state<WhenState>(startState(null)),
		skillsFull = $state(false),
		sheet = $state<'' | 'repeat' | 'project' | 'skills'>(''),
		now = $state(new Date());

	$effect(() => {
		const which = id;
		const start = project;
		untrack(() => void load(which, start));
	});
	// The next run follows the clock.
	$effect(() => {
		const timer = setInterval(() => (now = new Date()), 30_000);
		return () => clearInterval(timer);
	});
	async function load(which: string, start: string) {
		loaded = false;
		error = '';
		try {
			const [list, sk, pr] = await Promise.all([
				api.get<{ schedules?: Schedule[]; zone?: string }>('/kyce/schedules'),
				api.get<{ skills?: SkillInfo[] }>('/kyce/skills').catch(() => ({ skills: [] })),
				api.get<{ projects?: Project[] }>('/kyce/projects').catch(() => ({ projects: [] })),
			]);
			zone = list?.zone ?? '';
			skills = (sk?.skills ?? []).filter((s) => !!s?.name);
			projects = (pr?.projects ?? []).filter((p) => !!p?.id);
			if (which !== 'new') {
				const s = (list?.schedules ?? []).find((x) => x.id === which);
				if (!s) {
					error = t('kyce.schedules.gone');
					return;
				}
				title = s.title ?? '';
				prompt = s.prompt ?? '';
				chosenSkills = s.skills ?? [];
				chosenProject = s.project ?? '';
				w = startState(s.form);
			} else {
				chosenProject = projects.some((p) => p.id === start) ? start : '';
				w = startState(null);
			}
			loaded = true;
		} catch (e) {
			error = apiErrorText(e);
		}
	}

	const mode = $derived<Mode>(
		w.repeat === 'once' || w.repeat === 'every' || w.repeat === 'monthly' ? w.repeat : 'weekly',
	);
	const modeName = (m: Mode) => t(('kyce.repeat.' + m) as 'kyce.repeat.once');
	const said = $derived(summary(w));
	const next = $derived(nextRun(w, now));
	const nextLine = $derived.by(() => {
		if (mode === 'weekly' && !w.days.length) return t('kyce.sum.pickDay');
		try {
			whenOf(w, now);
		} catch (err) {
			return err instanceof WhenError ? t(err.key) : '';
		}
		return next ? t('kyce.sum.next', { when: shortMoment(next) }) : '';
	});
	const everyText = $derived(
		w.unit === 'm'
			? t('kyce.when.everyMinutes', { n: String(w.every) })
			: w.every === 1
				? t('kyce.when.everyHour')
				: t('kyce.when.everyHours', { n: String(w.every) }),
	);
	const projectName = $derived(
		chosenProject
			? (projects.find((p) => p.id === chosenProject)?.name ?? '') || t('kyce.projects.untitled')
			: t('kyce.schedules.noProject'),
	);
	const SUGGESTIONS = ['weather', 'day', 'mail', 'week'] as const;
	const QUICK = [
		['all', DAYS],
		['workdays', WORKDAYS],
		['weekend', WEEKEND],
	] as const;

	function toggleDay(d: Day) {
		w = { ...w, days: w.days.includes(d) ? w.days.filter((x) => x !== d) : [...w.days, d] };
	}
	const setDays = (days: readonly Day[]) => (w = { ...w, days: [...days] });
	function setMode(m: Mode) {
		w = { ...w, repeat: m };
		if (m === 'once' && w.date < isoDay(new Date())) w = { ...w, date: isoDay(new Date()) };
		sheet = '';
	}
	function setUnit(u: 'm' | 'h') {
		w = { ...w, unit: u, every: u === 'm' ? 30 : 2 };
	}

	let timeInput = $state<HTMLInputElement>(),
		dateInput = $state<HTMLInputElement>();
	function openPicker(el: HTMLInputElement | undefined) {
		if (!el) return;
		try {
			el.showPicker();
		} catch {
			el.focus();
			el.click();
		}
	}

	async function save(e?: Event) {
		e?.preventDefault();
		formError = '';
		if (!prompt.trim()) {
			formError = t('kyce.schedules.err.prompt');
			return;
		}
		let when: string;
		try {
			when = whenOf(w);
		} catch (err) {
			formError = err instanceof WhenError ? t(err.key) : String(err);
			return;
		}
		busy = true;
		try {
			const body = {
				when,
				prompt: prompt.trim(),
				title: title.trim(),
				skills: chosenSkills,
				project: chosenProject,
			};
			const saved =
				id === 'new'
					? await api.post<Schedule>('/kyce/schedules', body)
					: await api.put<Schedule>('/kyce/schedules/' + encodeURIComponent(id), body);
			onsaved(saved);
		} catch (err) {
			formError = apiErrorText(err, { detail: true });
		} finally {
			busy = false;
		}
	}
	const today = isoDay(new Date());
	const heading = $derived(id === 'new' ? t('kyce.schedules.newTitle') : t('kyce.schedules.edit'));
</script>

{#if error}
	<p class="notice-error" role="alert">{error}</p>
	<a class="btn" href={backHref}>{t('kyce.back.back')}</a>
{:else if !loaded}
	<p class="muted" role="status">{t('common.loading')}</p>
{:else}
	<form class="alarm" onsubmit={save} aria-labelledby="kyce-schedule-heading">
		<div class="head">
			<a
				class="btn icon-btn"
				href={backHref}
				aria-label={t('kyce.sum.close')}
				title={t('kyce.sum.close')}><Icon name="close" size={18} /></a
			>
			<h2 id="kyce-schedule-heading">{heading}</h2>
			<button type="submit" class="btn btn-primary done" disabled={busy}
				>{t('kyce.sum.done')}</button
			>
		</div>

		<div class="card" aria-live="polite">
			<strong class="said">{said || t('kyce.sum.noDay')}</strong>
			{#if nextLine}<span class="next">{nextLine}</span>{/if}
			{#if zone}<span class="zone">{t('kyce.schedules.zone', { zone })}</span>{/if}
		</div>

		<label class="field-row">
			<span class="label">{t('kyce.sum.task')}</span>
			<textarea
				class="field"
				rows="3"
				bind:value={prompt}
				maxlength="4000"
				placeholder={t('kyce.schedules.promptExample')}></textarea>
		</label>
		<div class="suggest" role="group" aria-label={t('kyce.sum.suggestions')}>
			{#each SUGGESTIONS as k (k)}
				<button
					type="button"
					class="chip-btn"
					onclick={() => {
						prompt = t(('kyce.sum.suggest.' + k + 'Text') as 'kyce.sum.suggest.dayText');
						if (!title.trim()) title = t(('kyce.sum.suggest.' + k) as 'kyce.sum.suggest.day');
					}}>{t(('kyce.sum.suggest.' + k) as 'kyce.sum.suggest.day')}</button
				>
			{/each}
		</div>

		{#if mode === 'every'}
			<div class="block">
				<Segments
					label={t('kyce.when.unit')}
					options={[
						{ value: 'm', label: t('kyce.when.minutes') },
						{ value: 'h', label: t('kyce.when.hours') },
					]}
					value={w.unit}
					onchange={(u) => setUnit(u as 'm' | 'h')}
				/>
				<Stepper
					label={t('kyce.when.interval')}
					value={everyText}
					ondown={() => (w = { ...w, every: stepEvery(w, -1) })}
					onup={() => (w = { ...w, every: stepEvery(w, 1) })}
					canDown={stepEvery(w, -1) !== w.every}
					canUp={stepEvery(w, 1) !== w.every}
				/>
				<p class="hint">{t('kyce.when.minHint')}</p>
			</div>
		{:else}
			<div class="clock">
				<button
					type="button"
					class="time"
					onclick={() => openPicker(timeInput)}
					aria-label={t('kyce.sum.timeAria', { time: w.time || '–' })}>{w.time || '--:--'}</button
				>
				<input
					bind:this={timeInput}
					class="hidden-input"
					type="time"
					step="60"
					bind:value={w.time}
					tabindex="-1"
					aria-hidden="true"
				/>
			</div>
			{#if mode === 'weekly'}
				<div class="days" role="group" aria-label={t('kyce.when.weekdays')}>
					{#each DAYS as d (d)}
						<button
							type="button"
							class="day"
							class:on={w.days.includes(d)}
							aria-pressed={w.days.includes(d)}
							aria-label={t(('kyce.dayLong.' + d) as 'kyce.dayLong.mo')}
							title={t(('kyce.dayLong.' + d) as 'kyce.dayLong.mo')}
							onclick={() => toggleDay(d)}
							>{t(('kyce.dayLetter.' + d) as 'kyce.dayLetter.mo')}</button
						>
					{/each}
				</div>
				<div class="quick" role="group" aria-label={t('kyce.sum.quickLabel')}>
					{#each QUICK as [k, days] (k)}
						<button
							type="button"
							class="chip-btn"
							class:on={sameDays(w.days, days)}
							aria-pressed={sameDays(w.days, days)}
							onclick={() => setDays(days)}
							>{t(('kyce.sum.quick.' + k) as 'kyce.sum.quick.all')}</button
						>
					{/each}
				</div>
			{:else if mode === 'once'}
				<div class="rows">
					<button type="button" class="row" onclick={() => openPicker(dateInput)}>
						<span class="row-name">{t('kyce.when.dateLabel')}</span>
						<span class="row-value">{dayText(w.date) || t('kyce.when.pickDate')}</span>
						<Icon name="chevronRight" size={16} />
					</button>
					<input
						bind:this={dateInput}
						class="hidden-input"
						type="date"
						min={today}
						bind:value={w.date}
						tabindex="-1"
						aria-hidden="true"
					/>
				</div>
			{:else if mode === 'monthly'}
				<label class="field-row">
					<span class="label">{t('kyce.when.monthDay')}</span>
					<select
						class="field"
						bind:value={() => w.monthDay, (v) => (w = { ...w, monthDay: Number(v) })}
					>
						{#each monthDays() as d (d.value)}
							<option value={d.value}>{d.label}</option>
						{/each}
					</select>
				</label>
				<p class="hint">{t('kyce.when.monthHint')}</p>
			{/if}
		{/if}

		<div class="rows">
			<button type="button" class="row" onclick={() => (sheet = 'repeat')}>
				<span class="row-name">{t('kyce.schedules.repeat')}</span>
				<span class="row-value">{modeName(mode)}</span>
				<Icon name="chevronRight" size={16} />
			</button>
			<button type="button" class="row" onclick={() => (sheet = 'project')}>
				<span class="row-name">{t('kyce.schedules.project')}</span>
				<span class="row-value">{projectName}</span>
				<Icon name="chevronRight" size={16} />
			</button>
			<button type="button" class="row" onclick={() => (sheet = 'skills')}>
				<span class="row-name">{t('kyce.schedules.skillsLabel')}</span>
				<span class="row-value"
					>{chosenSkills.length ? chosenSkills.join(', ') : t('kyce.sum.noSkills')}</span
				>
				<Icon name="chevronRight" size={16} />
			</button>
		</div>

		<label class="field-row">
			<span class="label">{t('kyce.schedules.titleField')}</span>
			<input class="field" bind:value={title} maxlength="80" />
		</label>

		{#if formError}<p class="notice-error pre" role="alert">{formError}</p>{/if}
	</form>
{/if}

{#if sheet === 'repeat'}
	<Dialog title={t('kyce.schedules.repeat')} dismiss onclose={() => (sheet = '')}>
		<div class="choices" role="radiogroup" aria-label={t('kyce.schedules.repeat')}>
			{#each MODES as m (m)}
				<button
					type="button"
					role="radio"
					class="row"
					aria-checked={mode === m}
					onclick={() => setMode(m)}
				>
					<span class="row-name">{modeName(m)}</span>
					<span class="row-value">{t(('kyce.sum.mode.' + m) as 'kyce.sum.mode.once')}</span>
					{#if mode === m}<Icon name="check" size={18} />{/if}
				</button>
			{/each}
		</div>
	</Dialog>
{:else if sheet === 'project'}
	<Dialog title={t('kyce.schedules.project')} dismiss onclose={() => (sheet = '')}>
		<div class="choices" role="radiogroup" aria-label={t('kyce.schedules.project')}>
			{#each [{ id: '', name: t('kyce.schedules.noProject') }, ...projects] as p (p.id)}
				<button
					type="button"
					role="radio"
					class="row"
					aria-checked={chosenProject === p.id}
					onclick={() => {
						chosenProject = p.id;
						sheet = '';
					}}
				>
					<span class="row-name">{p.name || t('kyce.projects.untitled')}</span>
					{#if chosenProject === p.id}<Icon name="check" size={18} />{/if}
				</button>
			{/each}
		</div>
		<p class="hint">{t('kyce.schedules.projectHint')}</p>
	</Dialog>
{:else if sheet === 'skills'}
	<Dialog title={t('kyce.schedules.skills')} dismiss onclose={() => (sheet = '')}>
		{#if skills.length}
			<ChoiceChips
				label={t('kyce.schedules.skills')}
				multiple
				max={5}
				options={skills.map((s) => ({ value: s.name, label: s.name }))}
				bind:values={chosenSkills}
				onfull={() => (skillsFull = true)}
			/>
			{#if skillsFull}<p class="hint" role="status">{t('kyce.schedules.skillsMax')}</p>{/if}
		{:else}
			<p class="hint">{t('kyce.sum.noSkillsYet')}</p>
		{/if}
		<div class="dialog-actions">
			<button type="button" class="btn btn-primary" onclick={() => (sheet = '')}
				>{t('kyce.sum.done')}</button
			>
		</div>
	</Dialog>
{/if}

<style>
	.alarm {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
		min-width: 0;
		max-width: 36rem;
		width: 100%;
		margin: 0 auto;
	}
	.head {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		min-width: 0;
	}
	.head h2 {
		flex: 1 1 auto;
		min-width: 0;
		margin: 0;
		font-size: var(--text-lg, 1.05rem);
		text-align: center;
		overflow-wrap: break-word;
	}
	.icon-btn {
		flex: none;
		display: inline-flex;
		align-items: center;
		justify-content: center;
		width: 40px;
		min-height: 40px;
		padding: 0;
	}
	.done {
		flex: none;
	}
	.card {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		padding: var(--space-3) var(--space-4);
		border-radius: calc(14px * var(--radius-scale, 1));
		background: color-mix(in srgb, var(--accent) 12%, transparent);
		border: 1px solid color-mix(in srgb, var(--accent) 35%, transparent);
		min-width: 0;
	}
	.said {
		font-size: var(--text-lg, 1.1rem);
		overflow-wrap: break-word;
	}
	.next {
		overflow-wrap: break-word;
	}
	.zone,
	.hint {
		margin: 0;
		color: var(--muted);
		font-size: var(--text-sm);
		overflow-wrap: break-word;
	}
	.field-row {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		min-width: 0;
	}
	.label {
		font-weight: 600;
	}
	.field {
		width: 100%;
		box-sizing: border-box;
	}
	textarea {
		resize: vertical;
		overflow-wrap: anywhere;
	}
	.suggest,
	.quick {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1-5);
		margin-top: calc(-1 * var(--space-2));
	}
	.quick {
		justify-content: center;
		margin-top: calc(-1 * var(--space-1));
	}
	.chip-btn {
		min-height: 34px;
		padding: var(--space-1) var(--space-3);
		border: 1px solid var(--border);
		border-radius: 999px;
		background: transparent;
		color: var(--text);
		font: inherit;
		font-size: var(--text-sm);
		cursor: pointer;
		overflow-wrap: anywhere;
	}
	.chip-btn:hover {
		background: color-mix(in srgb, var(--text) 7%, transparent);
	}
	.chip-btn.on {
		border-color: var(--accent);
		background: color-mix(in srgb, var(--accent) 16%, transparent);
		font-weight: 600;
	}
	.clock {
		position: relative;
		display: flex;
		justify-content: center;
	}
	.time {
		min-height: 72px;
		padding: 0 var(--space-4);
		border: 0;
		border-radius: calc(14px * var(--radius-scale, 1));
		background: transparent;
		color: var(--text);
		font: inherit;
		font-size: 52px;
		font-weight: 300;
		font-variant-numeric: tabular-nums;
		line-height: 1.1;
		cursor: pointer;
	}
	.time:hover {
		background: color-mix(in srgb, var(--text) 7%, transparent);
	}
	.days {
		display: flex;
		flex-wrap: wrap;
		justify-content: center;
		gap: var(--space-2);
	}
	.day {
		width: 42px;
		height: 42px;
		border: 1px solid var(--border);
		border-radius: 50%;
		background: transparent;
		color: var(--text);
		font: inherit;
		font-weight: 600;
		cursor: pointer;
	}
	.day.on {
		border-color: var(--accent);
		background: var(--accent);
		color: var(--on-accent);
	}
	.block {
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: var(--space-3);
	}
	.rows,
	.choices {
		position: relative;
		display: flex;
		flex-direction: column;
		border-top: 1px solid var(--border);
	}
	.row {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		min-height: 48px;
		padding: var(--space-2) var(--space-1);
		border: 0;
		border-bottom: 1px solid var(--border);
		background: transparent;
		color: var(--text);
		font: inherit;
		text-align: left;
		cursor: pointer;
		min-width: 0;
	}
	.row:hover {
		background: color-mix(in srgb, var(--text) 5%, transparent);
	}
	.row-name {
		flex: none;
		max-width: 50%;
		overflow-wrap: break-word;
	}
	.row-value {
		flex: 1 1 auto;
		min-width: 0;
		color: var(--muted);
		text-align: right;
		overflow-wrap: anywhere;
	}
	.choices .row-name {
		flex: 1 1 auto;
		max-width: none;
	}
	.choices .row-value {
		flex: 0 1 auto;
		font-size: var(--text-sm);
	}
	.hidden-input {
		position: absolute;
		left: 50%;
		bottom: 0;
		width: 1px;
		height: 1px;
		opacity: 0;
		pointer-events: none;
		border: 0;
		padding: 0;
	}
	.pre {
		white-space: pre-wrap;
	}
	:is(.day, .time, .row, .chip-btn):focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}
	@media (max-width: 899px) {
		.icon-btn {
			width: 44px;
			min-height: 44px;
		}
		.chip-btn {
			min-height: 44px;
		}
		.day {
			width: 44px;
			height: 44px;
		}
	}
</style>
