<script lang="ts">
	// 1.83 (AP K.3): Einstellungen › Persönliche Rechte › Limits – every
	// limit per day of the Agent with today's use. Runs, tool calls and new
	// schedules are set here; mails, messages and open approvals where they
	// were set before (the row says where). All numbers are suggestions.
	import Icon from '#lib/components/Icon.svelte';
	import { apiErrorText, t, type MessageKey } from '#lib/i18n/index.svelte.ts';
	import { agentUsage, type DayLimits, type Settings, type Usage, type UsageItem } from './api.ts';
	import { msg } from './labels.ts';

	let {
		settings,
		pending,
		onsave,
	}: {
		settings: Settings;
		pending: boolean;
		onsave: (s: Partial<Settings>) => Promise<void>;
	} = $props();

	const editable = ['runs', 'toolCalls', 'schedules'] as const;
	type Editable = (typeof editable)[number];
	const where: Partial<Record<UsageItem['id'], string>> = {
		notify: 'where.notify',
		mailSends: 'where.unattended',
		pendingRun: 'where.unattended',
		pendingAccount: 'where.unattended',
	};
	let usage = $state<Usage | null>(null),
		draft = $state<Partial<Record<Editable, number>>>({}),
		error = $state(''),
		saved = $state(false);
	const l = (key: string, values?: Record<string, string | number>) =>
		t(('pa.limits.' + key) as MessageKey, values);

	async function load() {
		try {
			usage = await agentUsage();
			error = '';
		} catch (e) {
			error = apiErrorText(e);
		}
	}
	// Read once, and again after the settings changed (a saved limit).
	$effect(() => {
		void settings.limits;
		void load();
	});
	const isEditable = (id: string): id is Editable => (editable as readonly string[]).includes(id);
	function valueOf(it: UsageItem) {
		return isEditable(it.id) ? (draft[it.id] ?? it.limit) : it.limit;
	}
	async function save() {
		error = '';
		saved = false;
		const limits: DayLimits = {};
		for (const id of editable) {
			const v = draft[id];
			if (v !== undefined) limits[id] = v;
		}
		try {
			await onsave({ limits });
			draft = {};
			saved = true;
			await load();
		} catch (e) {
			error = apiErrorText(e);
		}
	}
	const usedText = (it: UsageItem) => l('used.' + it.per, { used: it.used, limit: it.limit });
</script>

<section class="pa-limits" aria-labelledby="pa-limits-title">
	<h3 id="pa-limits-title"><Icon name="filter" />{l('title')}</h3>
	<p class="pa-muted">{l('hint')}</p>
	{#if usage}
		<ul class="pa-limits-list">
			{#each usage.items as it (it.id)}<li>
					<p class="pa-limits-head">
						<b>{l('item.' + it.id)}</b>
						{#if it.used >= it.limit}<span class="pa-limits-reached"
								><Icon name="warning" size={14} />{l('reached')}</span
							>{/if}
					</p>
					<meter
						min="0"
						max={it.limit}
						value={Math.min(it.used, it.limit)}
						aria-label={l('item.' + it.id)}
						aria-valuetext={usedText(it)}
					></meter>
					<small
						>{usedText(it)} · {l('default', { n: it.default })}{#if it.ram}{' · '}{l(
								'ram',
							)}{/if}</small
					>
					{#if isEditable(it.id)}<label class="pa-field"
							>{l('limit')}<input
								class="field"
								type="number"
								min={it.min}
								max={it.max}
								required
								value={valueOf(it)}
								disabled={pending}
								oninput={(e) => {
									draft = { ...draft, [it.id]: Number(e.currentTarget.value) };
									saved = false;
								}}
							/></label
						>{:else if where[it.id]}<small>{l(where[it.id] ?? '')}</small>{/if}
				</li>{/each}
		</ul>
		<div class="pa-limits-save">
			<button
				class="pa-button"
				disabled={pending || !Object.keys(draft).length}
				onclick={() => void save()}>{msg('save')}</button
			>{#if saved}<small role="status"><Icon name="check" size={14} />{msg('saved')}</small>{/if}
		</div>
	{/if}
	{#if error}<p class="pa-warning" role="alert">{error}</p>{/if}
</section>

<style>
	.pa-limits {
		display: grid;
		gap: 10px;
		margin-top: 16px;
	}
	.pa-limits h3 {
		display: flex;
		align-items: center;
		gap: 6px;
		margin: 0;
	}
	.pa-limits > p {
		margin: 0;
		overflow-wrap: anywhere;
	}
	.pa-limits-list {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 8px;
	}
	.pa-limits-list li {
		display: grid;
		gap: 4px;
		padding: 10px 12px;
		border-radius: 12px;
		background: color-mix(in srgb, var(--pa-text) 6%, transparent);
	}
	.pa-limits-head {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 6px 10px;
		margin: 0;
		overflow-wrap: anywhere;
	}
	.pa-limits-reached {
		display: inline-flex;
		align-items: center;
		gap: 4px;
	}
	.pa-limits-list meter {
		width: 100%;
	}
	.pa-limits-list small {
		overflow-wrap: anywhere;
	}
	.pa-limits-save {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px;
	}
	.pa-limits-save small {
		display: inline-flex;
		align-items: center;
		gap: 4px;
	}
</style>
