<script lang="ts">
	// 1.92 (owner 07.12.2026: "Rechte einstellbar … Dateien, Mail, Kalender
	// … Schreiben, lesen … was darf der von XYZ"): what the Kyce of this
	// account may do at most, per area and per share, and whether it uses
	// models of its own. titand applies it on every call of the instance;
	// the person can only restrict it further (Settings › Kyce).
	import { api } from '#lib/api.ts';
	import Expander from '#lib/components/explorer/Expander.svelte';
	import Segments from '#lib/components/Segments.svelte';
	import { apiErrorText, t } from '#lib/i18n/index.svelte.ts';
	import KyceModels from './KyceModels.svelte';
	import { areaLabel, emptyModels, type AreaInfo, type Level, type Models } from './kyce-app.ts';

	type View = {
		account: string;
		areas: Record<string, Level | string>;
		own: boolean;
		models: Models;
		shares: Record<string, string>;
		admin: boolean;
		/** Kyce switched off for the account (1.94, owner 09.12.2026). */
		off?: boolean;
	};
	let { name }: { name: string } = $props();
	/**
	 * 1.98: the NAS sends a map it never filled as null (an account whose
	 * rights were saved without shares): empty maps, never a crash.
	 */
	function viewOf(v: View | null | undefined): View | null {
		if (!v || typeof v !== 'object') return null;
		return { ...v, areas: v.areas ?? {}, shares: v.shares ?? {} };
	}
	let view = $state<View | null>(null),
		catalog = $state<AreaInfo[]>([]),
		shareNames = $state<string[]>([]),
		error = $state(''),
		busy = $state(false),
		open = $state(false);
	const path = $derived('/kyce-app/accounts/' + encodeURIComponent(name));
	$effect(() => {
		const p = path;
		view = null;
		error = '';
		// No answer (an older NAS, the owner seen by an administrator): no part.
		api
			.get<View>(p)
			.then((v) => p === path && (view = viewOf(v)))
			.catch(() => {});
		api
			.get<{ areas: AreaInfo[] }>('/kyce-app/settings')
			.then((v) => (catalog = Array.isArray(v?.areas) ? v.areas : []))
			.catch(() => {});
		api
			.get<{ name: string }[]>('/shares')
			.then((v) => (shareNames = (Array.isArray(v) ? v : []).map((s) => s.name).sort()))
			.catch(() => {});
	});
	const areas = $derived(catalog.filter((a) => !a.admin || view?.admin));
	const summary = $derived(
		view?.off
			? t('kyceapp.off.short')
			: view
				? areas
						.filter((a) => view!.areas[a.id] !== 'never')
						.map((a) => areaLabel(a.id))
						.join(' · ')
				: '',
	);
	async function save(change: Record<string, unknown>) {
		busy = true;
		error = '';
		try {
			view = viewOf(await api.put<View>(path, change));
		} catch (e) {
			error = apiErrorText(e, { detail: true });
		} finally {
			busy = false;
		}
	}
	const levels = (a: AreaInfo) =>
		[
			{ value: 'never' as Level, label: t('kyceapp.level.never') },
			{ value: 'read' as Level, label: t('kyceapp.level.read') },
			...(a.write ? [{ value: 'write' as Level, label: t('kyceapp.level.write') }] : []),
		] as { value: Level; label: string }[];
	const shareLevels = ['none', 'read', 'create', 'edit'] as const;
	// The kinds of change the administrator can switch off one by one.
	const actionsOf = (a: AreaInfo) =>
		a.id === 'mail' || a.id === 'calendar' ? ['send', 'delete'] : ['delete'];
</script>

{#if view}
	<Expander icon="sparkle" title={t('kyceapp.rights')} {summary} bind:open>
		<div class="rights">
			<label class="line own top">
				<input
					type="checkbox"
					class="switch"
					role="switch"
					checked={!view.off}
					disabled={busy}
					onchange={(e) => void save({ off: !e.currentTarget.checked })}
				/>
				<span class="text"
					><span class="name">{t('kyceapp.off')}</span><span class="muted"
						>{view.off ? t('kyceapp.off.offText') : t('kyceapp.off.on')}</span
					></span
				>
			</label>
			{#if view.off}
				{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
			{:else}
				<p class="muted">{t('kyceapp.rights.intro')}</p>
				{#each areas as a (a.id)}
					<div class="line">
						<span class="name">{areaLabel(a.id)}</span>
						<Segments
							compact
							label={areaLabel(a.id)}
							options={levels(a)}
							value={view.areas[a.id] ?? a.default}
							disabled={busy}
							onchange={(l) => void save({ areas: { ...view!.areas, [a.id]: l } })}
						/>
					</div>
					{#if a.write && view.areas[a.id] === 'write'}
						{#each actionsOf(a) as act (act)}
							<label class="line sub">
								<input
									type="checkbox"
									class="switch"
									role="switch"
									checked={view.areas[a.id + ':' + act] !== 'never'}
									disabled={busy}
									onchange={(e) => {
										const next = { ...view!.areas };
										if (e.currentTarget.checked) delete next[a.id + ':' + act];
										else next[a.id + ':' + act] = 'never';
										void save({ areas: next });
									}}
								/>
								<span>{t(('kyceapp.action.' + act) as 'kyceapp.action.read')}</span>
							</label>
						{/each}
					{/if}
				{/each}

				{#if shareNames.length}
					<h4>{t('kyceapp.shares')}</h4>
					<p class="muted">{t('kyceapp.shares.intro')}</p>
					{#each shareNames as share (share)}
						{@const key = 'share/' + share}
						<label class="line">
							<span class="name">{share}</span>
							<select
								class="field"
								value={view.shares[key] ?? 'read'}
								disabled={busy}
								onchange={(e) => {
									const next = { ...view!.shares, [key]: e.currentTarget.value };
									if (next[key] === 'read') delete next[key];
									void save({ shares: next });
								}}
							>
								{#each shareLevels as l (l)}
									<option value={l}>{t(('kyceapp.share.' + l) as 'kyceapp.share.read')}</option>
								{/each}
							</select>
						</label>
					{/each}
				{/if}

				<label class="line own">
					<input
						type="checkbox"
						class="switch"
						role="switch"
						checked={view.own}
						disabled={busy}
						onchange={(e) =>
							void save({
								models: e.currentTarget.checked ? (view!.models ?? emptyModels()) : null,
							})}
					/>
					<span class="text"
						><span class="name">{t('kyceapp.ownModels')}</span><span class="muted"
							>{t('kyceapp.ownModels.note')}</span
						></span
					>
				</label>
				{#if view.own}
					<KyceModels
						value={view.models}
						disabled={busy}
						onsave={(m) => void save({ models: m })}
					/>
				{/if}
				{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
			{/if}
		</div>
	</Expander>
{/if}

<style>
	.rights {
		display: grid;
		gap: var(--space-2);
		padding: var(--space-2-5) var(--space-4) var(--space-2-5)
			calc(var(--space-4) + 30px + var(--space-3));
	}
	.rights p {
		margin: 0;
	}
	.line {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-2) var(--space-3);
	}
	.sub {
		justify-content: flex-start;
		padding-left: var(--space-4);
		cursor: pointer;
	}
	.own {
		justify-content: flex-start;
		align-items: flex-start;
		flex-wrap: nowrap;
		cursor: pointer;
		margin-top: var(--space-2);
	}
	.own.top {
		margin-top: 0;
		padding-bottom: var(--space-2);
		border-bottom: 1px solid var(--border);
	}
	.text {
		display: grid;
		gap: 2px;
		min-width: 0;
	}
	.name {
		font-weight: 600;
		overflow-wrap: anywhere;
	}
	h4 {
		margin: var(--space-3) 0 0;
	}
	.muted {
		font-size: var(--text-sm);
	}
	@media (max-width: 560px) {
		.rights {
			padding-left: var(--space-4);
		}
	}
</style>
