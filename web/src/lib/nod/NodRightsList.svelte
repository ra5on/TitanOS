<script lang="ts">
	// 2.02 (owner 10.12.2026: "ob er was nicht darf, ob er was darf mit
	// Nachfragen und ob er das automatisch darf"): the rights of Nod as one
	// row per area and kind of action with exactly three levels, Nie |
	// Nachfragen | Automatisch, and one row "Alles auf" above. The same rows
	// serve the person's choice (mode "mine", Einstellungen › Nod) and the
	// administrator's ceiling (mode "max", Benutzer › Konto › Eigener Nod).
	// A level the ceiling locks is disabled with a lock and a line of text,
	// never by colour alone. The rows send the whole map; values hidden by
	// the ceiling or by "Lesen: Nie" go back unchanged.
	import Icon from '../components/Icon.svelte';
	import Segments from '../components/Segments.svelte';
	import { t } from '../i18n/index.svelte.ts';
	import {
		actionKey,
		actionMax,
		actionPick,
		lower,
		nodActionLabel,
		nodAreaLabel,
		type Choice,
		type NodAction,
		type NodArea,
	} from './nod.ts';

	let {
		areas,
		mode,
		busy = false,
		onchange,
	}: {
		areas: NodArea[];
		mode: 'mine' | 'max';
		busy?: boolean;
		/** The whole map {"area:action": level} to save. */
		onchange: (values: Record<string, Choice>) => void;
	} = $props();

	const LEVELS: Choice[] = ['never', 'ask', 'auto'];
	const levelLabel = (c: Choice) => t(('nod202.level.' + c) as 'nod202.level.never');

	/** What is stored per action: the person's pick or the ceiling. */
	const stored = $derived.by(() => {
		const out: Record<string, Choice> = {};
		for (const a of areas)
			for (const act of a.actions ?? [])
				out[actionKey(a, act)] = mode === 'mine' ? actionPick(act) : actionMax(a, act);
		return out;
	});

	/** Why a row is locked: the ceiling, or reading at never. */
	function lock(a: NodArea, act: NodAction): 'locked' | 'atMost' | 'needsRead' | '' {
		if (mode === 'max') return '';
		const max = actionMax(a, act);
		if (max === 'never') return 'locked';
		const read = (a.actions ?? []).find((x) => x.id === 'read');
		if (act.id !== 'read' && read && stored[actionKey(a, read)] === 'never') return 'needsRead';
		return max === 'ask' ? 'atMost' : '';
	}

	/** The level that applies now (what the row shows). */
	function shown(a: NodArea, act: NodAction): Choice {
		const v = stored[actionKey(a, act)];
		if (mode === 'max') return v;
		const why = lock(a, act);
		if (why === 'locked' || why === 'needsRead') return 'never';
		return lower(v, actionMax(a, act));
	}

	function options(a: NodArea, act: NodAction) {
		const why = lock(a, act);
		const max = actionMax(a, act);
		return LEVELS.map((c) => {
			const off = why === 'needsRead' ? c !== 'never' : mode === 'mine' && lower(c, max) !== c;
			return {
				value: c,
				label: levelLabel(c),
				disabled: off,
				icon: off ? ('lock' as const) : undefined,
			};
		});
	}

	function set(key: string, c: Choice) {
		onchange({ ...stored, [key]: c });
	}

	/** "Alles auf": every action as far as allowed; a locked one keeps its pick. */
	function setAll(c: Choice) {
		const next: Record<string, Choice> = { ...stored };
		for (const a of areas)
			for (const act of a.actions ?? []) {
				const key = actionKey(a, act);
				if (mode === 'max') next[key] = c;
				else {
					const max = actionMax(a, act);
					next[key] = max === 'never' ? (c === 'never' ? 'never' : stored[key]) : lower(c, max);
				}
			}
		onchange(next);
	}
	const all = $derived.by(() => {
		const values = new Set<Choice>();
		for (const a of areas) for (const act of a.actions ?? []) values.add(shown(a, act));
		return values.size === 1 ? [...values][0] : ('' as Choice);
	});
	const allLabel = $derived(t('nod202.all'));
</script>

<div class="nod-levels">
	<div class="lrow all">
		<div class="name">
			<span class="act-name">{allLabel}</span>
			<span class="all-hint">{t(mode === 'mine' ? 'nod202.all.mine' : 'nod202.all.max')}</span>
		</div>
		<Segments
			compact
			label={allLabel}
			options={LEVELS.map((c) => ({ value: c, label: levelLabel(c) }))}
			value={all}
			disabled={busy}
			onchange={setAll}
		/>
	</div>
	{#each areas as a (a.id)}
		<section class="area" aria-labelledby="nod-area-{mode}-{a.id}">
			<h3 id="nod-area-{mode}-{a.id}">{nodAreaLabel(a.id)}</h3>
			{#each a.actions ?? [] as act (act.id)}
				{@const why = lock(a, act)}
				<div class="lrow" data-row={actionKey(a, act)}>
					<span class="name act-name">{nodActionLabel(act.id)}</span>
					<Segments
						compact
						label={nodAreaLabel(a.id) + ': ' + nodActionLabel(act.id)}
						options={options(a, act)}
						value={shown(a, act)}
						disabled={busy}
						onchange={(c) => set(actionKey(a, act), c)}
					/>
					{#if why}
						<p class="note">
							<span class="lock" data-lock><Icon name="lock" size={13} /></span>{t(
								('nod202.' + why) as 'nod202.locked',
							)}
						</p>
					{/if}
				</div>
			{/each}
		</section>
	{/each}
</div>

<style>
	.nod-levels {
		display: grid;
		gap: var(--space-4);
		container-type: inline-size;
	}
	.area {
		display: grid;
		gap: var(--space-1);
	}
	.area h3 {
		margin: 0 0 var(--space-1);
		font-size: var(--text-base);
		font-weight: 600;
		overflow-wrap: anywhere;
	}
	.lrow {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		align-items: center;
		gap: var(--space-1) var(--space-3);
		padding: var(--space-1) 0;
		border-bottom: 1px solid var(--border);
	}
	.area .lrow:last-child {
		border-bottom: 0;
	}
	.lrow.all {
		padding-bottom: var(--space-3);
	}
	.name {
		display: grid;
		min-width: 0;
		overflow-wrap: anywhere;
	}
	.act-name {
		font-size: var(--text-sm);
	}
	.all-hint {
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.lrow > :global(.segments) {
		justify-self: end;
	}
	.lrow.all .act-name {
		font-weight: 600;
	}
	.note {
		grid-column: 1 / -1;
		justify-self: end;
		display: flex;
		align-items: flex-start;
		gap: 4px;
		margin: 0;
		color: var(--muted);
		font-size: var(--text-sm);
		text-align: right;
		overflow-wrap: anywhere;
	}
	.lock {
		display: inline-flex;
		margin-top: 2px;
	}
	/* Narrow (phone, 390 px): the name above its levels. */
	@container (max-width: 30rem) {
		.lrow {
			grid-template-columns: minmax(0, 1fr);
		}
		.lrow > :global(.segments) {
			justify-self: start;
		}
		.note {
			justify-self: start;
			text-align: left;
		}
	}
</style>
