<script lang="ts">
	// 1.83 (AP K.5): the emergency stop ("Not-Aus") of the Agent, in
	// Aufträge and in the head of the Agent. A simple confirmation; lifting
	// it is a button of its own and never continues anything by itself –
	// only "Alles fortsetzen" continues the tasks and rules the stop paused.
	import Icon from '#lib/components/Icon.svelte';
	import Dialog from '#lib/components/Dialog.svelte';
	import { apiErrorText, t, type MessageKey } from '#lib/i18n/index.svelte.ts';
	import { killAgent, resumeAgent, type KillState } from './api.ts';
	import { msg } from './labels.ts';

	let {
		kill,
		compact = false,
		labeled = false,
		onchange,
	}: {
		/** Settings.kill: set while the stop is on. */
		kill?: KillState;
		/** Only the round button (head of the Agent); the state stays readable as its label. */
		compact?: boolean;
		/** 1.89: compact, but with its name beside the symbol (head of Kyce). */
		labeled?: boolean;
		/** After a change: the page reads the state again. */
		onchange?: () => void;
	} = $props();

	let asking = $state<'' | 'kill' | 'resume'>(''),
		busy = $state(false),
		error = $state(''),
		note = $state('');

	const since = $derived(kill ? new Date(kill.at).toLocaleString() : '');
	const k = (key: string, values?: Record<string, string | number>) =>
		t(('pa.kill.' + key) as MessageKey, values);

	async function stop() {
		busy = true;
		error = '';
		try {
			const out = await killAgent();
			note = k('done', { cancelled: out.cancelled, tasks: out.tasks, rules: out.rules });
			asking = '';
			onchange?.();
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = false;
		}
	}
	async function resume(all: boolean) {
		busy = true;
		error = '';
		try {
			const out = await resumeAgent(all);
			note = all ? k('resumedAll', { tasks: out.tasks, rules: out.rules }) : k('resumed');
			asking = '';
			onchange?.();
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = false;
		}
	}
</script>

{#if compact}
	<button
		type="button"
		class="pa-round pa-kill-round"
		class:pa-kill-pill={labeled}
		class:on={!!kill}
		aria-label={kill ? k('active', { time: since }) + ' · ' + k('resume') : k('button')}
		title={kill ? k('active', { time: since }) : k('button')}
		onclick={() => (asking = kill ? 'resume' : 'kill')}
		><Icon name={kill ? 'play' : 'stop'} />{#if labeled}<span
				>{kill ? k('resume') : k('button')}</span
			>{/if}</button
	>
{:else}
	<div class="pa-kill">
		{#if kill}
			<p class="pa-status pa-kill-on" role="status">
				<Icon name="stop" size={16} /><span
					><b>{k('active', { time: since })}</b>{#if kill.by === 'api'}<small>{k('byApi')}</small
						>{/if}<small>{k('activeHint')}</small></span
				>
			</p>
			<button type="button" class="pa-button" disabled={busy} onclick={() => (asking = 'resume')}
				><Icon name="play" />{k('resume')}</button
			>
		{:else}
			<button
				type="button"
				class="pa-button pa-kill-button"
				disabled={busy}
				onclick={() => (asking = 'kill')}><Icon name="stop" />{k('button')}</button
			>
		{/if}
		{#if note}<p class="pa-muted" role="status">{note}</p>{/if}
		{#if error && !asking}<p class="pa-warning" role="alert">{error}</p>{/if}
	</div>
{/if}

{#if asking === 'kill'}
	<Dialog title={k('title')} locked={busy} onclose={() => (asking = '')}>
		<p>{k('text')}</p>
		{#if error}<p class="pa-warning" role="alert">{error}</p>{/if}
		<div class="dialog-actions">
			<button type="button" class="btn" disabled={busy} onclick={() => (asking = '')}
				>{msg('cancel')}</button
			>
			<button type="button" class="btn btn-danger" disabled={busy} onclick={stop}
				>{k('confirm')}</button
			>
		</div>
	</Dialog>
{:else if asking === 'resume'}
	<Dialog title={k('resumeTitle')} locked={busy} onclose={() => (asking = '')}>
		<p>{k('resumeText')}</p>
		{#if error}<p class="pa-warning" role="alert">{error}</p>{/if}
		<div class="dialog-actions">
			<button type="button" class="btn" disabled={busy} onclick={() => (asking = '')}
				>{msg('cancel')}</button
			>
			<button type="button" class="btn" disabled={busy} onclick={() => resume(false)}
				>{k('resumeOnly')}</button
			>
			<button type="button" class="btn btn-primary" disabled={busy} onclick={() => resume(true)}
				>{k('resumeAll')}</button
			>
		</div>
	</Dialog>
{/if}

<style>
	.pa-kill {
		display: grid;
		gap: 8px;
		justify-items: start;
	}
	.pa-kill-on {
		display: flex;
		align-items: flex-start;
		gap: 8px;
		margin: 0;
	}
	.pa-kill-on span {
		display: grid;
		gap: 2px;
		overflow-wrap: anywhere;
	}
	.pa-kill-button {
		color: var(--danger, var(--pa-text));
		border-color: color-mix(in srgb, var(--danger, currentColor) 45%, transparent);
	}
	.pa-round.pa-kill-pill {
		display: inline-flex;
		align-items: center;
		height: 36px;
		width: auto;
		gap: 0.35rem;
		padding: 0 0.75rem;
		border-radius: 2rem;
		font-size: 0.85rem;
	}
	.pa-kill-round.on {
		outline: 2px solid var(--danger, currentColor);
		outline-offset: 1px;
	}
	.pa-kill p {
		margin: 0;
		overflow-wrap: anywhere;
	}
</style>
