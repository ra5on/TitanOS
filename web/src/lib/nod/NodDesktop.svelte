<script lang="ts">
	// 2.01 (owner 10.12.2026): "Desktop-App verbinden". Nod's desktop app
	// connects to a self-hosted server with an address and a token; TitanOS
	// gives the account a desktop key of its own, which the app proxy
	// swaps for Nod's token (docs/NOD.md "Desktop-App"). Off by default, on
	// per account, only the account itself sees its key (GET/PUT
	// /nod/desktop, POST /nod/desktop/renew). In the account's Nod switch
	// (only for the own account) as a row that opens, in Einstellungen ›
	// Nod as grouped cards of the iOS look (2.02: SettingGroup/SettingRow,
	// symbol tiles, buttons at the right, below the name on the phone).
	// 2.02 (owner 11.12.2026: "Could not reach your server (ENOTFOUND)"):
	// the address is https://<IP of the NAS>:8753, the desktop app's own
	// port, which needs no name Windows would have to resolve; the
	// certificate of TitanOS is installed once (one line with a button and
	// a command to copy), other addresses below.
	import { api } from '../api.ts';
	import { apiPath } from '../cluster-node.ts';
	import Dialog from '../components/Dialog.svelte';
	import Expander from '../components/explorer/Expander.svelte';
	import SettingGroup from '../components/settings/SettingGroup.svelte';
	import SettingRow from '../components/settings/SettingRow.svelte';
	import { formatDate } from '../format.ts';
	import { apiErrorText, t } from '../i18n/index.svelte.ts';

	type Desktop = {
		nod: boolean;
		enabled: boolean;
		address?: string;
		host?: string;
		local?: boolean;
		key?: string;
		since?: string;
		ip?: string;
		ca: boolean;
		port?: number;
		portOpen?: boolean;
		portProblem?: string;
		addresses?: { url: string; kind: string; trusted: boolean }[];
	};

	let { group = false }: { group?: boolean } = $props();
	let info = $state<Desktop | null>(null),
		error = $state(''),
		busy = $state(false),
		open = $state(false),
		shown = $state(false),
		copied = $state(''),
		asking = $state<'' | 'renew' | 'off'>('');

	$effect(() => {
		api.get<Desktop>('/nod/desktop').then(
			(v) => (info = v),
			() => (info = null), // an older NAS: nothing to show
		);
	});

	async function change(run: () => Promise<Desktop>) {
		busy = true;
		error = '';
		try {
			info = await run();
			asking = '';
			shown = false;
			copied = '';
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = false;
		}
	}
	const turnOn = () => change(() => api.put<Desktop>('/nod/desktop', { enabled: true }));
	const turnOff = () => change(() => api.put<Desktop>('/nod/desktop', { enabled: false }));
	const renew = () => change(() => api.post<Desktop>('/nod/desktop/renew', {}));

	async function copy(what: string, value: string) {
		try {
			await navigator.clipboard.writeText(value);
			copied = what;
		} catch {
			// No clipboard (an insecure page): the value is selectable.
			copied = '';
			if (what === 'key') shown = true;
		}
	}

	const summary = $derived(info?.enabled ? t('nod201.on') : t('nod201.off'));
	// The address for the app: the first of the desktop port (an older NAS
	// without the port: its name, as in 2.01).
	const primary = (d: Desktop) => d.addresses?.[0]?.url ?? d.address ?? '';
	const others = (d: Desktop) => d.addresses?.slice(1) ?? [];
	const trusted = (d: Desktop) => d.addresses?.[0]?.trusted === true;
	// Windows: install ca.cer for the current user (no administrator).
	const certCommand = 'certutil -user -addstore Root "%USERPROFILE%\\Downloads\\ca.cer"';
	const kinds = {
		ip: 'nod202.kind.ip',
		tailscale: 'nod202.kind.tailscale',
		netbird: 'nod202.kind.netbird',
		tailnet: 'nod202.kind.tailnet',
		domain: 'nod202.kind.domain',
	} as const;
	const kindLabel = (kind: string) => (kind in kinds ? t(kinds[kind as keyof typeof kinds]) : kind);
</script>

{#snippet body(d: Desktop)}
	<div class="nod-desktop" data-nod-desktop>
		<p class="muted small">{t('nod201.intro')}</p>
		{#if !d.enabled}
			<p>
				<button class="btn btn-primary" disabled={busy || !d.address} onclick={() => void turnOn()}
					>{t('nod201.enable')}</button
				>
			</p>
			{#if !d.address}<p class="muted small">{t('nod201.noName')}</p>{/if}
		{:else}
			<dl class="values">
				<dt>{t('nod201.address')}</dt>
				<dd>
					<code class="value" data-nod-address>{primary(d)}</code>
					<button class="btn" onclick={() => void copy('address', primary(d))}
						>{copied === 'address' ? t('nod201.copied') : t('nod201.copy')}</button
					>
				</dd>
				<dt>{t('nod201.key')}</dt>
				<dd>
					{#if shown}
						<code class="value" data-nod-key>{d.key}</code>
					{:else}
						<span class="muted value">{t('nod201.hidden')}</span>
					{/if}
					<span class="buttons">
						<button class="btn" onclick={() => (shown = !shown)}
							>{shown ? t('nod201.hide') : t('nod201.show')}</button
						>
						<button class="btn" onclick={() => void copy('key', d.key ?? '')}
							>{copied === 'key' ? t('nod201.copied') : t('nod201.copy')}</button
						>
					</span>
				</dd>
			</dl>
			{#if d.since}<p class="muted small">
					{t('nod201.since', { date: formatDate(new Date(d.since)) })}
				</p>{/if}

			<h3>{t('nod201.steps')}</h3>
			<ol class="steps">
				<li>
					{t('nod201.step1')}
					<a
						href="https://nod.n8n.io/docs/get-started/install-desktop/"
						target="_blank"
						rel="noreferrer">{t('nod201.step1.link')}</a
					>
				</li>
				<li>{t('nod201.step2')}</li>
				<li>{t('nod201.step3')}</li>
			</ol>

			{@render port(d)}
			<h3>{trusted(d) ? t('nod201.cert.title') : t('nod202.cert.title')}</h3>
			{@render cert(d)}
			{#if others(d).length}
				<h3>{t('nod202.more')}</h3>
				{@render more(d)}
			{/if}
			<p class="muted small">{t('nod202.reach')}</p>

			<div class="actions">
				<button class="btn" disabled={busy} onclick={() => (asking = 'renew')}
					>{t('nod201.renew')}</button
				>
				<button class="btn" disabled={busy} onclick={() => (asking = 'off')}
					>{t('nod201.disable')}</button
				>
			</div>
		{/if}
		{#if error && !asking}<p class="notice-error" role="alert">{error}</p>{/if}
	</div>
{/snippet}

{#snippet port(d: Desktop)}
	{#if d.port && d.portOpen === false && d.portProblem}
		<p class="notice-error" role="alert">
			{t('nod202.portBusy', { port: d.port, problem: d.portProblem })}
		</p>
	{/if}
{/snippet}

{#snippet cert(d: Desktop)}
	<div class="cert" data-nod-cert>
		{#if trusted(d)}
			<p>{t('nod202.cert.trusted')}</p>
		{:else if d.ca}
			<p>{t('nod202.cert.text')}</p>
			<p class="cert-actions">
				<a class="btn" href={apiPath('/certs/ca.cer')} download>{t('nod202.cert.download')}</a>
			</p>
			<p>{t('nod202.cert.command')}</p>
			<p class="cert-actions">
				<code class="value" data-nod-command>{certCommand}</code>
				<button class="btn" onclick={() => void copy('command', certCommand)}
					>{copied === 'command' ? t('nod201.copied') : t('nod201.copy')}</button
				>
			</p>
			<p>{t('nod202.cert.click')}</p>
			<p>{t('nod202.cert.restart')}</p>
		{:else}
			<p>{t('nod202.cert.none')}</p>
		{/if}
	</div>
{/snippet}

{#snippet more(d: Desktop)}
	<ul class="more" data-nod-more>
		{#each others(d) as a (a.url)}
			<li>
				<span class="more-kind"
					>{kindLabel(a.kind)}{#if a.trusted}{' · '}{t('nod202.noCert')}{/if}</span
				>
				<span class="more-line">
					<code class="value">{a.url}</code>
					<button class="btn" onclick={() => void copy(a.url, a.url)}
						>{copied === a.url ? t('nod201.copied') : t('nod201.copy')}</button
					>
				</span>
			</li>
		{/each}
	</ul>
{/snippet}

{#snippet keyValue(d: Desktop)}
	{#if shown}
		<code class="value" data-nod-key>{d.key}</code>
	{:else}
		<span class="value">{t('nod201.hidden')}</span>
	{/if}
{/snippet}

{#snippet rows(d: Desktop)}
	<SettingGroup id="nod-desktop" title={t('nod201.title')} desc={t('nod201.intro')}>
		<SettingRow
			icon="monitor"
			title={t('nod201.access')}
			desc={!d.enabled && !d.address
				? t('nod201.noName')
				: d.since
					? t('nod201.since', { date: formatDate(new Date(d.since)) })
					: undefined}
		>
			{#snippet control()}
				{#if d.enabled}
					<span class="srow-summary">{t('nod201.on')}</span>
					<button class="btn" disabled={busy} onclick={() => (asking = 'off')}
						>{t('nod201.disable')}</button
					>
				{:else}
					<button
						class="btn btn-primary"
						disabled={busy || !d.address}
						onclick={() => void turnOn()}>{t('nod201.enable')}</button
					>
				{/if}
			{/snippet}
		</SettingRow>
		{#if d.enabled}
			<SettingRow icon="globe" title={t('nod201.address')}>
				{#snippet description()}<code class="value" data-nod-address>{primary(d)}</code>
					{@render port(d)}{/snippet}
				{#snippet control()}
					<button class="btn" onclick={() => void copy('address', primary(d))}
						>{copied === 'address' ? t('nod201.copied') : t('nod201.copy')}</button
					>
				{/snippet}
			</SettingRow>
			<SettingRow icon="key" title={t('nod201.key')}>
				{#snippet description()}{@render keyValue(d)}{/snippet}
				{#snippet control()}
					<button class="btn" onclick={() => (shown = !shown)}
						>{shown ? t('nod201.hide') : t('nod201.show')}</button
					>
					<button class="btn" onclick={() => void copy('key', d.key ?? '')}
						>{copied === 'key' ? t('nod201.copied') : t('nod201.copy')}</button
					>
					<button class="btn" disabled={busy} onclick={() => (asking = 'renew')}
						>{t('nod201.renew')}</button
					>
				{/snippet}
			</SettingRow>
		{/if}
	</SettingGroup>
	{#if error && !asking}<p class="notice-error" role="alert">{error}</p>{/if}
	{#if d.enabled}
		<SettingGroup id="nod-desktop-steps">
			<SettingRow icon="list" title={t('nod201.steps')}>
				{#snippet description()}
					<ol class="steps">
						<li>
							{t('nod201.step1')}
							<a
								href="https://nod.n8n.io/docs/get-started/install-desktop/"
								target="_blank"
								rel="noreferrer">{t('nod201.step1.link')}</a
							>
						</li>
						<li>{t('nod201.step2')}</li>
						<li>{t('nod201.step3')}</li>
					</ol>
				{/snippet}
			</SettingRow>
			<SettingRow
				icon="shield"
				title={trusted(d) ? t('nod201.cert.title') : t('nod202.cert.title')}
			>
				{#snippet description()}{@render cert(d)}{/snippet}
			</SettingRow>
			{#if others(d).length}
				<SettingRow icon="tailnet" title={t('nod202.more')}>
					{#snippet description()}{@render more(d)}
						<p>{t('nod202.reach')}</p>{/snippet}
				</SettingRow>
			{/if}
		</SettingGroup>
	{/if}
{/snippet}

{#if info}
	{#if group}
		<div class="nod-desktop-group" data-nod-desktop>
			{#if info.nod}{@render rows(info)}{:else}
				<SettingGroup id="nod-desktop" title={t('nod201.title')}>
					<SettingRow icon="info" title={t('nod201.none')} />
				</SettingGroup>
			{/if}
		</div>
	{:else if info.nod}
		<Expander icon="key" title={t('nod201.title')} {summary} bind:open>
			{@render body(info)}
		</Expander>
	{/if}
{/if}

{#if asking}
	<Dialog
		title={asking === 'renew' ? t('nod201.renewTitle') : t('nod201.disableTitle')}
		locked={busy}
		onclose={() => (asking = '')}
	>
		<p>{asking === 'renew' ? t('nod201.renewText') : t('nod201.disableText')}</p>
		{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
		<div class="dialog-actions">
			<button type="button" class="btn" disabled={busy} onclick={() => (asking = '')}
				>{t('common.cancel')}</button
			>
			<button
				type="button"
				class="btn btn-danger"
				disabled={busy}
				onclick={() => void (asking === 'renew' ? renew() : turnOff())}
				>{asking === 'renew' ? t('nod201.renew') : t('nod201.disable')}</button
			>
		</div>
	</Dialog>
{/if}

<style>
	.nod-desktop-group {
		display: grid;
		gap: var(--space-5);
		min-width: 0;
	}
	.nod-desktop-group :global(.srow-desc p) {
		margin: 0 0 var(--space-1);
	}
	.nod-desktop-group .steps {
		margin: var(--space-1) 0 0;
	}
	.nod-desktop {
		display: grid;
		gap: var(--space-2);
		padding: var(--space-2) 0;
		min-width: 0;
	}
	.nod-desktop p,
	.nod-desktop h3,
	.nod-desktop ol {
		margin: 0;
		overflow-wrap: anywhere;
	}
	.nod-desktop h3 {
		font-size: var(--text-sm);
		font-weight: 600;
		margin-top: var(--space-2);
	}
	.values {
		display: grid;
		gap: var(--space-1) 0;
		margin: 0;
	}
	.values dt {
		font-weight: 600;
	}
	.values dd {
		margin: 0 0 var(--space-2);
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
		min-width: 0;
	}
	.value {
		overflow-wrap: anywhere;
		word-break: break-all;
		min-width: 0;
		user-select: all;
	}
	code.value {
		padding: 4px 8px;
		border-radius: 8px;
		background: var(--surface-2, var(--surface));
		font-family: var(--font-mono, monospace);
	}
	.buttons,
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.cert {
		display: grid;
		gap: var(--space-1);
		min-width: 0;
	}
	.cert p {
		margin: 0;
		overflow-wrap: anywhere;
	}
	.cert-actions,
	.more-line {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
		min-width: 0;
	}
	.more {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: var(--space-2);
		min-width: 0;
	}
	.more li {
		display: grid;
		gap: 2px;
		min-width: 0;
	}
	.more-kind {
		font-weight: 600;
		overflow-wrap: anywhere;
	}
	.steps {
		padding-left: 1.4em;
		display: grid;
		gap: var(--space-1);
	}
</style>
