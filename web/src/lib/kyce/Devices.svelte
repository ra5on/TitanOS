<script lang="ts">
	// 1.88: no choice of device. The bar shows which phone Kyce shares
	// everything with, what still waits for it, and the TitanOS tools.
	import type { Phone, Peer, Call } from './records.ts';
	import type { State } from '../personal-agent/api.ts';
	import KillSwitch from '../personal-agent/KillSwitch.svelte';
	import AndroidApps from '../../routes/account/AndroidApps.svelte';
	import Storage from './Storage.svelte';
	let {
		snapshot,
		phone,
		peer,
		online,
		notice,
		load,
		withdraw,
		refresh,
		tr,
		localApp,
		standalone,
		advanced = $bindable(),
		panel = $bindable(),
	}: {
		snapshot: State;
		phone?: Phone;
		peer?: Peer;
		online?: boolean;
		notice: string;
		load: () => void;
		withdraw: (c: Call, method?: string) => void;
		refresh: () => void;
		tr: (de: string, en: string) => string;
		localApp: boolean;
		standalone: boolean;
		advanced: boolean;
		panel: string;
	} = $props();
	const waiting = $derived(peer?.pending?.length ?? 0);
	function description(c?: Call) {
		return c?.method === 'submit'
			? String(c.args.question)
			: c?.method === 'approve'
				? tr('Entscheidung', 'Decision')
				: tr('Einstellungen', 'Settings');
	}
	const toggle = (name: string) => (panel = panel === name ? '' : name);
</script>

{#snippet entries()}
	<button
		onclick={() => {
			advanced = !advanced;
			panel = '';
		}}>{advanced ? 'Kyce' : tr('TitanOS-Werkzeuge', 'TitanOS tools')}</button
	>
	{#if !localApp && !standalone}
		<button aria-expanded={panel === 'pair'} onclick={() => toggle('pair')}
			>{tr('Verbindungen', 'Connections')}</button
		>
		<button aria-expanded={panel === 'storage'} onclick={() => toggle('storage')}
			>{tr('Speicherort', 'Storage')}</button
		>
	{/if}
{/snippet}

<div class="kywrap">
	<nav class="kybar pa-ui" aria-label="Kyce">
		{#if phone}
			<button
				class="status"
				aria-expanded={panel === 'queue'}
				onclick={() => toggle('queue')}
				title={tr('Abgleich mit dem Handy', 'Sync with the phone')}
			>
				<span class="dot" class:on={online} aria-hidden="true"></span>
				{phone.name} · {online
					? tr('verbunden', 'connected')
					: tr('nicht erreichbar', 'unreachable')}
				{#if waiting}· {waiting} {tr('wartet', 'waiting')}{/if}
			</button>
		{/if}
		<span class="grow"></span>
		<!-- Wide: the three entries side by side; narrow: one button opens them as a list. -->
		<span class="wide-only">{@render entries()}</span>
		<button class="narrow-only" aria-expanded={panel === 'menu'} onclick={() => toggle('menu')}
			>TitanOS ▾</button
		>
		{#if !advanced}<KillSwitch compact kill={snapshot.settings.kill} onchange={refresh} />{/if}
	</nav>
	{#if notice}<p class="kynotice" role="status">{notice}</p>{/if}
	{#if panel}
		<section class="kypanel">
			<button class="dismiss" onclick={() => (panel = '')}>{tr('Schließen', 'Close')}</button>
			{#if panel === 'menu'}<div class="menu">{@render entries()}</div>
			{:else if panel === 'pair'}<AndroidApps onchange={load} />
			{:else if panel === 'storage'}<Storage {tr} />
			{:else if panel === 'queue' && phone}
				<h3>
					{phone.name} · {online
						? tr('verbunden', 'connected')
						: tr('nicht erreichbar', 'unreachable')}
				</h3>
				<p>
					{tr(
						'Chats, Kontaktregeln, Einstellungen und Wissen gleichen sich automatisch ab. Aufträge für das Handy warten hier, bis es erreichbar ist.',
						'Chats, contact rules, settings and knowledge sync by themselves. Jobs for the phone wait here until it is reachable.',
					)}
				</p>
				{#if peer?.updated}
					<p>
						{tr('Zuletzt abgeglichen', 'Last synced')} · {new Date(peer.updated).toLocaleString()}
					</p>
				{/if}
				{#each peer?.pending || [] as c}
					<p>
						{description(c)} · {c.claimed
							? tr('Das Handy arbeitet daran', 'The phone is working on it')
							: tr('Wartet auf das Handy', 'Waiting for the phone')}
						{#if !c.claimed}<button onclick={() => withdraw(c)}
								>{tr('Zurückziehen', 'Withdraw')}</button
							>{/if}
					</p>
				{/each}
				{#each (peer?.receipts || []).slice().reverse() as r}
					<p>
						{description(r.command)} · {r.error ||
							(r.command?.method === 'prefs'
								? tr('Auf dem Handy aktiv', 'Active on phone')
								: tr('Vom Handy übernommen', 'Accepted by phone'))}
					</p>
				{/each}
			{/if}
		</section>
	{/if}
</div>

<style>
	.kywrap {
		display: contents;
	}
	.kybar {
		container-type: inline-size;
	}
	.wide-only {
		display: contents;
	}
	.narrow-only {
		display: none;
	}
	@container (max-width: 620px) {
		.wide-only {
			display: none;
		}
		.narrow-only {
			display: inline-block;
		}
	}
	.menu {
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: 0.4rem;
	}
	.kybar {
		display: flex;
		align-items: center;
		gap: 0.4rem;
		padding: 0.35rem 0.6rem;
		flex-wrap: nowrap;
		background: var(--surface);
		border-bottom: 1px solid var(--border);
	}
	.grow {
		flex: 1;
	}
	.kybar > button,
	.kybar :global(button) {
		flex: none;
	}
	.kybar .status {
		flex: 0 1 auto;
	}
	.kybar button,
	.kypanel button {
		max-width: 100%;
		color: inherit;
		background: var(--chip, var(--surface));
		border: 1px solid var(--border);
		border-radius: 2rem;
		padding: 0.35rem 0.7rem;
		cursor: pointer;
		font: inherit;
		font-size: 0.85rem;
		text-align: left;
		overflow-wrap: anywhere;
	}
	.kybar .status {
		min-width: 0;
		flex: 0 1 auto;
		line-height: 1.25;
		display: inline-flex;
		align-items: center;
		gap: 0.45rem;
		background: transparent;
		border-color: transparent;
	}
	.kybar .status:hover {
		border-color: var(--border);
	}
	.dot {
		width: 0.55rem;
		height: 0.55rem;
		flex: none;
		border-radius: 50%;
		border: 2px solid var(--text-muted, currentColor);
	}
	.dot.on {
		background: var(--success, #2f9e5b);
		border-color: var(--success, #2f9e5b);
	}
	.kynotice {
		margin: 0;
		padding: 0.4rem 0.8rem;
		overflow-wrap: anywhere;
	}
	.kypanel {
		overflow: auto;
		max-height: 50%;
		padding: 0.75rem 1rem;
		background: var(--surface);
		border-bottom: 1px solid var(--border);
		overflow-wrap: anywhere;
	}
	.kypanel p {
		margin: 0.4rem 0;
	}
	.dismiss {
		float: right;
	}
</style>
