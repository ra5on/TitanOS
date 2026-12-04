<script lang="ts">
	// 1.83 (AP H.5, H.6): Aufträge › "Neu aus Vorlage". The templates the
	// account may use (built in and its own) with what each does, its
	// autonomy profile and a note on its risk; one is made into a task in
	// one step with its time, weekday or place. Own templates are exported
	// as JSON (the server leaves out every secret) and imported (checked by
	// the server); an own template is deleted after a plain question.
	// Watchers name recommended monitoring rules an owner or administrator
	// may create along with the task.
	import { onMount } from 'svelte';
	import Icon from '#lib/components/Icon.svelte';
	import Dialog from '#lib/components/Dialog.svelte';
	import { apiErrorText, i18n, t, type MessageKey } from '#lib/i18n/index.svelte.ts';
	import {
		listTemplates,
		taskFromTemplate,
		exportTemplate,
		importTemplate,
		deleteTemplate,
		type Task,
		type TaskTemplate,
	} from './api.ts';

	let {
		admin = false,
		onclose,
		onmade,
	}: {
		admin?: boolean;
		onclose: () => void;
		onmade?: (task: Task) => void;
	} = $props();

	const m = (key: string, v?: Record<string, string | number>) =>
		t(('pa.tpl.' + key) as MessageKey, v);
	let templates = $state<TaskTemplate[] | null>(null),
		error = $state(''),
		notice = $state(''),
		busy = $state(false),
		chosen = $state<TaskTemplate | null>(null),
		removing = $state<TaskTemplate | null>(null),
		title = $state(''),
		time = $state(''),
		day = $state(1),
		place = $state(''),
		rules = $state(true);
	const en = $derived(i18n.locale === 'en');
	// Monday first, as in the calendar.
	const week = [1, 2, 3, 4, 5, 6, 0];

	async function load() {
		try {
			const list = await listTemplates();
			templates = Array.isArray(list) ? list : [];
		} catch (e) {
			error = apiErrorText(e);
			templates = [];
		}
	}
	onMount(() => void load());

	const name = (tpl: TaskTemplate) => (en && tpl.titleEn ? tpl.titleEn : tpl.title);
	const about = (tpl: TaskTemplate) => (en && tpl.aboutEn ? tpl.aboutEn : tpl.about) ?? '';
	const risk = (tpl: TaskTemplate) => (en && tpl.riskEn ? tpl.riskEn : tpl.risk) || m('riskCustom');
	const plan = (tpl: TaskTemplate) => (en && tpl.planEn?.length ? tpl.planEn : tpl.plan) ?? [];
	const param = (tpl: TaskTemplate, key: string) => tpl.params?.find((p) => p.key === key);

	function choose(tpl: TaskTemplate) {
		error = notice = '';
		chosen = tpl;
		title = name(tpl);
		time = param(tpl, 'time')?.default || tpl.repeat.times?.[0] || '08:00';
		day = Number(param(tpl, 'day')?.default ?? tpl.repeat.days?.[0] ?? 1);
		place = param(tpl, 'place')?.default ?? '';
		rules = true;
	}

	async function create(e: SubmitEvent) {
		e.preventDefault();
		if (!chosen || busy) return;
		busy = true;
		error = '';
		const params: { time?: string; day?: number; place?: string } = {};
		if (param(chosen, 'time')) params.time = time;
		if (param(chosen, 'day')) params.day = day;
		if (param(chosen, 'place') && place.trim()) params.place = place.trim();
		try {
			const out = await taskFromTemplate({
				template: chosen.id,
				params,
				title: title.trim() !== name(chosen) ? title.trim() : undefined,
				lang: en ? 'en' : 'de',
				rules: admin && !!chosen.rules?.length && rules,
			});
			onmade?.(out.task);
			onclose();
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = false;
		}
	}

	async function download(tpl: TaskTemplate) {
		error = notice = '';
		try {
			await exportTemplate(tpl.id);
		} catch (e) {
			error = apiErrorText(e);
		}
	}

	async function upload(e: Event) {
		const input = e.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		input.value = '';
		if (!file) return;
		error = notice = '';
		let doc: unknown;
		try {
			doc = JSON.parse(await file.text());
		} catch {
			error = m('importBad');
			return;
		}
		if (!doc || typeof doc !== 'object' || Array.isArray(doc)) {
			error = m('importBad');
			return;
		}
		busy = true;
		try {
			const tpl = await importTemplate(doc as Record<string, unknown>);
			notice = m('imported', { title: tpl.title });
			await load();
		} catch (err) {
			error = apiErrorText(err);
		} finally {
			busy = false;
		}
	}

	async function remove() {
		const tpl = removing;
		if (!tpl) return;
		busy = true;
		error = '';
		try {
			await deleteTemplate(tpl.id);
			removing = null;
			await load();
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = false;
		}
	}
</script>

<Dialog
	title={removing ? m('delete') : chosen ? name(chosen) : m('title')}
	locked={busy}
	wide
	{onclose}
>
	{#if removing}
		<p>{m('deleteText', { title: name(removing) })}</p>
		{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
		<div class="dialog-actions">
			<button type="button" class="btn" disabled={busy} onclick={() => (removing = null)}
				>{t('common.cancel')}</button
			>
			<button type="button" class="btn btn-danger" disabled={busy} onclick={() => void remove()}
				>{m('delete')}</button
			>
		</div>
	{:else if chosen}
		<form class="pa-tpl-form" onsubmit={create} data-tpl-form={chosen.id}>
			{#if about(chosen)}<p class="pa-tpl-about">{about(chosen)}</p>{/if}
			<p class="pa-tpl-line">
				<Icon name="shield" size={15} />{m('autonomy.' + (chosen.autonomy || 'custom'))}
			</p>
			<p class="pa-tpl-risk" data-tpl-risk>
				<Icon name="warning" size={15} /><span><b>{m('risk')}:</b> {risk(chosen)}</span>
			</p>
			{#if plan(chosen).length}
				<div class="pa-tpl-plan">
					<b>{m('plan')}</b>
					<ol>
						{#each plan(chosen) as step, i (i)}<li>{step}</li>{/each}
					</ol>
				</div>
			{/if}
			<p class="pa-tpl-line">
				<Icon name="clock" size={15} />{m('limits', {
					minutes: chosen.limits?.minutes || 15,
				})}
			</p>
			<label class="pa-tpl-field"
				>{m('name')}<input class="field" required maxlength="120" bind:value={title} /></label
			>
			{#if param(chosen, 'day')}
				<label class="pa-tpl-field"
					>{m('day')}<select class="field" bind:value={day} data-tpl-day
						>{#each week as d (d)}<option value={d}>{t(('pa.task.day.' + d) as MessageKey)}</option
							>{/each}</select
					></label
				>
			{/if}
			{#if param(chosen, 'time')}
				<label class="pa-tpl-field"
					>{m('time')}<input
						class="field"
						type="time"
						required
						bind:value={time}
						data-tpl-time
					/></label
				>
			{/if}
			{#if param(chosen, 'place')}
				{@const p = param(chosen, 'place')}
				<label class="pa-tpl-field"
					>{m('place')}<input
						class="field"
						maxlength="80"
						bind:value={place}
						placeholder={en && p?.emptyEn ? p.emptyEn : (p?.empty ?? '')}
						data-tpl-place
					/></label
				>
			{/if}
			{#if admin && chosen.rules?.length}
				<label class="pa-tpl-check"
					><input type="checkbox" bind:checked={rules} data-tpl-rules />
					<span>{m('rules', { n: chosen.rules.length })}</span></label
				>
			{/if}
			<p class="hint">{t('pa.task.rights' as MessageKey)}</p>
			{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
			<div class="dialog-actions">
				<button type="button" class="btn" disabled={busy} onclick={() => (chosen = null)}
					>{m('back')}</button
				>
				<button type="submit" class="btn btn-primary" disabled={busy || !title.trim()}
					>{m('create')}</button
				>
			</div>
		</form>
	{:else}
		<p class="pa-tpl-about">{m('intro')}</p>
		{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
		{#if notice}<p class="pa-tpl-notice" role="status">
				<Icon name="check" size={15} />{notice}
			</p>{/if}
		{#if !templates}
			<p role="status">{t('common.loading')}</p>
		{:else if !templates.length}
			<p>{m('none')}</p>
		{:else}
			<ul class="pa-tpl-list" data-tpl-list>
				{#each templates as tpl (tpl.id)}
					<li>
						<button class="pa-tpl-main" onclick={() => choose(tpl)} data-tpl={tpl.id}
							><b>{name(tpl)}</b>{#if about(tpl)}<small>{about(tpl)}</small>{/if}<small
								class="pa-tpl-tags"
								>{#if tpl.own}<span><Icon name="person" size={13} />{m('own')}</span
									>{/if}{#if tpl.needs?.includes('admin')}<span
										><Icon name="lock" size={13} />{m('admin')}</span
									>{/if}{#if tpl.needs?.includes('mail')}<span
										><Icon name="mail" size={13} />{m('mail')}</span
									>{/if}<span
									><Icon name="shield" size={13} />{m(
										'autonomy.' + (tpl.autonomy || 'custom'),
									)}</span
								></small
							></button
						>
						<div class="pa-tpl-actions">
							<button
								class="pa-icon"
								title={m('export')}
								aria-label={m('exportOf', { title: name(tpl) })}
								onclick={() => void download(tpl)}><Icon name="download" size={16} /></button
							>
							{#if tpl.own}<button
									class="pa-icon"
									title={m('delete')}
									aria-label={m('deleteOf', { title: name(tpl) })}
									onclick={() => (removing = tpl)}
									data-tpl-delete><Icon name="trash" size={16} /></button
								>{/if}
						</div>
					</li>
				{/each}
			</ul>
		{/if}
		<label class="pa-button pa-tpl-import"
			><Icon name="upload" size={15} />{m('import')}<input
				type="file"
				accept="application/json,.json"
				disabled={busy}
				onchange={upload}
				data-tpl-import
			/></label
		>
		<p class="hint">{m('importHint')}</p>
		<div class="dialog-actions">
			<button type="button" class="btn" onclick={onclose}>{t('common.close')}</button>
		</div>
	{/if}
</Dialog>

<style>
	.pa-tpl-about {
		margin: 0 0 8px;
		overflow-wrap: anywhere;
	}
	.pa-tpl-list {
		list-style: none;
		margin: 0 0 10px;
		padding: 0;
		display: grid;
		gap: 2px;
		border-radius: 12px;
		overflow: clip;
	}
	.pa-tpl-list li {
		display: flex;
		align-items: center;
		gap: 6px;
		padding: 6px 8px;
		background: color-mix(in srgb, var(--pa-text, var(--text)) 6%, transparent);
	}
	.pa-tpl-main {
		flex: 1 1 auto;
		display: grid;
		gap: 3px;
		min-width: 0;
		text-align: start;
		background: none;
		border: 0;
		padding: 4px;
		color: inherit;
		font: inherit;
		cursor: pointer;
		overflow-wrap: anywhere;
	}
	.pa-tpl-tags {
		display: flex;
		flex-wrap: wrap;
		gap: 4px 10px;
	}
	.pa-tpl-tags span,
	.pa-tpl-line,
	.pa-tpl-notice {
		display: inline-flex;
		align-items: center;
		gap: 4px;
	}
	.pa-tpl-actions {
		display: flex;
		gap: 2px;
	}
	.pa-tpl-form {
		display: grid;
		gap: 10px;
	}
	.pa-tpl-form p {
		margin: 0;
	}
	.pa-tpl-risk {
		display: flex;
		gap: 6px;
		align-items: flex-start;
		padding: 8px 10px;
		border-radius: 10px;
		background: color-mix(in srgb, var(--pa-text, var(--text)) 7%, transparent);
		overflow-wrap: anywhere;
	}
	.pa-tpl-plan ol {
		margin: 4px 0 0;
		padding-inline-start: 1.4em;
	}
	.pa-tpl-field {
		display: grid;
		gap: 5px;
	}
	.pa-tpl-field input[type='time'] {
		max-width: 10em;
	}
	.pa-tpl-check {
		display: flex;
		gap: 8px;
		align-items: flex-start;
	}
	.pa-tpl-import {
		display: inline-flex;
		align-items: center;
		gap: 4px;
		position: relative;
		cursor: pointer;
	}
	.pa-tpl-import input {
		position: absolute;
		inset: 0;
		opacity: 0;
		cursor: pointer;
	}
</style>
