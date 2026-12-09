<script lang="ts">
	// 1.95: one project – notes, how far it is, a new chat of the project,
	// the checklist (tick off, add, remove a point), the files of the NAS it
	// refers to, its chats and its schedules. Each change of the list names
	// only its point, so a tick made meanwhile in a chat stays.
	import { untrack } from 'svelte';
	import { api } from '../../api.ts';
	import Icon from '../../components/Icon.svelte';
	import NasPicker from '../../components/NasPicker.svelte';
	import SettingGroup from '../../components/settings/SettingGroup.svelte';
	import SettingRow from '../../components/settings/SettingRow.svelte';
	import { formatBytes } from '../../format.ts';
	import { apiErrorText, t } from '../../i18n/index.svelte.ts';
	import { kyceHref } from '../levels.ts';
	import { chatTitle, shortDate } from '../logic.ts';
	import ScheduleRows from '../schedules/ScheduleRows.svelte';
	import type { ChatInfo, Project, Schedule } from '../types.ts';
	import { progressText, splitItems } from './project.ts';

	let {
		id,
		chats,
		maxFiles = 50,
		onloaded,
	}: {
		id: string;
		/** The chats of the account (the project's are picked out). */
		chats: ChatInfo[] | null;
		maxFiles?: number;
		/** The project as read (the page's title). */
		onloaded?: (p: Project | null) => void;
	} = $props();

	let p = $state<Project | null>(null),
		plans = $state<Schedule[]>([]),
		zone = $state(''),
		error = $state(''),
		rowError = $state(''),
		busy = $state(''),
		adding = $state(''),
		picking = $state(false);

	const path = $derived('/kyce/projects/' + encodeURIComponent(id));
	async function load(which: string) {
		error = '';
		try {
			const [proj, s] = await Promise.all([
				api.get<Project>('/kyce/projects/' + encodeURIComponent(which)),
				api
					.get<{ schedules?: Schedule[]; zone?: string }>(
						'/kyce/schedules?project=' + encodeURIComponent(which),
					)
					.catch(() => ({ schedules: [], zone: '' })),
			]);
			p = proj;
			plans = (s?.schedules ?? []).filter((x) => !!x?.id);
			zone = s?.zone ?? '';
			onloaded?.(proj);
		} catch (e) {
			p = null;
			error = apiErrorText(e);
			onloaded?.(null);
		}
	}
	$effect(() => {
		const which = id;
		untrack(() => void load(which));
	});

	async function change(key: string, run: () => Promise<Project>) {
		busy = key;
		rowError = '';
		try {
			p = await run();
		} catch (e) {
			rowError = apiErrorText(e, { detail: true });
		} finally {
			busy = '';
		}
	}
	const item = (itemId: string) => path + '/items/' + encodeURIComponent(itemId);
	const tick = (itemId: string, done: boolean) =>
		change(itemId, () => api.patch<Project>(item(itemId), { done }));
	const drop = (itemId: string) => change(itemId, () => api.delete<Project>(item(itemId)));
	async function add(e: SubmitEvent) {
		e.preventDefault();
		const text = adding.trim();
		if (!text) return;
		await change('add', () => api.post<Project>(path + '/items', { text }));
		if (!rowError) adding = '';
	}
	async function addFiles(refs: string[]) {
		picking = false;
		if (refs.length) await change('files', () => api.post<Project>(path + '/files', { refs }));
	}
	const dropFile = (fileId: string) =>
		change(fileId, () => api.delete<Project>(path + '/files/' + encodeURIComponent(fileId)));

	const parts = $derived(splitItems(p?.items));
	const total = $derived(parts.open.length + parts.done.length);
	const mine = $derived((chats ?? []).filter((c) => c.project === id));
	const fileHref = (root = '', file = '') => {
		const dir = file.includes('/') ? file.slice(0, file.lastIndexOf('/')) : '';
		return '/files?root=' + encodeURIComponent(root) + '&path=' + encodeURIComponent(dir);
	};
</script>

{#if error}
	<p class="notice-error" role="alert">{error}</p>
	<a class="btn" href="/kyce?projects=1">{t('kyce.back.projects')}</a>
{:else if !p}
	<p class="muted" role="status">{t('common.loading')}</p>
{:else}
	<div class="project">
		<div class="head">
			<span class="dot" style:background={p.color || 'var(--accent)'} aria-hidden="true"></span>
			<h2 class="name">{p.name}</h2>
		</div>
		{#if p.notes}<p class="notes">{p.notes}</p>{/if}
		{#if total}
			<div
				class="bar"
				role="progressbar"
				aria-valuemin="0"
				aria-valuemax={total}
				aria-valuenow={parts.done.length}
				aria-label={t('kyce.projects.doneOf', {
					done: String(parts.done.length),
					total: String(total),
				})}
			>
				<span style:width={Math.round((100 * parts.done.length) / total) + '%'}></span>
			</div>
			<p class="muted small">
				{t('kyce.projects.doneOf', { done: String(parts.done.length), total: String(total) })}
			</p>
		{/if}
		<div class="actions">
			<a class="btn btn-primary" href={kyceHref({ view: 'new', project: p.id })}
				><Icon name="newChat" size={16} />{t('kyce.projects.newChat')}</a
			>
			<a class="btn" href={kyceHref({ view: 'project', project: p.id, edit: true })}
				><Icon name="edit" size={16} />{t('kyce.projects.edit')}</a
			>
		</div>
		{#if rowError}<p class="notice-error pre" role="alert">{rowError}</p>{/if}

		<SettingGroup id="kyce-project-list" title={t('kyce.projects.list')} desc={progressText(p)}>
			<ul class="items">
				{#each parts.open as it (it.id)}
					<li class="it">
						<label class="check">
							<input
								type="checkbox"
								checked={false}
								disabled={busy === it.id}
								onchange={() => void tick(it.id, true)}
							/><span>{it.text}</span>
						</label>
						<button
							type="button"
							class="btn icon-btn"
							aria-label={t('kyce.projects.removeItem', { text: it.text ?? '' })}
							title={t('kyce.projects.removeItem', { text: it.text ?? '' })}
							disabled={busy === it.id}
							onclick={() => void drop(it.id)}><Icon name="close" size={16} /></button
						>
					</li>
				{/each}
			</ul>
			<form class="add" onsubmit={add}>
				<input
					class="field"
					bind:value={adding}
					maxlength="200"
					placeholder={t('kyce.projects.newItem')}
					aria-label={t('kyce.projects.newItem')}
					enterkeyhint="done"
				/>
				<button type="submit" class="btn" disabled={busy === 'add' || !adding.trim()}
					><Icon name="plus" size={16} />{t('kyce.projects.addItem')}</button
				>
			</form>
		</SettingGroup>

		{#if parts.done.length}
			<SettingGroup id="kyce-project-done" title={t('kyce.projects.doneTitle')}>
				<ul class="items">
					{#each parts.done as it (it.id)}
						<li class="it done">
							<label class="check">
								<input
									type="checkbox"
									checked={true}
									disabled={busy === it.id}
									onchange={() => void tick(it.id, false)}
								/><span class="done-text"
									><s>{it.text}</s>{#if it.by}<small class="by"
											>{' · ' + t('kyce.projects.byKyce')}</small
										>{/if}{#if shortDate(it.at)}<small class="by">{' · ' + shortDate(it.at)}</small
										>{/if}</span
								>
							</label>
							<button
								type="button"
								class="btn icon-btn"
								aria-label={t('kyce.projects.removeItem', { text: it.text ?? '' })}
								title={t('kyce.projects.removeItem', { text: it.text ?? '' })}
								disabled={busy === it.id}
								onclick={() => void drop(it.id)}><Icon name="close" size={16} /></button
							>
						</li>
					{/each}
				</ul>
			</SettingGroup>
		{/if}

		<SettingGroup
			id="kyce-project-files"
			title={t('kyce.projects.files')}
			desc={t('kyce.projects.filesHint')}
		>
			{#snippet tools()}
				{#if (p?.files?.length ?? 0) < maxFiles}
					<button
						type="button"
						class="btn"
						disabled={busy === 'files'}
						onclick={() => (picking = true)}
						><Icon name="plus" size={16} />{t('kyce.projects.addFiles')}</button
					>
				{/if}
			{/snippet}
			{#if !p.files?.length}
				<p class="muted">{t('kyce.projects.noFiles')}</p>
			{:else}
				<ul class="items">
					{#each p.files as f (f.id)}
						<li class="it file">
							<Icon name="file" size={18} />
							<span class="fname">
								<a href={fileHref(f.root, f.path)}>{f.name}</a>
								<small class="muted"
									>{f.path}{#if f.size}{' · ' + formatBytes(f.size)}{/if}</small
								>
							</span>
							<button
								type="button"
								class="btn icon-btn"
								aria-label={t('kyce.projects.removeFile', { name: f.name ?? '' })}
								title={t('kyce.projects.removeFile', { name: f.name ?? '' })}
								disabled={busy === f.id}
								onclick={() => void dropFile(f.id)}><Icon name="close" size={16} /></button
							>
						</li>
					{/each}
				</ul>
			{/if}
		</SettingGroup>

		<SettingGroup id="kyce-project-chats" title={t('kyce.projects.chats')}>
			{#if !mine.length}
				<p class="muted">{t('kyce.projects.noChats')}</p>
			{:else}
				{#each mine as c (c.id)}
					<SettingRow
						icon="chat"
						title={chatTitle(c)}
						desc={shortDate(c.updated) || undefined}
						href={kyceHref({ view: 'chat', chat: c.id })}
					/>
				{/each}
			{/if}
		</SettingGroup>

		<SettingGroup id="kyce-project-schedules" title={t('kyce.schedules.title')}>
			{#snippet tools()}
				<a class="btn" href={kyceHref({ view: 'schedule', schedule: 'new', project: id })}
					><Icon name="plus" size={16} />{t('kyce.schedules.addHere')}</a
				>
			{/snippet}
			{#if !plans.length}
				<p class="muted">{t('kyce.projects.noSchedules')}</p>
			{:else}
				<ScheduleRows list={plans} {zone} project={id} withProject={false} />
			{/if}
		</SettingGroup>
	</div>
{/if}

{#if picking}
	<NasPicker
		title={t('kyce.projects.pickTitle')}
		max={Math.max(1, maxFiles - (p?.files?.length ?? 0))}
		onpick={(refs) => void addFiles(refs)}
		onclose={() => (picking = false)}
	/>
{/if}

<style>
	.project {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
		min-width: 0;
	}
	.head {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		min-width: 0;
	}
	.dot {
		flex: none;
		width: 14px;
		height: 14px;
		border-radius: 50%;
	}
	.name {
		margin: 0;
		font-size: var(--text-xl, 1.3rem);
		overflow-wrap: anywhere;
	}
	.notes {
		margin: 0;
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}
	.bar {
		height: 8px;
		border-radius: 4px;
		background: color-mix(in srgb, var(--text) 12%, transparent);
		overflow: hidden;
	}
	.bar span {
		display: block;
		height: 100%;
		background: var(--accent);
	}
	.small {
		margin: calc(-1 * var(--space-2)) 0 0;
		font-size: var(--text-sm);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.actions .btn,
	.add .btn,
	:global(#kyce-project-files .sgroup-tools .btn),
	:global(#kyce-project-schedules .sgroup-tools .btn) {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1-5);
		text-decoration: none;
	}
	.items {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.it {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		min-height: 44px;
		border-bottom: 1px solid var(--border);
		min-width: 0;
	}
	.check {
		display: flex;
		align-items: center;
		gap: var(--space-2-5);
		flex: 1 1 auto;
		min-width: 0;
		padding: var(--space-1-5) 0;
		cursor: pointer;
	}
	.check input {
		flex: none;
		width: 20px;
		height: 20px;
	}
	.check span {
		min-width: 0;
		overflow-wrap: anywhere;
	}
	.done .check span {
		color: var(--muted);
	}
	.fname {
		display: flex;
		flex-direction: column;
		flex: 1 1 auto;
		min-width: 0;
		padding: var(--space-1-5) 0;
		overflow-wrap: anywhere;
	}
	.icon-btn {
		flex: none;
		display: inline-flex;
		align-items: center;
		justify-content: center;
		width: 36px;
		min-height: 36px;
		padding: 0;
	}
	.add {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		margin-top: var(--space-2);
	}
	.add .field {
		flex: 1 1 12rem;
		min-width: 0;
	}
	.pre {
		white-space: pre-wrap;
	}
	@media (max-width: 899px) {
		.icon-btn {
			width: 44px;
			min-height: 44px;
		}
	}
</style>
