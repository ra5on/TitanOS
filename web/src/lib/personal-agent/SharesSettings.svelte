<script lang="ts">
	// 1.91: what Kyce may do in each share of the account, and where new
	// documents go. The server checks every call against these levels.
	import { onMount } from 'svelte';
	import { api } from '#lib/api.ts';
	import { t, apiErrorText } from '#lib/i18n/index.svelte.ts';
	type Level = 'none' | 'read' | 'create' | 'edit';
	type Row = { root: string; name: string; kind: string; writable: boolean; level: Level };
	type View = { shares: Row[]; docRoot: string; docPath: string; docChosen: boolean };
	const levels: Level[] = ['none', 'read', 'create', 'edit'];
	const levelText = (l: Level) =>
		({
			none: t('papim.shares.none'),
			read: t('papim.shares.read'),
			create: t('papim.shares.create'),
			edit: t('papim.shares.edit'),
		})[l];
	let view = $state<View | null>(null),
		problem = $state(''),
		message = $state(''),
		busy = $state(false),
		docRoot = $state(''),
		docPath = $state('');
	function take(v: View) {
		view = v;
		docRoot = v.docRoot;
		docPath = v.docPath;
	}
	onMount(async () => {
		try {
			take(await api.get<View>('/personal-agent/shares'));
		} catch (e) {
			problem = apiErrorText(e);
		}
	});
	async function put(body: Record<string, unknown>) {
		busy = true;
		problem = '';
		message = '';
		try {
			take(await api.put<View>('/personal-agent/shares', body));
			message = t('papim.shares.saved');
		} catch (e) {
			problem = apiErrorText(e);
		} finally {
			busy = false;
		}
	}
	function choose(row: Row, level: Level) {
		if (!view) return;
		const shares: Record<string, Level> = {};
		for (const r of view.shares) shares[r.root] = r.root === row.root ? level : r.level;
		void put({ shares });
	}
	// Changing needs an account that may write there.
	const offered = (row: Row) => levels.filter((l) => row.writable || l === 'none' || l === 'read');
</script>

<section class="shares" aria-busy={busy}>
	<h3>{t('papim.shares.title')}</h3>
	<p>{t('papim.shares.lead')}</p>
	{#if problem}<p class="notice-error" role="alert">{problem}</p>{/if}
	{#if view}
		{#if view.shares.length === 0}<p>{t('papim.shares.empty')}</p>{/if}
		{#each view.shares as row (row.root)}
			<label class="share-row"
				><span
					><b>{row.name}</b>{#if !row.writable}<small>{t('papim.shares.readonly')}</small
						>{/if}</span
				><select
					value={row.level}
					disabled={busy}
					onchange={(e) => choose(row, (e.currentTarget as HTMLSelectElement).value as Level)}
				>
					{#each offered(row) as l (l)}<option value={l}>{levelText(l)}</option>{/each}
				</select></label
			>
		{/each}
		<h4>{t('papim.shares.docs')}</h4>
		<p>{t('papim.shares.docsLead')}</p>
		<label
			>{t('papim.shares.docsShare')}<select bind:value={docRoot} disabled={busy}>
				{#each view.shares.filter((r) => r.writable && r.level !== 'none') as r (r.root)}<option
						value={r.root}>{r.name}</option
					>{/each}
			</select></label
		>
		<label>{t('papim.shares.docsPath')}<input bind:value={docPath} maxlength="200" /></label>
		<button class="btn" disabled={busy || !docRoot} onclick={() => put({ docRoot, docPath })}
			>{t('papim.shares.save')}</button
		>
		{#if message}<p role="status">{message}</p>{/if}
	{/if}
</section>

<style>
	.share-row {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem 1rem;
		padding: 0.5rem 0;
		border-bottom: 1px solid var(--border);
	}
	.share-row span {
		display: flex;
		flex-direction: column;
		min-width: 0;
		overflow-wrap: anywhere;
	}
	.share-row small {
		color: var(--text-muted);
	}
</style>
