<script lang="ts">
	// 1.54 (PLAN §142/§143, owner 29.11.2026): how sure an answer must be
	// (pages that agree), what the Agent knows about the person and the
	// Abläufe it follows per kind of question – each switchable.
	import { onMount } from 'svelte';
	import { apiErrorText, i18n } from '#lib/i18n/index.svelte.ts';
	import { listRoutines, type Profile, type Routine, type Settings } from './api.ts';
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
	let routines = $state<Routine[]>([]),
		error = $state(''),
		saved = $state(false);
	// The fields keep what the person types until saved.
	let place = $state(''),
		team = $state(''),
		language = $state<Profile['language']>('');
	onMount(() => {
		place = settings.profile?.place ?? '';
		team = settings.profile?.team ?? '';
		language = settings.profile?.language ?? '';
		void listRoutines()
			.then((r) => (routines = Array.isArray(r) ? r : []))
			.catch((e) => (error = apiErrorText(e)));
	});
	const english = $derived(i18n.locale === 'en');
	async function save(s: Partial<Settings>) {
		error = '';
		saved = false;
		try {
			await onsave(s);
			saved = true;
		} catch (e) {
			error = apiErrorText(e);
		}
	}
	function routineOn(r: Routine): boolean {
		return !settings.routinesOff?.[r.id];
	}
	function toggle(r: Routine, on: boolean) {
		const off = { ...(settings.routinesOff ?? {}) };
		if (on) delete off[r.id];
		else off[r.id] = true;
		void save({ routinesOff: off });
	}
</script>

<div class="pa-answers">
	<label class="pa-field pa-answer-row"
		><span><b>{msg('sourcesAgree')}</b><small>{msg('sourcesHint')}</small></span>
		<select
			aria-label={msg('sourcesAgree')}
			value={String(settings.sources || 2)}
			disabled={pending}
			onchange={(e) => void save({ sources: Number(e.currentTarget.value) })}
			>{#each [1, 2, 3, 4, 5] as n}<option value={String(n)}
					>{n}{n === 2 ? ' · ' + msg('default') : ''}</option
				>{/each}</select
		></label
	>
	<h3>{msg('profile')}</h3>
	<p class="pa-muted">{msg('profileHint')}</p>
	<label class="pa-field"
		>{msg('profilePlace')}<input
			type="text"
			autocomplete="postal-code"
			maxlength="120"
			placeholder="56170"
			bind:value={place}
			oninput={() => (saved = false)}
			disabled={pending}
		/></label
	>
	<label class="pa-field"
		>{msg('profileTeam')}<input
			type="text"
			maxlength="60"
			bind:value={team}
			oninput={() => (saved = false)}
			disabled={pending}
		/></label
	>
	<label class="pa-field"
		>{msg('profileLanguage')}<select bind:value={language} disabled={pending}
			><option value="">{msg('profileLanguageAuto')}</option><option value="de">Deutsch</option
			><option value="en">English</option></select
		></label
	>
	<button
		class="pa-button"
		disabled={pending}
		onclick={() => void save({ profile: { place: place.trim(), team: team.trim(), language } })}
		>{msg('save')}</button
	>{#if saved}<small role="status">{msg('saved')}</small>{/if}
	<h3>{msg('routines')}</h3>
	<p class="pa-muted">{msg('routinesHint')}</p>
	<ul class="pa-routines">
		{#each routines as r (r.id)}<li>
				<label class="pa-toggle"
					><input
						type="checkbox"
						checked={routineOn(r)}
						disabled={pending}
						onchange={(e) => toggle(r, e.currentTarget.checked)}
					/><b>{english ? r.titleEn : r.title}</b></label
				>
				<p class="pa-routine-steps">{english ? r.stepsEn : r.steps}</p>
			</li>{/each}
	</ul>
	{#if error}<p class="pa-warning" role="alert">{error}</p>{/if}
</div>

<style>
	.pa-answers {
		display: grid;
		gap: 10px;
	}
	.pa-answers h3 {
		margin: 12px 0 0;
	}
	.pa-answers > .pa-muted {
		margin: 0;
	}
	.pa-answers > button {
		justify-self: start;
	}
	.pa-answer-row {
		display: flex;
		flex-wrap: wrap;
		gap: 8px 12px;
		align-items: center;
		justify-content: space-between;
	}
	.pa-answer-row > span {
		display: grid;
		gap: 2px;
		flex: 1 1 14em;
	}
	.pa-routines {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 10px;
	}
	.pa-routine-steps {
		margin: 4px 0 0;
		white-space: pre-line;
		overflow-wrap: anywhere;
		word-break: normal;
		font-size: 0.92em;
	}
</style>
