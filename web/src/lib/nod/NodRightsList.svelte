<script lang="ts">
	// 2.02 (owner 10.12.2026: "ob er was nicht darf, ob er was darf mit
	// Nachfragen und ob er das automatisch darf"): the rights of Nod as one
	// row per area and kind of action with exactly three levels, Nie |
	// Nachfragen | Automatisch, and one row "Alles auf" above.
	// 2.03 (owner 11.12.2026: "einmal reicht"): one set per account. Mode
	// "edit" (Benutzer › Konto › Nod, owners and administrators) changes it;
	// mode "view" (Einstellungen › Nod of an ordinary user) shows the same
	// rows without switches. Reading at never makes the rest of the area
	// never: those rows show a lock and a line of text, never colour alone.
	import Icon, { type IconName } from '../components/Icon.svelte';
	import Segments from '../components/Segments.svelte';
	import SettingGroup from '../components/settings/SettingGroup.svelte';
	import SettingRow from '../components/settings/SettingRow.svelte';
	import { t } from '../i18n/index.svelte.ts';
	import {
		actionKey,
		actionLevel,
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
		mode: 'edit' | 'view';
		busy?: boolean;
		/** Heading and sentence of the first group (with "Alles auf"). */
		title?: string;
		desc?: string;
		/** The id of the first group (anchor of the settings search). */
		group?: string;
		/** The whole map {"area:action": level} to save. */
		onchange?: (values: Record<string, Choice>) => void;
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
	// The level as text in the view, with a symbol (not by colour alone).
	const LEVEL_ICON: Record<Choice, IconName> = { never: 'lock', ask: 'chat', auto: 'check' };
	const levelLabel = (c: Choice) => t(('nod202.level.' + c) as 'nod202.level.never');
	const view = $derived(mode === 'view');

	/** What applies per action. */
	const stored = $derived.by(() => {
		const out: Record<string, Choice> = {};
		for (const a of areas)
			for (const act of a.actions ?? []) out[actionKey(a, act)] = actionLevel(act);
		return out;
	});

	/** Reading at never stops the other actions of the area. */
	function needsRead(a: NodArea, act: NodAction): boolean {
		const read = (a.actions ?? []).find((x) => x.id === 'read');
		return act.id !== 'read' && !!read && stored[actionKey(a, read)] === 'never';
	}

	function options(a: NodArea, act: NodAction) {
		const off = needsRead(a, act);
		return LEVELS.map((c) => ({
			value: c,
			label: levelLabel(c),
			disabled: view || (off && c !== 'never'),
			icon: off && c !== 'never' ? ('lock' as const) : undefined,
		}));
	}

	function set(key: string, c: Choice) {
		onchange?.({ ...stored, [key]: c });
	}

	/** "Alles auf": every action at once. */
	function setAll(c: Choice) {
		const next: Record<string, Choice> = {};
		for (const key of Object.keys(stored)) next[key] = c;
		onchange?.(next);
	}
	const all = $derived.by(() => {
		const values = new Set<Choice>(Object.values(stored));
		return values.size === 1 ? [...values][0] : ('' as Choice);
	});
	const allLabel = $derived(t('nod202.all'));
</script>

<div class="nod-levels" data-nod-levels={mode}>
	<SettingGroup id={group} {title} {desc}>
		{#if !view}
			<SettingRow id="nod-{mode}-all-row" icon="sparkle" title={allLabel} desc={t('nod203.all')}>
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
		{/if}
	</SettingGroup>
	{#each areas as a (a.id)}
		<SettingGroup id="nod-{mode}-{a.id}">
			<SettingRow
				id="nod-{mode}-{a.id}-head"
				icon={AREA_ICON[a.id] ?? 'sparkle'}
				title={nodAreaLabel(a.id)}
			/>
			{#each a.actions ?? [] as act (act.id)}
				{@const why = needsRead(a, act)}
				<SettingRow id="nod-{mode}-{a.id}-{act.id}" title={nodActionLabel(act.id)}>
					{#snippet description()}
						{#if why}
							<span class="note" data-lock
								><Icon name="lock" size={13} /><span>{t('nod202.needsRead')}</span></span
							>
						{/if}
					{/snippet}
					{#snippet control()}
						{#if view}
							{@const level = why ? 'never' : stored[actionKey(a, act)]}
							<span class="level" data-level={level}
								><Icon name={LEVEL_ICON[level]} size={15} /><span>{levelLabel(level)}</span></span
							>
						{:else}
							<Segments
								compact
								label={nodAreaLabel(a.id) + ': ' + nodActionLabel(act.id)}
								options={options(a, act)}
								value={why ? 'never' : stored[actionKey(a, act)]}
								disabled={busy}
								onchange={(c) => set(actionKey(a, act), c)}
							/>
						{/if}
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
	.level {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		font-weight: 500;
		overflow-wrap: anywhere;
	}
	.level[data-level='never'] {
		color: var(--muted);
	}
	.note :global(svg) {
		flex: none;
		margin-top: 2px;
	}
</style>
