<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '#lib/api.ts';
	import { t, apiErrorText } from '#lib/i18n/index.svelte.ts';
	import { modelStatus, type LocalModel } from './model.ts';
	import { msg } from './labels.ts';
	let {
		model,
		localAllowed,
		onmodelchange,
	}: { model: LocalModel; localAllowed: boolean; onmodelchange: () => void } = $props();
	// 1.77: provider (OpenAI or Claude) and, where an administrator allowed
	// it, answers with the provider and the Agent's tools.
	type Profile = {
		local: string;
		cloud: string;
		keySet: boolean;
		provider?: 'openai' | 'claude';
		tools?: boolean;
		toolsAllowed?: boolean;
	};
	type Reliability = {
		answers: number;
		native: number;
		text: number;
		repaired: number;
		corrections: number;
		failed: number;
		noTool: number;
		rounds: number;
		medianMs: number;
	};
	type Health = LocalModel & {
		toolCapable: boolean;
		toolsUnknown?: boolean;
		contextLength?: number;
		selfTest?: { passed: number; total: number; milliseconds: number; finished: string };
		weak?: boolean;
		unattendedConfirmed?: boolean;
		reliability?: Reliability;
	};
	// 1.83 (I.1): scheduled runs with a model whose self-test was weak
	// start only after this switch, saved per model.
	async function setUnattended(confirmed: boolean) {
		if (!health) return;
		healthBusy = true;
		healthProblem = '';
		try {
			await api.put('/personal-agent/model-health/unattended', { confirmed });
			health = { ...health, unattendedConfirmed: confirmed };
		} catch (e) {
			healthProblem = apiErrorText(e);
		} finally {
			healthBusy = false;
		}
	}
	let health = $state<Health | null>(null);
	let healthBusy = $state(false);
	let healthProblem = $state('');
	let savedLocal = '';

	let profile = $state<Profile | null>(null),
		models = $state<string[]>([]),
		problem = $state(''),
		message = $state(''),
		key = $state(''),
		forget = $state(false),
		busy = $state(false);
	// The installed models plus the saved choice, even if Ollama does not list it right now.
	const localChoices = $derived([...new Set([...models, profile?.local || ''].filter(Boolean))]);
	onMount(async () => {
		try {
			profile = await api.get<Profile>('/personal-agent/model');
			savedLocal = profile.local;
			if (localAllowed) {
				void loadHealth(false);
				api
					.get<string[]>('/personal-agent/models')
					.then((m) => (models = Array.isArray(m) ? m : []))
					.catch(() => {});
			}
		} catch (e) {
			problem = apiErrorText(e);
		}
	});
	async function loadHealth(probe: boolean) {
		if (healthBusy || !localAllowed) return;
		healthBusy = true;
		healthProblem = '';
		try {
			health = probe
				? await api.post<Health>('/personal-agent/model-health/selftest', {})
				: await api.get<Health>('/personal-agent/model-health');
		} catch (e) {
			healthProblem = apiErrorText(e);
		} finally {
			healthBusy = false;
		}
	}
	async function refreshHealth(probe: boolean) {
		await loadHealth(false);
		if (probe && health?.toolCapable) await loadHealth(true);
	}

	async function scan() {
		busy = true;
		problem = '';
		message = '';
		try {
			onmodelchange();
			const m = await api.get<string[]>('/personal-agent/models');
			models = Array.isArray(m) ? m : [];
			void loadHealth(false);
			message =
				models.length === 1
					? t('papim.model.foundOne')
					: t('papim.model.found', { count: models.length });
		} catch (e) {
			problem = apiErrorText(e);
		} finally {
			busy = false;
		}
	}
	async function save() {
		if (!profile) return;
		busy = true;
		problem = '';
		message = '';
		try {
			profile = await api.put<Profile>('/personal-agent/model', {
				local: profile.local,
				cloud: profile.cloud,
				key,
				forgetKey: forget,
				provider: profile.provider ?? 'openai',
				...(profile.toolsAllowed ? { tools: !!profile.tools } : {}),
			});
			key = '';
			forget = false;
			message = t('papim.model.saved');
			const changed = savedLocal !== profile.local;
			savedLocal = profile.local;
			onmodelchange();
			if (localAllowed) void refreshHealth(changed);
		} catch (e) {
			problem = apiErrorText(e);
		} finally {
			busy = false;
		}
	}
</script>

<section class="model">
	<h3>{t('papim.model.title')}</h3>
	{#if profile}
		{#if localAllowed}
			<p role="status">{modelStatus(model)}</p>
			{#if model.state === 'offline'}<p>{t('papim.model.startLocal')}</p>
			{:else if model.state === 'missing'}<p>{t('papim.model.chooseLocal')}</p>{/if}
			<!-- A select, not a datalist: the datalist popup crashes the Android WebView of the Kyce app. -->
			<label
				>{t('papim.model.local')}<select bind:value={profile.local}>
					<option value="">{t('papim.model.auto')}</option>
					{#each localChoices as name (name)}<option value={name}>{name}</option>{/each}
				</select></label
			>
			<button class="btn" disabled={busy} onclick={scan}>{t('papim.model.scan')}</button>

			<div class="model-health" aria-busy={healthBusy}>
				<h4>{msg('health.title')}</h4>
				<p>{msg('health.explainer')}</p>
				{#if health?.state === 'ready'}
					<p role="status">
						{msg(
							health.toolsUnknown
								? 'health.unknown'
								: health.toolCapable
									? 'health.capable'
									: 'health.unsupported',
						)}
					</p>
					{#if health.selfTest}
						<p role="status">
							{t('pa.health.score', {
								passed: health.selfTest.passed,
								total: health.selfTest.total,
								seconds: Math.round(health.selfTest.milliseconds / 100) / 10,
							})}
						</p>
					{/if}
					{#if health.weak}
						<p class="warn" role="alert">{msg('health.weak')}</p>
						<label class="check"
							><input
								type="checkbox"
								checked={!!health.unattendedConfirmed}
								disabled={healthBusy}
								onchange={(e) => setUnattended(e.currentTarget.checked)}
							/>{msg('health.unattended')}</label
						>
					{/if}
					{#if health.reliability}
						<h4>{msg('health.reliability')}</h4>
						<ul class="model-reliability">
							<li>{t('pa.health.answers', { n: health.reliability.answers })}</li>
							<li>
								{t('pa.health.calls', {
									native: health.reliability.native,
									text: health.reliability.text,
								})}
							</li>
							<li>
								{t('pa.health.fixed', {
									repaired: health.reliability.repaired,
									corrections: health.reliability.corrections,
								})}
							</li>
							<li>
								{t('pa.health.failed', {
									failed: health.reliability.failed,
									noTool: health.reliability.noTool,
								})}
							</li>
							<li>
								{t('pa.health.median', {
									seconds: Math.round(health.reliability.medianMs / 100) / 10,
								})}
							</li>
						</ul>
					{/if}
					{#if health.toolCapable}
						<button class="btn" disabled={healthBusy || busy} onclick={() => loadHealth(true)}>
							{msg(healthBusy ? 'health.running' : 'health.test')}
						</button>
					{/if}
				{/if}
				{#if healthProblem}<p role="alert">{healthProblem}</p>{/if}
			</div>
		{:else}<p>{t('papim.model.noAccess')}</p>{/if}
		<details>
			<summary>{t('papim.model.cloud')}</summary>
			<p>{t('papim.model.scope')}</p>
			<label
				>{t('papim.model.provider')}<select class="field" bind:value={profile.provider}
					><option value="openai">OpenAI</option><option value="claude">Claude (Anthropic)</option
					></select
				></label
			>
			<label>{t('papim.model.external')}<input maxlength="128" bind:value={profile.cloud} /></label>
			<label
				>{t('papim.model.key')}<input
					type="password"
					autocomplete="new-password"
					bind:value={key}
					placeholder={profile.keySet ? t('papim.model.stored') : ''}
				/></label
			>
			{#if profile.keySet}<label class="check"
					><input type="checkbox" bind:checked={forget} />{t('papim.model.forget')}</label
				>{/if}
			{#if profile.toolsAllowed}
				<label class="check"
					><input type="checkbox" bind:checked={profile.tools} />{t('papim.model.tools')}</label
				>
				<p class="warn">{t('papim.model.toolsWarn')}</p>
			{:else}<p>{t('papim.model.toolsOff')}</p>{/if}
		</details>
		<button class="btn primary" disabled={busy || healthBusy} onclick={save}
			>{t('common.save')}</button
		>
	{/if}
	{#if problem}<p role="alert">{problem}</p>{/if}{#if message}<p role="status">{message}</p>{/if}
</section>

<style>
	.model {
		display: grid;
		gap: 0.7rem;
		color: inherit;
	}
	.model-health {
		display: grid;
		gap: 0.45rem;
	}
	.model-reliability {
		margin: 0;
		padding-left: 1.2rem;
		display: grid;
		gap: 0.2rem;
	}
	.model-health h4,
	.model h3,
	.model p {
		margin: 0;
	}
	.model label:not(.check) {
		display: grid;
		gap: 0.3rem;
	}
	.model input:not([type='checkbox']) {
		width: 100%;
		box-sizing: border-box;
		color: inherit;
		background: var(--surface, transparent);
		padding: 0.6rem;
		border: 1px solid var(--border);
		border-radius: 0.55rem;
	}
	.model button {
		justify-self: start;
	}
	.model summary {
		cursor: pointer;
	}
	.model details[open] {
		display: grid;
		gap: 0.6rem;
	}
	.model details[open] > :global(*) {
		margin-block: 0.45rem;
	}
	.model .check {
		display: flex;
		align-items: center;
		gap: 0.4rem;
	}
</style>
