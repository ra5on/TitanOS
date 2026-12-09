<script lang="ts">
	// 1.95: one schedule – its rhythm, next and last run, project and skills,
	// the task; change it, pause or resume, run it now (opens the chat of
	// that run), delete it (the danger zone at the end).
	import { untrack } from 'svelte';
	import { api } from '../../api.ts';
	import DangerZone from '../../components/DangerZone.svelte';
	import Icon from '../../components/Icon.svelte';
	import { apiErrorText, t } from '../../i18n/index.svelte.ts';
	import Confirm from '../../nvr/Confirm.svelte';
	import { kyceHref } from '../levels.ts';
	import { moment, rhythm } from '../schedule.ts';
	import type { Schedule } from '../types.ts';

	let {
		id,
		project = '',
		backHref,
		onopenchat,
		ongone,
	}: {
		id: string;
		project?: string;
		backHref: string;
		onopenchat: (id: string) => void;
		/** After deleting: back where it came from. */
		ongone: () => void;
	} = $props();

	let s = $state<Schedule | null>(null),
		zone = $state(''),
		error = $state(''),
		actError = $state(''),
		busy = $state(false),
		asking = $state(false),
		started = $state(false);

	async function load(which: string) {
		error = '';
		try {
			const v = await api.get<{ schedules?: Schedule[]; zone?: string }>('/kyce/schedules');
			zone = v?.zone ?? '';
			s = (v?.schedules ?? []).find((x) => x.id === which) ?? null;
			if (!s) error = t('kyce.schedules.gone');
		} catch (e) {
			error = apiErrorText(e);
		}
	}
	$effect(() => {
		const which = id;
		untrack(() => void load(which));
	});

	const path = $derived('/kyce/schedules/' + encodeURIComponent(id));
	async function act(action: 'pause' | 'resume' | 'run') {
		busy = true;
		actError = '';
		started = false;
		try {
			const v = await api.post<{ chat?: string }>(path + '/' + action, {});
			if (action === 'run') {
				started = true;
				if (v?.chat) onopenchat(v.chat);
			}
			await load(id);
		} catch (e) {
			actError = apiErrorText(e, { detail: true });
		} finally {
			busy = false;
		}
	}
	async function remove() {
		busy = true;
		actError = '';
		try {
			await api.delete(path);
			asking = false;
			ongone();
		} catch (e) {
			actError = apiErrorText(e);
			asking = false;
		} finally {
			busy = false;
		}
	}
	const name = $derived(s ? s.title || s.prompt || t('kyce.schedules.untitled') : '');
</script>

{#if error}
	<p class="notice-error" role="alert">{error}</p>
	<a class="btn" href={backHref}>{t('kyce.back.back')}</a>
{:else if !s}
	<p class="muted" role="status">{t('common.loading')}</p>
{:else}
	<div class="detail">
		<h2 class="name">{name}</h2>
		<dl class="facts">
			<dt>{t('kyce.schedules.rhythm')}</dt>
			<dd>{rhythm(s.form, s.when ?? '')}</dd>
			{#if s.paused}
				<dt>{t('kyce.schedules.state')}</dt>
				<dd>{t('kyce.schedules.paused')}</dd>
			{:else if s.form?.repeat !== 'once' && moment(s.next, zone)}
				<dt>{t('kyce.schedules.nextLabel')}</dt>
				<dd>{moment(s.next, zone)}</dd>
			{/if}
			{#if moment(s.last, zone)}
				<dt>{t('kyce.schedules.lastLabel')}</dt>
				<dd>{moment(s.last, zone)}</dd>
			{/if}
			{#if s.projectName}
				<dt>{t('kyce.schedules.project')}</dt>
				<dd>
					<a href={kyceHref({ view: 'project', project: s.project ?? '' })}>{s.projectName}</a>
				</dd>
			{/if}
			{#if s.skills?.length}
				<dt>{t('kyce.schedules.skillsLabel')}</dt>
				<dd>{s.skills.join(', ')}</dd>
			{/if}
			{#if typeof s.runs === 'number' && s.runs > 0}
				<dt>{t('kyce.schedules.runsLabel')}</dt>
				<dd>{s.runs}</dd>
			{/if}
		</dl>
		{#if s.prompt}
			<h3 class="sub">{t('kyce.schedules.prompt')}</h3>
			<p class="prompt">{s.prompt}</p>
		{/if}
		{#if s.error}<p class="notice-warn">
				{t('kyce.schedules.skippedText', { error: s.error })}
			</p>{/if}
		{#if actError}<p class="notice-error pre" role="alert">{actError}</p>{/if}
		{#if started}<p class="notice-ok" role="status">{t('kyce.schedules.started')}</p>{/if}
		<div class="actions">
			<a
				class="btn"
				href={kyceHref({
					view: 'schedule',
					schedule: s.id,
					edit: true,
					...(project ? { project } : {}),
				})}><Icon name="edit" size={16} />{t('kyce.schedules.change')}</a
			>
			<button
				type="button"
				class="btn"
				disabled={busy}
				onclick={() => void act(s?.paused ? 'resume' : 'pause')}
				><Icon name={s.paused ? 'play' : 'pause'} size={16} />{s.paused
					? t('kyce.schedules.resume')
					: t('kyce.schedules.pause')}</button
			>
			<button type="button" class="btn btn-primary" disabled={busy} onclick={() => void act('run')}
				><Icon name="play" size={16} />{t('kyce.schedules.runNow')}</button
			>
			{#if s.lastChat}
				<button type="button" class="btn" onclick={() => onopenchat(s?.lastChat ?? '')}
					><Icon name="chat" size={16} />{t('kyce.schedules.openLast')}</button
				>
			{/if}
		</div>
		<DangerZone hint={t('kyce.schedules.deleteHint')}>
			<button type="button" class="btn btn-danger" disabled={busy} onclick={() => (asking = true)}
				><Icon name="trash" size={16} />{t('kyce.schedules.delete')}</button
			>
		</DangerZone>
	</div>
{/if}

{#if asking && s}
	<Confirm
		title={t('kyce.schedules.deleteTitle')}
		text={t('kyce.schedules.deleteText', { name })}
		confirm={t('common.delete')}
		danger
		{busy}
		onconfirm={() => void remove()}
		onclose={() => (asking = false)}
	/>
{/if}

<style>
	.detail {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		min-width: 0;
	}
	.name {
		margin: 0;
		font-size: var(--text-xl, 1.3rem);
		overflow-wrap: anywhere;
	}
	.facts {
		display: grid;
		grid-template-columns: max-content minmax(0, 1fr);
		gap: var(--space-1-5) var(--space-4);
		margin: 0;
	}
	.facts dt {
		color: var(--muted);
	}
	.facts dd {
		margin: 0;
		overflow-wrap: anywhere;
	}
	.sub {
		margin: 0;
		font-size: var(--text-md);
	}
	.prompt {
		margin: 0;
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}
	.pre {
		white-space: pre-wrap;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.actions .btn {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1-5);
		text-decoration: none;
	}
	@media (max-width: 479px) {
		.facts {
			grid-template-columns: minmax(0, 1fr);
		}
		.facts dd {
			margin-bottom: var(--space-1);
		}
	}
</style>
