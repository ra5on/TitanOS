<script lang="ts">
	// 1.94: Kyce's schedules (docs/KYCE.md "Zeitpläne") – a question Kyce
	// answers by itself at a time, with the next run, pause/resume, "Jetzt
	// ausführen" (opens the chat of that run) and delete. A new schedule
	// takes `when` in the forms titand reads; the field explains them.
	import { api } from '../../api.ts';
	import Icon from '../../components/Icon.svelte';
	import SettingGroup from '../../components/settings/SettingGroup.svelte';
	import Confirm from '../../nvr/Confirm.svelte';
	import { apiErrorText, t } from '../../i18n/index.svelte.ts';
	import { longDate } from '../logic.ts';
	import type { Schedule, SkillInfo } from '../types.ts';

	let { limit = 30, onopenchat }: { limit?: number; onopenchat: (id: string) => void } = $props();

	let list = $state<Schedule[] | null>(null),
		zone = $state(''),
		error = $state(''),
		busy = $state(''),
		rowError = $state<Record<string, string>>({}),
		asking = $state<Schedule | null>(null),
		creating = $state(false),
		form = $state({ title: '', when: '', prompt: '', skills: [] as string[] }),
		formError = $state(''),
		skills = $state<SkillInfo[]>([]);

	function load() {
		api.get<{ schedules?: Schedule[]; zone?: string }>('/kyce/schedules').then(
			(v) => {
				list = (v?.schedules ?? []).filter((s) => !!s?.id);
				zone = v?.zone ?? '';
				error = '';
			},
			(e) => {
				list ??= [];
				error = apiErrorText(e);
			},
		);
	}
	$effect(load);
	$effect(() => {
		if (!creating) return;
		api.get<{ skills?: SkillInfo[] }>('/kyce/skills').then(
			(v) => (skills = (v?.skills ?? []).filter((s) => !!s?.name)),
			() => (skills = []),
		);
	});

	const path = (id: string) => '/kyce/schedules/' + encodeURIComponent(id);
	async function act(s: Schedule, action: 'pause' | 'resume' | 'run') {
		busy = s.id;
		rowError = { ...rowError, [s.id]: '' };
		try {
			const v = await api.post<{ chat?: string } & Partial<Schedule>>(
				path(s.id) + '/' + action,
				{},
			);
			if (action === 'run' && v?.chat) onopenchat(v.chat);
			load();
		} catch (e) {
			rowError = { ...rowError, [s.id]: apiErrorText(e, { detail: true }) };
		} finally {
			busy = '';
		}
	}
	async function remove() {
		if (!asking) return;
		const s = asking;
		busy = s.id;
		try {
			await api.delete(path(s.id));
			asking = null;
			load();
		} catch (e) {
			rowError = { ...rowError, [s.id]: apiErrorText(e) };
			asking = null;
		} finally {
			busy = '';
		}
	}
	async function create(e: SubmitEvent) {
		e.preventDefault();
		busy = 'new';
		formError = '';
		try {
			await api.post('/kyce/schedules', {
				when: form.when.trim(),
				prompt: form.prompt.trim(),
				...(form.title.trim() ? { title: form.title.trim() } : {}),
				...(form.skills.length ? { skills: form.skills } : {}),
			});
			creating = false;
			form = { title: '', when: '', prompt: '', skills: [] };
			load();
		} catch (err) {
			formError = apiErrorText(err, { detail: true });
		} finally {
			busy = '';
		}
	}
	const full = $derived((list?.length ?? 0) >= limit);
</script>

<p class="muted intro">{t('kyce.schedules.intro')}</p>
{#if error}<p class="notice-error" role="alert">{error}</p>{/if}

{#if creating}
	<SettingGroup id="kyce-schedule-new" title={t('kyce.schedules.new')}>
		<form class="form" onsubmit={create}>
			<label>
				<span>{t('kyce.schedules.titleField')}</span>
				<input class="field" bind:value={form.title} maxlength="120" />
			</label>
			<label>
				<span>{t('kyce.schedules.when')}</span>
				<input
					class="field mono"
					bind:value={form.when}
					required
					placeholder={t('kyce.schedules.whenExample')}
					aria-describedby="kyce-when-help"
				/>
			</label>
			<div class="help" id="kyce-when-help">
				<p>{t('kyce.schedules.whenHelp')}</p>
				<ul>
					<li>
						<code>in 30m</code> · <code>in 2h</code> · <code>in 1d</code> – {t(
							'kyce.schedules.form.in',
						)}
					</li>
					<li><code>every 30m</code> · <code>every 2h</code> – {t('kyce.schedules.form.every')}</li>
					<li><code>daily 07:30</code> – {t('kyce.schedules.form.daily')}</li>
					<li><code>weekdays 07:30</code> – {t('kyce.schedules.form.weekdays')}</li>
					<li><code>weekly mo 07:30</code> – {t('kyce.schedules.form.weekly')}</li>
					<li><code>2026-12-24T18:00</code> – {t('kyce.schedules.form.once')}</li>
				</ul>
				{#if zone}<p>{t('kyce.schedules.zone', { zone })}</p>{/if}
			</div>
			<label>
				<span>{t('kyce.schedules.prompt')}</span>
				<textarea class="field" rows="4" bind:value={form.prompt} required></textarea>
			</label>
			{#if skills.length}
				<fieldset>
					<legend>{t('kyce.schedules.skills')}</legend>
					{#each skills as sk (sk.name)}
						<label class="check"
							><input type="checkbox" value={sk.name} bind:group={form.skills} /><span
								>{sk.name}</span
							></label
						>
					{/each}
				</fieldset>
			{/if}
			{#if formError}<p class="notice-error pre" role="alert">{formError}</p>{/if}
			<div class="actions">
				<button
					type="button"
					class="btn"
					disabled={busy === 'new'}
					onclick={() => (creating = false)}>{t('common.cancel')}</button
				>
				<button
					type="submit"
					class="btn btn-primary"
					disabled={busy === 'new' || !form.when.trim() || !form.prompt.trim()}
					>{t('kyce.schedules.create')}</button
				>
			</div>
		</form>
	</SettingGroup>
{:else}
	<SettingGroup id="kyce-schedules" title={t('kyce.schedules.title')}>
		{#snippet tools()}
			<button
				type="button"
				class="btn btn-primary"
				disabled={full}
				onclick={() => {
					formError = '';
					creating = true;
				}}><Icon name="plus" size={16} />{t('kyce.schedules.add')}</button
			>
		{/snippet}
		{#if full}<p class="muted">{t('kyce.schedules.full', { n: String(limit) })}</p>{/if}
		{#if list === null}
			<p class="muted" role="status">{t('common.loading')}</p>
		{:else if !list.length}
			<p class="muted">{t('kyce.schedules.none')}</p>
		{:else}
			<ul class="list">
				{#each list as s (s.id)}
					<li class="sched" class:paused={s.paused}>
						<div class="head">
							<strong class="name">{s.title || s.prompt || t('kyce.schedules.untitled')}</strong>
							{#if s.paused}<span class="chip">{t('kyce.schedules.paused')}</span>{/if}
						</div>
						<!-- `line` is the summary for the model (id, ISO time); the page shows the
						     expression and the skills itself. -->
						{#if s.when}<p class="line">{s.when}</p>{/if}
						{#if s.skills?.length}<p class="skills-of">
								{t('kyce.schedules.withSkills', { list: s.skills.join(', ') })}
							</p>{/if}
						{#if s.prompt && s.title}<p class="prompt">{s.prompt}</p>{/if}
						<p class="meta">
							{#if !s.paused && longDate(s.next)}<span
									>{t('kyce.schedules.next', { date: longDate(s.next) })}</span
								>{/if}
							{#if longDate(s.last)}<span
									>{t('kyce.schedules.last', { date: longDate(s.last) })}</span
								>{/if}
							{#if typeof s.runs === 'number' && s.runs > 0}<span
									>{s.runs === 1
										? t('kyce.schedules.runsOne')
										: t('kyce.schedules.runs', { n: String(s.runs) })}</span
								>{/if}
						</p>
						{#if s.error}<p class="notice-error small">{s.error}</p>{/if}
						{#if rowError[s.id]}<p class="notice-error small pre" role="alert">
								{rowError[s.id]}
							</p>{/if}
						<div class="actions">
							<button
								type="button"
								class="btn"
								disabled={busy === s.id}
								onclick={() => void act(s, s.paused ? 'resume' : 'pause')}
								><Icon name={s.paused ? 'play' : 'pause'} size={16} />{s.paused
									? t('kyce.schedules.resume')
									: t('kyce.schedules.pause')}</button
							>
							<button
								type="button"
								class="btn"
								disabled={busy === s.id}
								onclick={() => void act(s, 'run')}
								><Icon name="play" size={16} />{t('kyce.schedules.runNow')}</button
							>
							{#if s.lastChat}
								<button type="button" class="btn" onclick={() => onopenchat(s.lastChat ?? '')}
									><Icon name="chat" size={16} />{t('kyce.schedules.openLast')}</button
								>
							{/if}
							<button
								type="button"
								class="btn btn-danger-outline"
								disabled={busy === s.id}
								onclick={() => (asking = s)}
								><Icon name="trash" size={16} />{t('common.delete')}</button
							>
						</div>
					</li>
				{/each}
			</ul>
		{/if}
	</SettingGroup>
{/if}

{#if asking}
	<Confirm
		title={t('kyce.schedules.deleteTitle')}
		text={t('kyce.schedules.deleteText', {
			name: asking.title || asking.prompt || t('kyce.schedules.untitled'),
		})}
		confirm={t('common.delete')}
		danger
		busy={busy === asking.id}
		onconfirm={() => void remove()}
		onclose={() => (asking = null)}
	/>
{/if}

<style>
	.intro {
		margin: 0 0 var(--space-3);
		overflow-wrap: break-word;
	}
	.form {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		min-width: 0;
	}
	.form label:not(.check) {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
	}
	.form .field {
		width: 100%;
		box-sizing: border-box;
	}
	textarea {
		resize: vertical;
		overflow-wrap: anywhere;
	}
	.help {
		margin-top: calc(-1 * var(--space-2));
		color: color-mix(in srgb, var(--text) 80%, var(--muted));
		font-size: var(--text-sm);
		overflow-wrap: break-word;
	}
	.help p {
		margin: 0 0 var(--space-1);
	}
	.help ul {
		margin: 0 0 var(--space-1);
		padding-left: var(--space-4);
	}
	.help code {
		font-family: var(--font-mono);
		white-space: nowrap;
	}
	fieldset {
		margin: 0;
		padding: 0;
		border: 0;
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-3);
	}
	legend {
		margin-bottom: var(--space-1);
	}
	.check {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1-5);
		min-height: 36px;
		overflow-wrap: anywhere;
	}
	.list {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.sched {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		padding: var(--space-3) 0;
		border-bottom: 1px solid var(--border);
		min-width: 0;
	}
	.sched p {
		margin: 0;
	}
	.head {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	.name {
		overflow-wrap: anywhere;
	}
	.line {
		font-family: var(--font-mono);
		font-size: var(--text-sm);
		overflow-wrap: anywhere;
	}
	.skills-of {
		font-size: var(--text-sm);
		overflow-wrap: anywhere;
	}
	.prompt {
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}
	.meta {
		display: flex;
		flex-wrap: wrap;
		gap: 0 var(--space-3);
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.small {
		font-size: var(--text-sm);
	}
	.pre {
		white-space: pre-wrap;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		margin-top: var(--space-1);
	}
	.actions .btn,
	:global(.sgroup-tools) .btn {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1-5);
	}
</style>
