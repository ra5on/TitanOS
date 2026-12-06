<script lang="ts">
	import type { Args, Phone, Peer, Call } from './records.ts';
	import type { State } from '../personal-agent/api.ts';
	import KillSwitch from '../personal-agent/KillSwitch.svelte';
	import AndroidApps from '../../routes/account/AndroidApps.svelte';
	let {
		snapshot,
		devices,
		peer,
		online,
		selected,
		notice,
		choose,
		load,
		retry,
		withdraw,
		refresh,
		post,
		tr,
		localApp,
		standalone,
		advanced = $bindable(),
		panel = $bindable(),
		deadline = $bindable(),
		extra = $bindable(),
		hold = $bindable(),
	}: {
		snapshot: State;
		devices: Phone[];
		peer?: Peer;
		online?: boolean;
		selected: string;
		notice: string;
		choose: (id: string) => void;
		load: () => void;
		retry: (c: Call) => void;
		withdraw: (c: Call, method?: string) => void;
		refresh: () => void;
		post: (v: Args) => void;
		tr: (de: string, en: string) => string;
		localApp: boolean;
		standalone: boolean;
		advanced: boolean;
		panel: string;
		deadline: string;
		extra: string[];
		hold: boolean;
	} = $props();
	function description(c?: Call) {
		return c?.method === 'submit'
			? String(c.args.question)
			: c?.method === 'approve'
				? tr('Entscheidung', 'Decision')
				: tr('Einstellungen', 'Settings');
	}
</script>

<nav class="kybar pa-ui" aria-label="Kyce">
	<select
		aria-label={tr('Gerät', 'Device')}
		value={selected}
		onchange={(e) => choose(e.currentTarget.value)}
	>
		<option value="">Kyce · TitanOS</option>
		{#each devices as d}<option value={d.id}>{d.name} · {d.online ? 'online' : 'offline'}</option
			>{/each}
	</select>
	{#if !selected}
		<button
			onclick={() => {
				advanced = !advanced;
				panel = '';
			}}>{advanced ? 'Kyce' : tr('TitanOS-Werkzeuge', 'TitanOS tools')}</button
		>
		{#if !localApp && !standalone}<button onclick={() => (panel = panel === 'pair' ? '' : 'pair')}
				>{tr('Verbindungen', 'Connections')}</button
			>{/if}
	{:else if peer}
		<button
			onclick={() => {
				panel = '';
				post({ people: true });
			}}>{tr('Kontaktregeln', 'Contact rules')}</button
		>
		<button onclick={() => (panel = panel === 'queue' ? '' : 'queue')}
			>{tr('Abgleich', 'Sync')} · {peer.pending?.length || 0}</button
		>
		<button onclick={() => (panel = panel === 'targets' ? '' : 'targets')}
			>{tr('Ziele & Frist', 'Targets & deadline')} · {extra.length + 1}</button
		>
	{/if}
	{#if !advanced}<KillSwitch compact kill={snapshot.settings.kill} onchange={refresh} />{/if}
</nav>
{#if notice}<p role="status">{notice}</p>{/if}
{#if panel}
	<section class="kypanel">
		<button class="dismiss" onclick={() => (panel = '')}>{tr('Schließen', 'Close')}</button>
		{#if panel === 'pair'}<AndroidApps onchange={load} />
		{:else if panel === 'targets'}
			<h3>{tr('Auftrag zusätzlich ausführen auf', 'Also run on')}</h3>
			<button onclick={() => (extra = devices.filter((d) => d.id !== selected).map((d) => d.id))}
				>{tr('Alle Handys', 'All phones')}</button
			>
			{#each devices.filter((d) => d.id !== selected) as d}<label
					><input type="checkbox" value={d.id} bind:group={extra} />{d.name}</label
				>{/each}
			<label
				>{tr('Ohne Frist unbegrenzt warten', 'Wait indefinitely unless a deadline is set')}<input
					type="datetime-local"
					bind:value={deadline}
				/></label
			>
			<label
				><input type="checkbox" bind:checked={hold} />{tr(
					'Diesen Auftrag vor der Übergabe erneut bestätigen',
					'Confirm this job before handover',
				)}</label
			>
		{:else if peer}
			<h3>{devices.find((d) => d.id === selected)?.name} · {online ? 'online' : 'offline'}</h3>
			<p>
				{tr('Letzter gespeicherter Stand', 'Last saved snapshot')} · {new Date(
					peer.updated,
				).toLocaleString()}
			</p>
			{#each peer.pending || [] as c}
				<p>
					{description(c)} · {c.claimed
						? tr('Wartet auf Bestätigung', 'Awaiting receipt')
						: tr('Wartet auf Handy', 'Waiting for phone')}
					{#if c.hold}<button disabled={!online} onclick={() => withdraw(c, 'release')}
							>{tr('Freigeben', 'Approve')}</button
						>{/if}
					{#if !c.claimed}<button onclick={() => withdraw(c)}
							>{tr('Zurückziehen', 'Withdraw')}</button
						>{/if}
				</p>
			{/each}
			{#each (peer.receipts || []).slice().reverse() as r}
				<p>
					{description(r.command)} · {r.error ||
						(r.command?.method === 'prefs' && !peer.caps.notificationAccess
							? tr(
									'Übernommen · Benachrichtigungszugriff prüfen',
									'Saved · check notification access',
								)
							: r.command?.method === 'prefs'
								? tr('Auf dem Handy aktiv', 'Active on phone')
								: tr('Vom Handy übernommen', 'Accepted by phone'))}
				</p>
				{#if r.error && r.command?.method === 'prefs'}
					{@const c = r.command}
					<details>
						<summary>{tr('Welche Fassung soll gelten?', 'Which version should apply?')}</summary>
						<b>{tr('Am Handy', 'On phone')}</b>
						<pre>{JSON.stringify(
								Object.fromEntries(Object.keys(c.args).map((k) => [k, peer?.state.prefs[k]])),
								null,
								2,
							)}</pre>
						<b>TitanOS</b>
						<pre>{JSON.stringify(c.args, null, 2)}</pre>
						<button onclick={() => (panel = '')}
							>{tr('Handyfassung behalten', 'Keep phone version')}</button
						>
						<button onclick={() => retry(c)}
							>{tr('TitanOS-Fassung verwenden', 'Use TitanOS version')}</button
						>
					</details>
				{/if}
			{/each}
		{/if}
	</section>
{/if}

<style>
	.kybar {
		display: flex;
		align-items: center;
		gap: 0.45rem;
		padding: 0.45rem 0.65rem;
		flex-wrap: wrap;
		background: var(--surface);
		border-bottom: 1px solid var(--border);
	}
	.kybar button,
	.kybar select,
	.kypanel button {
		max-width: 100%;
		color: inherit;
		background: var(--chip, var(--surface));
		border: 1px solid var(--border);
		border-radius: 2rem;
		padding: 0.4rem 0.7rem;
		cursor: pointer;
		font: inherit;
		font-size: 0.875rem;
	}
	.kybar select {
		max-width: min(16rem, 40vw);
		min-width: 0;
	}
	.kypanel {
		overflow: auto;
		max-height: 44%;
		padding: 0.75rem 1rem;
		background: var(--surface);
		overflow-wrap: anywhere;
	}
	.kypanel label {
		display: block;
		margin: 0.5rem 0;
	}
	.dismiss {
		float: right;
	}
	pre {
		white-space: pre-wrap;
	}
</style>
