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
	import Icon, { type IconName } from '../components/Icon.svelte';
	import Segments from '../components/Segments.svelte';
	import SettingGroup from '../components/settings/SettingGroup.svelte';
	import SettingRow from '../components/settings/SettingRow.svelte';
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
		title,
		desc,
		group,
		onchange,
	}: {
		areas: NodArea[];
		mode: 'mine' | 'max';
		busy?: boolean;
		/** Heading and sentence of the first group (with "Alles auf"). */
		title?: string;
		desc?: string;
		/** The id of the first group (anchor of the settings search). */
		group?: string;
		/** The whole map {"area:action": level} to save. */
		onchange: (values: Record<string, Choice>) => void;
	} = $props();

	const LEVELS: Choice[] = ['never', 'ask', 'auto'];
	// The symbol of an area on its card (Phosphor, as in the rest of TitanOS).
	const AREA_ICON: Record<string, IconName> = {
		files: 'folder',
		mail: 'mail',
		calendar: 'calendar',
		contacts: 'person',
		reminders: 'checklist',
		notes: 'note',
		notify: 'bell',
		web: 'globe',
		help: 'book',
		home: 'home',
		docker: 'box',
		vms: 'monitor',
		system: 'drives',
	};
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

<div class="nod-levels" data-nod-levels={mode}>
	<SettingGroup id={group} {title} {desc}>
		<SettingRow
			id="nod-{mode}-all-row"
			icon="sparkle"
			title={allLabel}
			desc={t(mode === 'mine' ? 'nod202.all.mine' : 'nod202.all.max')}
		>
			{#snippet control()}
				<Segments
					compact
					label={allLabel}
					options={LEVELS.map((c) => ({ value: c, label: levelLabel(c) }))}
					value={all}
					disabled={busy}
					onchange={setAll}
				/>
			{/snippet}
		</SettingRow>
	</SettingGroup>
	{#each areas as a (a.id)}
		<SettingGroup id="nod-{mode}-{a.id}">
			<SettingRow
				id="nod-{mode}-{a.id}-head"
				icon={AREA_ICON[a.id] ?? 'sparkle'}
				title={nodAreaLabel(a.id)}
			/>
			{#each a.actions ?? [] as act (act.id)}
				{@const why = lock(a, act)}
				<SettingRow id="nod-{mode}-{a.id}-{act.id}" title={nodActionLabel(act.id)}>
					{#snippet description()}
						{#if why}
							<span class="note" data-lock
								><Icon name="lock" size={13} /><span>{t(('nod202.' + why) as 'nod202.locked')}</span
								></span
							>
						{/if}
					{/snippet}
					{#snippet control()}
						<Segments
							compact
							label={nodAreaLabel(a.id) + ': ' + nodActionLabel(act.id)}
							options={options(a, act)}
							value={shown(a, act)}
							disabled={busy}
							onchange={(c) => set(actionKey(a, act), c)}
						/>
					{/snippet}
				</SettingRow>
			{/each}
		</SettingGroup>
	{/each}
</div>

<style>
	.nod-levels {
		display: grid;
		gap: var(--space-5, 1.25rem);
		min-width: 0;
	}
	/* The first row of a card names the area: a little heavier than its actions. */
	.nod-levels :global(.srow:has(> .srow-head > .srow-ico) .srow-title) {
		font-weight: 600;
	}
	.note {
		display: inline-flex;
		align-items: flex-start;
		gap: 4px;
		color: var(--muted);
		font-size: var(--text-sm);
		overflow-wrap: anywhere;
	}
	.note :global(svg) {
		flex: none;
		margin-top: 2px;
	}
</style>
