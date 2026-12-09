<script lang="ts">
	// 1.95: a new project or its name, notes and color; a new one can start
	// with points, one per line. Deleting is in the danger zone at the end:
	// the dialog says that its schedules go with it and its chats stay.
	import { untrack } from 'svelte';
	import { api } from '../../api.ts';
	import DangerZone from '../../components/DangerZone.svelte';
	import Icon from '../../components/Icon.svelte';
	import { radioKeys } from '../../radio-group.ts';
	import { apiErrorText, t } from '../../i18n/index.svelte.ts';
	import Confirm from '../../nvr/Confirm.svelte';
	import type { Project } from '../types.ts';
	import { deleteText, linesToItems } from './project.ts';

	const FALLBACK = [
		'#544cf2',
		'#0a84ff',
		'#30b0c7',
		'#34c759',
		'#ff9f0a',
		'#ff453a',
		'#bf5af2',
		'#8e8e93',
	];

	let {
		id,
		backHref,
		onsaved,
		ondeleted,
	}: {
		/** '' for a new project. */
		id: string;
		backHref: string;
		onsaved: (p: Project) => void;
		ondeleted: () => void;
	} = $props();

	let loaded = $state(false),
		error = $state(''),
		formError = $state(''),
		busy = $state(false),
		asking = $state(false),
		project = $state<Project | null>(null),
		colors = $state<string[]>(FALLBACK),
		name = $state(''),
		notes = $state(''),
		color = $state(FALLBACK[0]),
		points = $state('');

	$effect(() => {
		const which = id;
		untrack(() => void load(which));
	});
	async function load(which: string) {
		loaded = false;
		error = '';
		try {
			const v = await api.get<{ projects?: Project[]; colors?: string[] }>('/kyce/projects');
			if (v?.colors?.length) colors = v.colors;
			if (which) {
				const p = (v?.projects ?? []).find((x) => x.id === which);
				if (!p) {
					error = t('kyce.projects.gone');
					return;
				}
				project = p;
				name = p.name ?? '';
				notes = p.notes ?? '';
				color = p.color || colors[0];
			} else {
				project = null;
				name = notes = points = '';
				color = colors[0];
			}
			loaded = true;
		} catch (e) {
			error = apiErrorText(e);
		}
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		formError = '';
		if (!name.trim()) {
			formError = t('kyce.projects.err.name');
			return;
		}
		busy = true;
		try {
			const body: Record<string, unknown> = { name: name.trim(), notes: notes.trim(), color };
			let saved: Project;
			if (id) saved = await api.put<Project>('/kyce/projects/' + encodeURIComponent(id), body);
			else
				saved = await api.post<Project>('/kyce/projects', { ...body, items: linesToItems(points) });
			onsaved(saved);
		} catch (err) {
			formError = apiErrorText(err, { detail: true });
		} finally {
			busy = false;
		}
	}
	async function remove() {
		busy = true;
		formError = '';
		try {
			await api.delete('/kyce/projects/' + encodeURIComponent(id));
			asking = false;
			ondeleted();
		} catch (err) {
			formError = apiErrorText(err);
			asking = false;
		} finally {
			busy = false;
		}
	}
</script>

{#if error}
	<p class="notice-error" role="alert">{error}</p>
	<a class="btn" href={backHref}>{t('kyce.back.back')}</a>
{:else if !loaded}
	<p class="muted" role="status">{t('common.loading')}</p>
{:else}
	<form class="pform" onsubmit={save}>
		<label class="field-row">
			<span>{t('kyce.projects.name')}</span>
			<input class="field" bind:value={name} maxlength="60" required />
		</label>
		<label class="field-row">
			<span>{t('kyce.projects.notes')}</span>
			<textarea
				class="field"
				rows="5"
				bind:value={notes}
				maxlength="4000"
				placeholder={t('kyce.projects.notesExample')}></textarea>
		</label>
		{#if !id}
			<label class="field-row">
				<span>{t('kyce.projects.points')}</span>
				<textarea class="field" rows="4" bind:value={points}></textarea>
			</label>
		{/if}
		<fieldset>
			<legend>{t('kyce.projects.color')}</legend>
			<!-- svelte-ignore a11y_interactive_supports_focus -->
			<div
				class="swatches"
				role="radiogroup"
				aria-label={t('kyce.projects.color')}
				onkeydown={radioKeys}
			>
				{#each colors as c, i (c)}
					<button
						type="button"
						role="radio"
						class="swatch"
						class:on={color === c}
						style:background={c}
						aria-checked={color === c}
						aria-label={t('kyce.projects.colorN', { n: String(i + 1) })}
						tabindex={color === c || (!colors.includes(color) && i === 0) ? 0 : -1}
						onclick={() => (color = c)}
						>{#if color === c}<Icon name="check" size={16} />{/if}</button
					>
				{/each}
			</div>
		</fieldset>
		{#if formError}<p class="notice-error pre" role="alert">{formError}</p>{/if}
		<div class="actions">
			<a class="btn" href={backHref}>{t('common.cancel')}</a>
			<button type="submit" class="btn btn-primary" disabled={busy}
				>{id ? t('common.save') : t('kyce.projects.create')}</button
			>
		</div>
		{#if id && project}
			<DangerZone hint={deleteText(project)}>
				<button type="button" class="btn btn-danger" disabled={busy} onclick={() => (asking = true)}
					><Icon name="trash" size={16} />{t('kyce.projects.delete')}</button
				>
			</DangerZone>
		{/if}
	</form>
{/if}

{#if asking && project}
	<Confirm
		title={t('kyce.projects.deleteTitle')}
		text={deleteText(project)}
		confirm={t('common.delete')}
		danger
		{busy}
		onconfirm={() => void remove()}
		onclose={() => (asking = false)}
	/>
{/if}

<style>
	.pform {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
		min-width: 0;
	}
	.field-row {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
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
	}
	legend {
		margin-bottom: var(--space-1-5);
		padding: 0;
	}
	.swatches {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.swatch {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		width: 40px;
		height: 40px;
		border: 2px solid transparent;
		border-radius: 50%;
		color: #fff;
		cursor: pointer;
	}
	.swatch.on {
		border-color: var(--text);
	}
	.swatch:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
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
