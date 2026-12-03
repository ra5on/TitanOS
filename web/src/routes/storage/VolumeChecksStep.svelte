<script lang="ts" module>
	export type CheckJob = {
		id: string;
		name: string;
		kind: string;
		target: string;
		every: string;
		weekdays: number[];
		monthDay: number;
		time: string;
		[key: string]: unknown;
	};
	export type PlannedChecks = { jobs: CheckJob[]; error?: string; message?: string };
</script>

<script lang="ts">
	// 1.78 (owner 03.12.2026: "danach muss ich sie manuell selber anlegen …
	// da wäre so ein Durchlaufdialog oder dass ich direkt dann Uhrzeiten
	// einstellen kann … sinnvoll, außer ich sage, das brauche ich nicht"):
	// the step after creating a volume. The checks chosen before are planned
	// already; here the person sets their day and time, leaves single ones
	// out or says that none are needed. Saved through the same route as the
	// maintenance page (Werkzeuge › Wartung), so the same rules apply.
	import { untrack } from 'svelte';
	import { api, ApiError } from '#lib/api.ts';
	import { errorText, i18n, t } from '#lib/i18n/index.svelte.ts';

	type Checks = { parity: boolean; smartShort: boolean; smartLong: boolean; snapshots: boolean };

	let {
		volume,
		checks,
		planned: first,
		ondone,
	}: { volume: string; checks: Checks; planned: PlannedChecks; ondone: () => void } = $props();

	let planned = $state<PlannedChecks>({ jobs: [] });
	let keep = $state<Record<string, boolean>>({});
	let drafts = $state<Record<string, { weekday: number; monthDay: number; time: string }>>({});
	let busy = $state(false);
	let error = $state('');
	function take(p: PlannedChecks) {
		planned = { ...p, jobs: p.jobs ?? [] };
		for (const j of planned.jobs) {
			keep[j.id] = true;
			drafts[j.id] = {
				weekday: j.weekdays?.[0] ?? 0,
				monthDay: j.monthDay || 1,
				time: j.time || '03:30',
			};
		}
	}
	take(untrack(() => first));

	const weekdays = $derived(
		[1, 2, 3, 4, 5, 6, 0].map((day) => ({
			day,
			// 18.10.2026 is a Sunday, the 0 of the maintenance jobs.
			name: new Intl.DateTimeFormat(i18n.locale, { weekday: 'long' }).format(
				new Date(2026, 9, 18 + day),
			),
		})),
	);
	const kindName = (kind: string) =>
		t(
			kind === 'smart-short'
				? 'create.step.smartShort'
				: kind === 'smart-long'
					? 'create.step.smartLong'
					: kind === 'snapshot'
						? 'create.step.snapshot'
						: 'create.step.raidCheck',
		);

	// Saves the chosen times; what is left out (or everything, "none") goes.
	async function save(none: boolean) {
		busy = true;
		error = '';
		try {
			const status = await api.get<{ settings: { jobs: CheckJob[]; [key: string]: unknown } }>(
				'/maintenance',
			);
			const ids = new Set(planned.jobs.map((j) => j.id));
			const jobs = status.settings.jobs
				.filter((j) => !ids.has(j.id) || (!none && keep[j.id]))
				.map((j) => {
					const d = ids.has(j.id) ? drafts[j.id] : undefined;
					if (!d) return j;
					return {
						...j,
						time: d.time,
						weekdays: j.every === 'weekly' ? [d.weekday] : j.weekdays,
						monthDay: j.every === 'monthly' ? d.monthDay : j.monthDay,
					};
				});
			await api.put('/maintenance', { ...status.settings, jobs });
			ondone();
		} catch (e) {
			error =
				e instanceof ApiError
					? errorText(e.code) + (e.message && e.code === 'invalid' ? ' ' + e.message : '')
					: errorText('internal');
			busy = false;
		}
	}
	async function retry() {
		busy = true;
		error = '';
		try {
			take(
				await api.post<PlannedChecks>(
					'/storage/volumes/' + encodeURIComponent(volume) + '/checks',
					checks,
				),
			);
		} catch (e) {
			error = errorText(e instanceof ApiError ? e.code : 'internal');
		} finally {
			busy = false;
		}
	}
</script>

<section class="tile ui-card step" aria-labelledby="checks-step-title">
	<div class="card-head"><h3 id="checks-step-title">{t('create.step.title')}</h3></div>
	<p class="set-row wide muted small">{t('create.step.intro', { volume })}</p>
	{#if planned.error}
		<p class="notice-error set-row wide" role="alert">
			{t('create.step.failed')}
			{errorText(planned.error)}{planned.message ? ' (' + planned.message + ')' : ''}
		</p>
	{:else if planned.jobs.length === 0}
		<p class="set-row wide muted">{t('create.step.nothing')}</p>
	{/if}
	{#each planned.jobs as j (j.id)}
		{@const d = drafts[j.id]}
		<div class="set-row job">
			<label class="job-name"
				><input type="checkbox" bind:checked={keep[j.id]} disabled={busy} /><span
					><b>{kindName(j.kind)}</b><span class="muted small">{j.name}</span></span
				></label
			>
			<div class="when">
				{#if j.every === 'weekly'}
					<select
						class="field"
						aria-label={t('create.step.weekday')}
						bind:value={d.weekday}
						disabled={busy || !keep[j.id]}
					>
						{#each weekdays as w (w.day)}<option value={w.day}>{w.name}</option>{/each}
					</select>
				{:else if j.every === 'monthly'}
					<select
						class="field"
						aria-label={t('create.step.monthDay')}
						bind:value={d.monthDay}
						disabled={busy || !keep[j.id]}
					>
						{#each Array.from({ length: 28 }, (_, i) => i + 1) as day (day)}<option value={day}
								>{t('create.step.day', { day })}</option
							>{/each}
					</select>
				{:else}<span class="muted small">{t('create.step.daily')}</span>{/if}
				<input
					class="field"
					type="time"
					aria-label={t('create.step.time')}
					bind:value={d.time}
					disabled={busy || !keep[j.id]}
				/>
			</div>
		</div>
	{/each}
	<p class="set-row wide muted small">{t('create.step.later')}</p>
	{#if error}<p class="notice-error set-row wide" role="alert">{error}</p>{/if}
</section>
<div class="dialog-actions">
	{#if planned.error}
		<button type="button" class="btn btn-primary" disabled={busy} onclick={retry}
			>{t('create.step.retry')}</button
		>
		<button type="button" class="btn" disabled={busy} onclick={ondone}
			>{t('create.step.close')}</button
		>
	{:else if planned.jobs.length}
		<button type="button" class="btn" disabled={busy} onclick={() => save(true)}
			>{t('create.step.none')}</button
		>
		<button type="button" class="btn btn-primary" disabled={busy} onclick={() => save(false)}
			>{t('create.step.save')}</button
		>
	{:else}
		<button type="button" class="btn btn-primary" onclick={ondone}>{t('create.step.close')}</button>
	{/if}
</div>

<style>
	/* A text over the whole width of the card (.set-row is two columns). */
	.set-row.wide {
		grid-template-columns: minmax(0, 1fr);
		margin: 0;
	}
	.job {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-2) var(--space-4);
	}
	.job-name {
		display: flex;
		align-items: flex-start;
		gap: var(--space-2);
		min-width: 0;
		flex: 1 1 16em;
	}
	.job-name > span {
		display: grid;
		gap: 2px;
		min-width: 0;
	}
	.when {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		align-items: center;
	}
	.when .field {
		width: auto;
	}
</style>
