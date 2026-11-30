<script lang="ts">
	import { untrack } from 'svelte';
	import Dialog from '#lib/components/Dialog.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import { t, apiErrorText } from '#lib/i18n/index.svelte.ts';
	import { loadOpenTasks, type OpenTask, type Shortcut, type QuickView } from './workspace.ts';
	import { openTasksIn } from './markdown.ts';
	import type { Folder, Note } from './api.ts';
	let {
		view,
		notes,
		folders,
		entries,
		recent,
		active,
		activeDraft,
		modify,
		onopen,
		onfilter,
		ontoggle,
		onclose,
	}: {
		view: QuickView;
		notes: Note[];
		folders: Folder[];
		entries: Shortcut[];
		recent: string[];
		active: Note | null;
		activeDraft: string | null;
		modify: (e: Shortcut, remove?: boolean) => Promise<void>;
		onopen: (id: string, target?: string) => Promise<void>;
		onfilter: (query: string) => void;
		ontoggle: (task: OpenTask) => Promise<void>;
		onclose: () => void;
	} = $props();
	let rows = $state<OpenTask[]>([]),
		loading = $state(false),
		busy = $state(false),
		error = $state(''),
		query = $state(''),
		folder = $state(''),
		revision = $state(0);
	const notesByID = $derived(new Map(notes.map((n) => [n.id, n])));
	const recentNotes = $derived(recent.map((id) => notesByID.get(id)).filter((n): n is Note => !!n));
	const marks = $derived(entries.filter((e) => e.kind === 'bookmark' && notesByID.has(e.note)));
	const rules = $derived(entries.filter((e) => e.kind === 'filter'));
	const places = $derived(entries.filter((e) => e.kind === 'location' && e.note === active?.id));
	const available = $derived(
		folders.filter(
			(f) =>
				!f.readOnly &&
				f.id !== active?.folder &&
				!places.some((e) => e.kind === 'location' && e.folder === f.id),
		),
	);
	$effect(() => {
		if (view !== 'tasks') return;
		void revision;
		const ctl = new AbortController(),
			snapshot = untrack(() => notes);
		const local = untrack(() =>
			active && activeDraft !== null ? { note: active, text: activeDraft } : null,
		);
		rows = local ? openTasksIn(local.text).map((task) => ({ ...task, note: local.note })) : [];
		loading = true;
		error = '';
		void loadOpenTasks(
			snapshot.filter((n) => n.id !== local?.note.id),
			ctl.signal,
			(group) => rows.push(...group),
		)
			.catch((err) => {
				if (!ctl.signal.aborted) error = apiErrorText(err);
			})
			.finally(() => {
				if (!ctl.signal.aborted) loading = false;
			});
		return () => ctl.abort();
	});
	async function act(work: () => Promise<void>) {
		if (busy) return;
		busy = true;
		error = '';
		try {
			await work();
		} catch (err) {
			error = apiErrorText(err);
		} finally {
			busy = false;
		}
	}
	function tickOff(task: OpenTask) {
		return act(async () => {
			await ontoggle(task);
			revision++;
		});
	}
	function filterAdd() {
		const q = query.trim();
		if (q)
			void act(async () => {
				await modify({ kind: 'filter', query: q });
				query = '';
			});
	}
	function placeAdd() {
		if (active && folder)
			void act(async () => {
				await modify({ kind: 'location', note: active!.id, folder });
				folder = '';
			});
	}
	function targetName(target?: string) {
		const k = target?.split(':')[0];
		return k === 'calc' || k === 'draw' || k === 'slides' || k === 'pdf'
			? t(`notes.block.${k}`)
			: '';
	}
</script>

<Dialog title={t(`notes.quick.${view}`)} {onclose} dismiss>
	{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
	{#if view === 'tasks'}
		{#if loading}<p role="status" class="muted">{t('common.loading')}</p>{/if}
		{#each rows as row (row.note.id + ':' + row.line)}
			<div class="entry">
				<button
					type="button"
					class="tick"
					disabled={busy || row.note.readOnly}
					aria-label={t('notes.quick.tick', { name: row.title })}
					onclick={() => void tickOff(row)}><Icon name="check" size={16} /></button
				><button
					type="button"
					class="jump"
					onclick={() => void onopen(row.note.id, 'line:' + row.line)}
					><span>{row.title || t('notes.task.empty')}</span><small>{row.note.title}</small></button
				>
			</div>
		{:else}{#if !loading && !error}<p class="muted">{t('notes.quick.noTasks')}</p>{/if}{/each}
	{:else if view === 'recent'}
		{#each recentNotes as n (n.id)}<button
				class="jump"
				type="button"
				onclick={() => void onopen(n.id)}>{n.title || t('notes.untitled')}</button
			>{:else}<p class="muted">{t('notes.quick.empty')}</p>{/each}
	{:else if view === 'marks'}
		{#each marks as mark}{#if mark.kind === 'bookmark'}<div class="entry">
					<button class="jump" type="button" onclick={() => void onopen(mark.note, mark.target)}
						>{notesByID.get(mark.note)?.title || t('notes.untitled')}{#if mark.target}<small
								>{targetName(mark.target)}</small
							>{/if}</button
					><button
						class="icon"
						type="button"
						aria-label={t('notes.quick.remove')}
						disabled={busy}
						onclick={() => void act(() => modify(mark, true))}
						><Icon name="trash" size={17} /></button
					>
				</div>{/if}{:else}<p class="muted">{t('notes.quick.empty')}</p>{/each}
	{:else if view === 'filters'}
		<form
			class="controls"
			onsubmit={(e) => {
				e.preventDefault();
				filterAdd();
			}}
		>
			<label
				>{t('notes.quick.query')}<input
					class="field"
					bind:value={query}
					maxlength="160"
					placeholder="#projekt"
				/></label
			><button class="btn" type="submit" disabled={!query.trim() || busy}
				>{t('notes.quick.saveFilter')}</button
			>
		</form>
		<p class="muted small">{t('notes.quick.queryHint')}</p>
		{#each rules as e}{#if e.kind === 'filter'}<div class="entry">
					<button type="button" class="jump" onclick={() => onfilter(e.query)}>{e.query}</button
					><button
						class="icon"
						type="button"
						disabled={busy}
						onclick={() => void act(() => modify(e, true))}
						aria-label={t('notes.quick.remove')}><Icon name="trash" size={17} /></button
					>
				</div>{/if}{/each}
	{:else if view === 'location' && active}
		<p>{active.title || t('notes.untitled')}</p>
		{#if available.length}
			<form
				class="controls"
				onsubmit={(e) => {
					e.preventDefault();
					placeAdd();
				}}
			>
				<label
					>{t('notes.quick.targetFolder')}<select class="field" bind:value={folder}
						><option value="">{t('notes.quick.choose')}</option>{#each available as f}<option
								value={f.id}>{f.name}</option
							>{/each}</select
					></label
				><button type="submit" class="btn" disabled={!folder || busy}>{t('notes.quick.add')}</button
				>
			</form>
		{:else if !places.length}<p class="muted">{t('notes.quick.noFolder')}</p>{/if}
		{#each places as e}{#if e.kind === 'location'}<div class="entry">
					<span>{folders.find((f) => f.id === e.folder)?.name || e.folder}</span><button
						class="icon"
						type="button"
						disabled={busy}
						onclick={() => void act(() => modify(e, true))}
						aria-label={t('notes.quick.remove')}><Icon name="trash" size={17} /></button
					>
				</div>{/if}{/each}
	{/if}
	<button class="btn close" type="button" onclick={onclose}>{t('common.close')}</button>
</Dialog>

<style>
	.entry,
	.controls {
		display: flex;
		align-items: center;
		gap: 8px;
		justify-content: space-between;
		min-width: 0;
	}
	.entry {
		border-bottom: 1px solid var(--srow-line);
	}
	.jump,
	.icon,
	.tick {
		color: var(--text);
		background: transparent;
		font: inherit;
		border: 0;
		cursor: pointer;
		min-height: 44px;
	}
	.jump {
		display: grid;
		align-content: center;
		flex: 1;
		text-align: start;
		overflow-wrap: anywhere;
		width: 100%;
		padding: 8px 4px;
	}
	.jump small {
		color: var(--muted);
	}
	.icon,
	.tick {
		min-width: 44px;
	}
	.tick {
		color: var(--accent);
	}
	.controls {
		flex-wrap: wrap;
	}
	.controls label {
		display: grid;
		flex: 1;
		min-width: min(180px, 100%);
		gap: 4px;
	}
	.controls :is(input, select, button) {
		min-height: 44px;
		min-width: 0;
	}
	.close {
		margin-top: 12px;
	}
</style>
