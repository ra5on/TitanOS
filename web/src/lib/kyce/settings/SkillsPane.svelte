<script lang="ts">
	// 1.94: Kyce's skills (docs/KYCE.md "Skills") – instructions Kyce wrote
	// for itself or the person gave it. Listed with their description; one
	// opens to read, to change (the whole text with its head between two
	// lines "---") and to delete. "Neuer Skill" starts from a template.
	import { api } from '../../api.ts';
	import { formatNumber } from '../../format.ts';
	import Icon from '../../components/Icon.svelte';
	import SettingGroup from '../../components/settings/SettingGroup.svelte';
	import Confirm from '../../nvr/Confirm.svelte';
	import { apiErrorText, t } from '../../i18n/index.svelte.ts';
	import { shortDate } from '../logic.ts';
	import type { Skill, SkillInfo } from '../types.ts';

	let { max = 24000 }: { max?: number } = $props();

	let skills = $state<SkillInfo[] | null>(null),
		error = $state(''),
		open = $state<Skill | null>(null),
		openError = $state(''),
		editing = $state<{ name: string; content: string } | null>(null),
		busy = $state(false),
		saveError = $state(''),
		asking = $state<SkillInfo | null>(null);

	function load() {
		api.get<{ skills?: SkillInfo[] }>('/kyce/skills').then(
			(v) => {
				skills = (v?.skills ?? []).filter((s) => !!s?.name);
				error = '';
			},
			(e) => {
				skills ??= [];
				error = apiErrorText(e);
			},
		);
	}
	$effect(load);

	const path = (name: string) => '/kyce/skills/' + encodeURIComponent(name);
	async function show(name: string) {
		openError = '';
		editing = null;
		try {
			open = await api.get<Skill>(path(name));
		} catch (e) {
			openError = apiErrorText(e);
		}
	}
	function template(): string {
		return t('kyce.skills.template');
	}
	async function save() {
		if (!editing) return;
		busy = true;
		saveError = '';
		try {
			const sk = editing.name
				? await api.put<Skill>(path(editing.name), { content: editing.content })
				: await api.post<Skill>('/kyce/skills', { content: editing.content });
			editing = null;
			open = sk;
			load();
		} catch (e) {
			saveError = apiErrorText(e, { detail: true });
		} finally {
			busy = false;
		}
	}
	async function remove() {
		if (!asking) return;
		busy = true;
		try {
			await api.delete(path(asking.name));
			if (open?.name === asking.name) open = null;
			asking = null;
			load();
		} catch (e) {
			saveError = apiErrorText(e);
			asking = null;
		} finally {
			busy = false;
		}
	}
	const chars = $derived(editing ? [...editing.content].length : 0);
</script>

{#if editing}
	<SettingGroup
		id="kyce-skill-edit"
		title={editing.name ? t('kyce.skills.edit', { name: editing.name }) : t('kyce.skills.new')}
		desc={t('kyce.skills.formatHint')}
	>
		<div class="block">
			<label class="sr-only" for="kyce-skill-text">{t('kyce.skills.text')}</label>
			<textarea id="kyce-skill-text" class="field" rows="16" bind:value={editing.content}
			></textarea>
			<p class="muted small" class:warn={chars > max}>
				{t('kyce.skills.chars', { used: formatNumber(chars), limit: formatNumber(max) })}
			</p>
			{#if saveError}<p class="notice-error pre" role="alert">{saveError}</p>{/if}
			<div class="actions">
				<button type="button" class="btn" disabled={busy} onclick={() => (editing = null)}
					>{t('common.cancel')}</button
				>
				<button
					type="button"
					class="btn btn-primary"
					disabled={busy || !editing.content.trim() || chars > max}
					onclick={() => void save()}>{t('common.save')}</button
				>
			</div>
		</div>
	</SettingGroup>
{:else if open}
	<SettingGroup id="kyce-skill-view" title={open.name}>
		{#snippet tools()}
			<button type="button" class="btn" onclick={() => (open = null)}
				><Icon name="chevronLeft" size={16} />{t('kyce.skills.all')}</button
			>
		{/snippet}
		<div class="block">
			{#if open.description}<p class="desc">{open.description}</p>{/if}
			<p class="muted small">
				{[
					open.version ? t('kyce.skills.version', { n: String(open.version) }) : '',
					shortDate(open.updated)
						? t('kyce.skills.updated', { date: shortDate(open.updated) })
						: '',
				]
					.filter(Boolean)
					.join(' · ')}
			</p>
			<pre class="content">{open.content ?? ''}</pre>
			<div class="actions">
				<button
					type="button"
					class="btn btn-primary"
					onclick={() => (editing = { name: open?.name ?? '', content: open?.content ?? '' })}
					><Icon name="edit" size={16} />{t('kyce.skills.change')}</button
				>
				<button
					type="button"
					class="btn btn-danger-outline"
					onclick={() => (asking = { name: open?.name ?? '' })}
					><Icon name="trash" size={16} />{t('common.delete')}</button
				>
			</div>
		</div>
	</SettingGroup>
{:else}
	<p class="muted intro">{t('kyce.skills.intro')}</p>
	{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
	{#if openError}<p class="notice-error" role="alert">{openError}</p>{/if}
	<SettingGroup id="kyce-skills" title={t('kyce.skills.title')}>
		{#snippet tools()}
			<button
				type="button"
				class="btn btn-primary"
				onclick={() => {
					saveError = '';
					editing = { name: '', content: template() };
				}}><Icon name="plus" size={16} />{t('kyce.skills.add')}</button
			>
		{/snippet}
		{#if skills === null}
			<p class="muted" role="status">{t('common.loading')}</p>
		{:else if !skills.length}
			<p class="muted">{t('kyce.skills.none')}</p>
		{:else}
			<ul class="list">
				{#each skills as s (s.name)}
					<li>
						<button type="button" class="row" onclick={() => void show(s.name)}>
							<span class="text">
								<span class="name">{s.name}</span>
								{#if s.description}<span class="d">{s.description}</span>{/if}
								<span class="meta">
									{#if s.tags?.length}<span>{s.tags.join(', ')}</span>{/if}
									{#if typeof s.chars === 'number'}<span
											>{t('kyce.skills.size', { n: formatNumber(s.chars) })}</span
										>{/if}
									{#if shortDate(s.updated)}<span>{shortDate(s.updated)}</span>{/if}
								</span>
							</span>
							<Icon name="chevronRight" size={16} />
						</button>
					</li>
				{/each}
			</ul>
		{/if}
	</SettingGroup>
{/if}

{#if asking}
	<Confirm
		title={t('kyce.skills.deleteTitle')}
		text={t('kyce.skills.deleteText', { name: asking.name })}
		confirm={t('common.delete')}
		danger
		{busy}
		onconfirm={() => void remove()}
		onclose={() => (asking = null)}
	/>
{/if}

<style>
	.intro {
		margin: 0 0 var(--space-3);
		overflow-wrap: break-word;
	}
	.block {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		min-width: 0;
	}
	.desc {
		margin: 0;
		overflow-wrap: break-word;
	}
	.small {
		margin: 0;
		font-size: var(--text-sm);
	}
	.warn {
		color: var(--error-text);
	}
	.pre {
		white-space: pre-wrap;
	}
	textarea {
		width: 100%;
		box-sizing: border-box;
		min-height: 18rem;
		resize: vertical;
		font-family: var(--font-mono);
		font-size: var(--text-sm);
		overflow-wrap: anywhere;
	}
	.content {
		margin: 0;
		padding: var(--space-3);
		border-radius: var(--radius-small);
		background: var(--chip);
		font-family: var(--font-mono);
		font-size: var(--text-sm);
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.actions .btn,
	:global(.sgroup-tools) .btn {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1-5);
	}
	.list {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
	}
	.list li + li {
		border-top: 1px solid var(--border);
	}
	.row {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		width: 100%;
		min-height: 52px;
		padding: var(--space-2) var(--space-1);
		border: 0;
		background: none;
		color: var(--text);
		font: inherit;
		text-align: left;
		cursor: pointer;
	}
	.row:hover {
		background: color-mix(in srgb, var(--text) 5%, transparent);
	}
	.row:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: -2px;
	}
	.row :global(svg) {
		flex: none;
		color: var(--muted);
	}
	.text {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 2px;
	}
	.name {
		font-weight: 600;
		overflow-wrap: anywhere;
	}
	.d {
		overflow-wrap: break-word;
	}
	.meta {
		display: flex;
		flex-wrap: wrap;
		gap: 0 var(--space-3);
		color: var(--muted);
		font-size: var(--text-xs);
	}
</style>
