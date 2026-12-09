<script lang="ts">
	// 1.95: create or change a schedule, chosen instead of typed (as Kyce for
	// Android 0.27): the repetition as chips (Einmal, Alle …, Täglich,
	// Werktags, Wöchentlich, Monatlich), then date and time with a tap, the
	// stepper of "Alle …", the weekdays as chips, the day of the month; the
	// skills as chips (at most 5) and the project. The form builds the
	// machine form of `when` (lib/kyce/schedule.ts); titand checks it again
	// and answers in German.
	import { untrack } from 'svelte';
	import { api } from '../../api.ts';
	import Stepper from '../../components/Stepper.svelte';
	import Segments from '../../components/Segments.svelte';
	import { apiErrorText, t } from '../../i18n/index.svelte.ts';
	import {
		DAYS,
		REPEATS,
		WhenError,
		dayText,
		isoDay,
		monthDays,
		rhythm,
		startState,
		stepEvery,
		whenOf,
		type Repeat,
		type WhenState,
	} from '../schedule.ts';
	import type { Project, Schedule, SkillInfo } from '../types.ts';
	import ChoiceChips from './ChoiceChips.svelte';
	import PickField from './PickField.svelte';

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
		skillsFull = $state(false);

	$effect(() => {
		const which = id;
		const start = project;
		untrack(() => void load(which, start));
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

	const repeatOptions = $derived(
		REPEATS.map((r) => ({ value: r, label: t(('kyce.repeat.' + r) as 'kyce.repeat.once') })),
	);
	const dayOptions = $derived(
		DAYS.map((d) => ({ value: d, label: t(('kyce.day.' + d) as 'kyce.day.mo') })),
	);
	const everyText = $derived(
		w.unit === 'm'
			? t('kyce.when.everyMinutes', { n: String(w.every) })
			: w.every === 1
				? t('kyce.when.everyHour')
				: t('kyce.when.everyHours', { n: String(w.every) }),
	);
	// What the choice says, in words, as the list will show it.
	const preview = $derived.by(() => {
		try {
			whenOf(w);
		} catch {
			return '';
		}
		return rhythm({
			repeat: w.repeat,
			date: w.date,
			time: w.time,
			every: w.every,
			unit: w.unit,
			days: w.days,
			monthDay: w.monthDay,
		});
	});

	function setRepeat(r: Repeat) {
		// What was chosen (time, date) stays across a change.
		w = { ...w, repeat: r };
	}
	function setUnit(u: 'm' | 'h') {
		w = { ...w, unit: u, every: u === 'm' ? 30 : 2 };
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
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
</script>

{#if error}
	<p class="notice-error" role="alert">{error}</p>
	<a class="btn" href={backHref}>{t('kyce.back.back')}</a>
{:else if !loaded}
	<p class="muted" role="status">{t('common.loading')}</p>
{:else}
	<form class="sform" onsubmit={save}>
		<label class="field-row">
			<span>{t('kyce.schedules.titleField')}</span>
			<input class="field" bind:value={title} maxlength="80" />
		</label>
		<label class="field-row">
			<span>{t('kyce.schedules.prompt')}</span>
			<textarea
				class="field"
				rows="4"
				bind:value={prompt}
				maxlength="4000"
				placeholder={t('kyce.schedules.promptExample')}></textarea>
		</label>

		<fieldset>
			<legend>{t('kyce.schedules.repeat')}</legend>
			<ChoiceChips
				label={t('kyce.schedules.repeat')}
				options={repeatOptions}
				bind:value={() => w.repeat, (r) => setRepeat(r as Repeat)}
			/>
		</fieldset>

		<div class="when">
			{#if w.repeat === 'once'}
				<div class="pair">
					<PickField
						type="date"
						label={t('kyce.when.dateLabel')}
						min={today}
						bind:value={w.date}
						text={dayText(w.date) || t('kyce.when.pickDate')}
					/>
					<PickField
						type="time"
						label={t('kyce.when.timeLabel')}
						bind:value={w.time}
						text={w.time ? t('kyce.when.timeText', { time: w.time }) : t('kyce.when.pickTime')}
					/>
				</div>
			{:else if w.repeat === 'every'}
				<Segments
					label={t('kyce.when.unit')}
					options={[
						{ value: 'm', label: t('kyce.when.minutes') },
						{ value: 'h', label: t('kyce.when.hours') },
					]}
					value={w.unit}
					onchange={(u) => setUnit(u as 'm' | 'h')}
				/>
				<div class="stepper-row">
					<Stepper
						label={t('kyce.when.interval')}
						value={everyText}
						ondown={() => (w = { ...w, every: stepEvery(w, -1) })}
						onup={() => (w = { ...w, every: stepEvery(w, 1) })}
						canDown={stepEvery(w, -1) !== w.every}
						canUp={stepEvery(w, 1) !== w.every}
					/>
				</div>
				<p class="muted hint">{t('kyce.when.minHint')}</p>
			{:else}
				{#if w.repeat === 'weekly'}
					<fieldset>
						<legend>{t('kyce.when.weekdays')}</legend>
						<ChoiceChips
							label={t('kyce.when.weekdays')}
							multiple
							max={7}
							options={dayOptions}
							bind:values={() => w.days, (d) => (w = { ...w, days: d })}
						/>
					</fieldset>
				{/if}
				{#if w.repeat === 'monthly'}
					<label class="field-row">
						<span>{t('kyce.when.monthDay')}</span>
						<select
							class="field"
							bind:value={() => w.monthDay, (v) => (w = { ...w, monthDay: Number(v) })}
						>
							{#each monthDays() as d (d.value)}
								<option value={d.value}>{d.label}</option>
							{/each}
						</select>
					</label>
					<p class="muted hint">{t('kyce.when.monthHint')}</p>
				{/if}
				<div class="pair">
					<PickField
						type="time"
						label={t('kyce.when.timeLabel')}
						bind:value={w.time}
						text={w.time ? t('kyce.when.timeText', { time: w.time }) : t('kyce.when.pickTime')}
					/>
				</div>
			{/if}
			{#if preview}<p class="preview">{preview}</p>{/if}
			{#if zone}<p class="muted hint">{t('kyce.schedules.zone', { zone })}</p>{/if}
		</div>

		{#if skills.length}
			<fieldset>
				<legend>{t('kyce.schedules.skills')}</legend>
				<ChoiceChips
					label={t('kyce.schedules.skills')}
					multiple
					max={5}
					options={skills.map((s) => ({ value: s.name, label: s.name }))}
					bind:values={chosenSkills}
					onfull={() => (skillsFull = true)}
				/>
				{#if skillsFull}<p class="muted hint" role="status">{t('kyce.schedules.skillsMax')}</p>{/if}
			</fieldset>
		{/if}

		<label class="field-row">
			<span>{t('kyce.schedules.project')}</span>
			<select class="field" bind:value={chosenProject}>
				<option value="">{t('kyce.schedules.noProject')}</option>
				{#each projects as p (p.id)}
					<option value={p.id}>{p.name}</option>
				{/each}
			</select>
		</label>
		<p class="muted hint">{t('kyce.schedules.projectHint')}</p>

		{#if formError}<p class="notice-error pre" role="alert">{formError}</p>{/if}
		<div class="actions">
			<a class="btn" href={backHref}>{t('common.cancel')}</a>
			<button type="submit" class="btn btn-primary" disabled={busy}
				>{id === 'new' ? t('kyce.schedules.create') : t('common.save')}</button
			>
		</div>
	</form>
{/if}

<style>
	.sform {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
		min-width: 0;
	}
	.field-row {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		min-width: 0;
	}
	.field {
		width: 100%;
		box-sizing: border-box;
	}
	textarea {
		resize: vertical;
		overflow-wrap: anywhere;
	}
	fieldset {
		margin: 0;
		padding: 0;
		border: 0;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: var(--space-1-5);
	}
	legend {
		margin-bottom: var(--space-1-5);
		padding: 0;
	}
	.when {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		padding: var(--space-3);
		border: 1px solid var(--border);
		border-radius: calc(12px * var(--radius-scale, 1));
		min-width: 0;
	}
	.pair {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(min(100%, 12rem), 1fr));
		gap: var(--space-3);
	}
	.stepper-row {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	.hint {
		margin: 0;
		font-size: var(--text-sm);
		overflow-wrap: break-word;
	}
	.preview {
		margin: 0;
		font-weight: 600;
		overflow-wrap: break-word;
	}
	.pre {
		white-space: pre-wrap;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		justify-content: flex-end;
		gap: var(--space-2);
	}
	.actions .btn {
		display: inline-flex;
		align-items: center;
		text-decoration: none;
	}
</style>
